//go:build integration

package fetch

import (
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

func fixtureClient(t *testing.T, address string) *Client {
	t.Helper()

	c := New()
	t.Cleanup(c.CloseIdleConnections)

	c.http.Transport.(*policyTransport).lookup = func(
		_ context.Context,
		_ string,
		host string,
	) ([]netip.Addr, error) {
		if host == "localhost" {
			return []netip.Addr{
				netip.MustParseAddr("127.0.0.1"),
			}, nil
		}

		return []netip.Addr{
			netip.MustParseAddr("8.8.8.8"),
		}, nil
	}

	dialer := &net.Dialer{Timeout: time.Second}

	c.transport.DialContext = dialApproved(func(
		ctx context.Context,
		network string,
		target string,
	) (net.Conn, error) {
		host, _, err := net.SplitHostPort(target)
		if err != nil || host != "8.8.8.8" {
			return nil, &Error{Kind: Blocked}
		}

		// Test-only mapping to the local HTTP/TLS fixture.
		return dialer.DialContext(ctx, network, address)
	})

	return c
}

func TestIntegrationHTTPRedirectGzipAndHost(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			if r.Host != "public.example" {
				t.Errorf("Host=%s", r.Host)
			}

			if r.URL.Path == "/start" {
				http.Redirect(w, r, "/final", 302)
				return
			}

			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Content-Encoding", "gzip")

			gz := gzip.NewWriter(w)
			_, _ = io.WriteString(
				gz,
				"<html>real HTTP response</html>",
			)
			_ = gz.Close()
		}),
	)
	defer server.Close()

	c := fixtureClient(t, server.Listener.Addr().String())

	page, err := c.Fetch(
		context.Background(),
		"http://public.example/start",
	)
	if err != nil {
		t.Fatal(err)
	}

	if page.FinalURL != "http://public.example/final" ||
		string(page.Body) != "<html>real HTTP response</html>" {
		t.Fatalf("incorrect page: %#v", page)
	}
}

func TestIntegrationTLSVerificationAndHostname(t *testing.T) {
	server := httptest.NewTLSServer(
		http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			if r.TLS.ServerName != "example.com" ||
				r.Host != "example.com" {
				t.Error("hostname/SNI was not preserved")
			}

			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<html>secure</html>")
		}),
	)
	defer server.Close()

	server.Config.ErrorLog = log.New(io.Discard, "", 0)

	c := fixtureClient(t, server.Listener.Addr().String())

	// The fixture certificate is not trusted by default.
	_, err := c.Fetch(
		context.Background(),
		"https://example.com/",
	)
	assertKind(t, err, TLS, 0)

	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())

	c.transport.TLSClientConfig = &tls.Config{
		RootCAs:    roots,
		MinVersion: tls.VersionTLS12,
	}
	c.CloseIdleConnections()

	// Trusting the fixture certificate allows its matching hostname.
	if _, err := c.Fetch(
		context.Background(),
		"https://example.com/",
	); err != nil {
		t.Fatal(err)
	}

	// Trust does not bypass hostname verification.
	_, err = c.Fetch(
		context.Background(),
		"https://wrong.example/",
	)
	assertKind(t, err, TLS, 0)
}

func TestIntegrationRedirectToPrivateDNSBlocked(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			http.Redirect(
				w,
				r,
				"http://localhost/private",
				302,
			)
		}),
	)
	defer server.Close()

	c := fixtureClient(t, server.Listener.Addr().String())

	_, err := c.Fetch(
		context.Background(),
		"http://public.example",
	)
	assertKind(t, err, Blocked, 302)
}

type readNotification struct {
	io.ReadCloser
	started chan struct{}
	once    sync.Once
}

func (b *readNotification) Read(p []byte) (int, error) {
	b.once.Do(func() {
		close(b.started)
	})

	return b.ReadCloser.Read(p)
}

func TestIntegrationCancellationDuringBody(t *testing.T) {
	started := make(chan struct{})

	server := httptest.NewServer(
		http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(200)
			w.(http.Flusher).Flush()

			<-r.Context().Done()
		}),
	)
	defer server.Close()

	c := fixtureClient(t, server.Listener.Addr().String())

	base := c.http.Transport

	c.http.Transport = roundTripFunc(func(
		req *http.Request,
	) (*http.Response, error) {
		resp, err := base.RoundTrip(req)
		if err == nil {
			resp.Body = &readNotification{
				ReadCloser: resp.Body,
				started:    started,
			}
		}

		return resp, err
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan error, 1)

	go func() {
		_, err := c.Fetch(ctx, "http://public.example")
		done <- err
	}()

	// Wait until the client has received headers and starts reading.
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("body did not start")
	}

	cancel()

	select {
	case err := <-done:
		assertKind(t, err, Canceled, 200)

	case <-time.After(2 * time.Second):
		t.Fatal("request was not canceled")
	}
}

func TestIntegrationDeadlineAndSizeLimit(t *testing.T) {
	server := httptest.NewServer(
		http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			if r.URL.Path == "/slow" {
				<-r.Context().Done()
				return
			}

			w.Header().Set("Content-Type", "text/html")
			w.Header().Set("Content-Encoding", "gzip")

			gz := gzip.NewWriter(w)

			_, _ = io.Copy(
				gz,
				strings.NewReader(
					strings.Repeat("x", int(MaxBodyBytes)+1),
				),
			)
			_ = gz.Close()
		}),
	)
	defer server.Close()

	c := fixtureClient(t, server.Listener.Addr().String())

	ctx, cancel := context.WithTimeout(
		context.Background(),
		30*time.Millisecond,
	)
	defer cancel()

	_, err := c.Fetch(ctx, "http://public.example/slow")
	assertKind(t, err, Timeout, 0)

	_, err = c.Fetch(
		context.Background(),
		"http://public.example/large",
	)
	assertKind(t, err, TooLarge, 200)
}

func TestIntegrationCheckClosesBodyWithoutReading(t *testing.T) {
	disconnected := make(chan struct{})

	server := httptest.NewServer(
		http.HandlerFunc(func(
			w http.ResponseWriter,
			r *http.Request,
		) {
			w.Header().Set("Content-Type", "image/png")
			w.WriteHeader(200)
			w.(http.Flusher).Flush()

			<-r.Context().Done()
			close(disconnected)
		}),
	)
	defer server.Close()

	client := fixtureClient(
		t,
		server.Listener.Addr().String(),
	)

	ctx, cancel := context.WithTimeout(
		context.Background(),
		time.Second,
	)
	defer cancel()

	status, err := client.Check(
		ctx,
		"http://public.example/image.png",
	)

	if err != nil || status != 200 {
		t.Fatalf("status=%d err=%v", status, err)
	}

	select {
	case <-disconnected:
	case <-time.After(2 * time.Second):
		t.Fatal("check did not close the connection")
	}
}
