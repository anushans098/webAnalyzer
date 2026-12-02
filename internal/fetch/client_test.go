package fetch

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(
	r *http.Request,
) (*http.Response, error) {
	return f(r)
}

func unitClient(rt http.RoundTripper) *Client {
	return &Client{
		http: &http.Client{
			Transport: &policyTransport{
				base: rt,
				lookup: func(
					context.Context,
					string,
					string,
				) ([]netip.Addr, error) {
					return []netip.Addr{
						netip.MustParseAddr("8.8.8.8"),
					}, nil
				},
			},
			CheckRedirect: checkRedirect,
			Timeout:       PageTimeout,
		},
	}
}

func htmlResponse(
	req *http.Request,
	body string,
) *http.Response {
	return &http.Response{
		StatusCode: 200,
		Header: http.Header{
			"Content-Type": {"text/html; charset=utf-8"},
		},
		Body:    io.NopCloser(strings.NewReader(body)),
		Request: req,
	}
}

func assertKind(
	t *testing.T,
	err error,
	kind Kind,
	status int,
) {
	t.Helper()

	var got *Error

	if !errors.As(err, &got) ||
		got.Kind != kind ||
		got.StatusCode != status {
		t.Fatalf(
			"error=%#v, want kind=%s status=%d",
			err,
			kind,
			status,
		)
	}
}

type trackedBody struct {
	io.Reader
	closed bool
}

func (b *trackedBody) Close() error {
	b.closed = true
	return nil
}

func TestFetchResponsesAndBodyClosure(t *testing.T) {
	tests := []struct {
		name        string
		status      int
		contentType string
		body        string
		kind        Kind
	}{
		{"HTML", 200, "text/html; charset=utf-8", "<html>ok</html>", ""},
		{"XHTML", 200, "application/xhtml+xml", "<html/>", ""},
		{"not found", 404, "text/html", "missing", HTTPStatus},
		{"server error", 503, "text/html", "failed", HTTPStatus},
		{"JSON", 200, "application/json", "{}", ContentType},
		{"missing content type", 200, "", "<html/>", ContentType},
		{
			"oversized",
			200,
			"text/html",
			strings.Repeat("x", int(MaxBodyBytes)+1),
			TooLarge,
		},
		{
			"exact limit",
			200,
			"text/html",
			strings.Repeat("x", int(MaxBodyBytes)),
			"",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := &trackedBody{
				Reader: strings.NewReader(tt.body),
			}

			c := unitClient(roundTripFunc(
				func(req *http.Request) (*http.Response, error) {
					return &http.Response{
						StatusCode: tt.status,
						Header: http.Header{
							"Content-Type": {tt.contentType},
						},
						Body:    body,
						Request: req,
					}, nil
				},
			))

			page, err := c.Fetch(
				context.Background(),
				"https://public.example/page?secret=hidden",
			)

			if tt.kind != "" {
				assertKind(t, err, tt.kind, tt.status)
			} else {
				if err != nil {
					t.Fatal(err)
				}

				if string(page.Body) != tt.body ||
					page.StatusCode != tt.status {
					t.Error("incorrect page")
				}
			}

			if !body.closed {
				t.Error("response body was not closed")
			}
		})
	}
}

func TestGzipLimitAfterDecompression(t *testing.T) {
	for _, size := range []int{100, int(MaxBodyBytes) + 1} {
		var compressed bytes.Buffer

		writer := gzip.NewWriter(&compressed)
		_, _ = writer.Write(bytes.Repeat([]byte("x"), size))

		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}

		body := &trackedBody{
			Reader: bytes.NewReader(compressed.Bytes()),
		}

		c := unitClient(roundTripFunc(
			func(req *http.Request) (*http.Response, error) {
				resp := htmlResponse(req, "")
				resp.Header.Set("Content-Encoding", "gzip")
				resp.Body = body
				return resp, nil
			},
		))

		page, err := c.Fetch(
			context.Background(),
			"http://public.example",
		)

		if size > int(MaxBodyBytes) {
			assertKind(t, err, TooLarge, 200)
		} else if err != nil || len(page.Body) != size {
			t.Fatalf(
				"unexpected gzip result: page=%v err=%v",
				page,
				err,
			)
		}

		if !body.closed {
			t.Fatal("compressed response body not closed")
		}
	}
}

func TestRedirectLimit(t *testing.T) {
	for _, redirects := range []int{5, 6} {
		requests := 0

		c := unitClient(roundTripFunc(
			func(req *http.Request) (*http.Response, error) {
				requests++

				step, _ := strconv.Atoi(
					strings.TrimPrefix(req.URL.Path, "/"),
				)

				resp := htmlResponse(req, "ok")

				if step < redirects {
					resp.StatusCode = 302
					resp.Header.Set(
						"Location",
						"/"+strconv.Itoa(step+1),
					)
				}

				return resp, nil
			},
		))

		page, err := c.Fetch(
			context.Background(),
			"http://public.example/0",
		)

		if redirects == 6 {
			assertKind(t, err, Redirect, 302)
		} else if err != nil ||
			page.FinalURL != "http://public.example/5" {
			t.Fatalf(
				"redirect result: page=%v err=%v",
				page,
				err,
			)
		}

		if requests != 6 {
			t.Fatalf("requests=%d, want 6", requests)
		}
	}
}

func TestRedirectBypassAttempts(t *testing.T) {
	tests := []struct {
		location string
		kind     Kind
	}{
		{"http://127.0.0.1/secret", Blocked},
		{"http://[::ffff:127.0.0.1]/secret", Blocked},
		{"http://169.254.169.254/metadata", Blocked},
		{"http://internal.example/secret", Blocked},
		{"http://user:password@public.example", InvalidURL},
		{"file:///etc/passwd", InvalidURL},
	}

	for _, tt := range tests {
		t.Run(tt.location, func(t *testing.T) {
			requests := 0

			c := unitClient(roundTripFunc(
				func(req *http.Request) (*http.Response, error) {
					requests++

					resp := htmlResponse(req, "")
					resp.StatusCode = 302
					resp.Header.Set("Location", tt.location)

					return resp, nil
				},
			))

			c.http.Transport.(*policyTransport).lookup = func(
				_ context.Context,
				_ string,
				host string,
			) ([]netip.Addr, error) {
				if host == "internal.example" {
					return []netip.Addr{
						netip.MustParseAddr("10.0.0.1"),
					}, nil
				}

				return []netip.Addr{
					netip.MustParseAddr("8.8.8.8"),
				}, nil
			}

			_, err := c.Fetch(
				context.Background(),
				"http://public.example",
			)

			assertKind(t, err, tt.kind, 302)

			if requests != 1 {
				t.Fatal("redirect reached forbidden destination")
			}
		})
	}
}

func TestInvalidInitialURLs(t *testing.T) {
	inputs := []string{
		"/relative",
		"ftp://public.example",
		"https://user:pass@public.example",
		"https://public.example:",
		"https://public.example:65536",
		"http://[not-ip]",
		"http://public.example/%zz",
	}

	for _, raw := range inputs {
		t.Run(raw, func(t *testing.T) {
			c := unitClient(roundTripFunc(
				func(*http.Request) (*http.Response, error) {
					t.Fatal("unexpected request")
					return nil, nil
				},
			))

			_, err := c.Fetch(context.Background(), raw)
			assertKind(t, err, InvalidURL, 0)
		})
	}
}

func TestNetworkErrorsAndSafeMessages(t *testing.T) {
	tests := []struct {
		cause error
		kind  Kind
	}{
		{
			&net.DNSError{
				Err:        "not found",
				IsNotFound: true,
			},
			DNS,
		},
		{x509.UnknownAuthorityError{}, TLS},
		{context.DeadlineExceeded, Timeout},
		{context.Canceled, Canceled},
		{errors.New("connection refused"), Network},
	}

	for _, tt := range tests {
		c := unitClient(roundTripFunc(
			func(*http.Request) (*http.Response, error) {
				return nil, &url.Error{
					Op:  "Get",
					URL: "https://public.example/?secret=hidden",
					Err: tt.cause,
				}
			},
		))

		_, err := c.Fetch(
			context.Background(),
			"https://public.example/?secret=hidden",
		)

		assertKind(t, err, tt.kind, 0)

		if strings.Contains(err.Error(), "hidden") ||
			strings.Contains(err.Error(), "public.example") {
			t.Fatal("safe message exposed a URL")
		}
	}
}

func TestTimeoutAndCancellation(t *testing.T) {
	c := unitClient(roundTripFunc(
		func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		},
	))

	c.http.Timeout = 20 * time.Millisecond

	_, err := c.Fetch(
		context.Background(),
		"http://public.example",
	)
	assertKind(t, err, Timeout, 0)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err = c.Fetch(ctx, "http://public.example")
	assertKind(t, err, Canceled, 0)
}

type failingReader struct{}

func (failingReader) Read([]byte) (int, error) {
	return 0, io.ErrUnexpectedEOF
}

func TestBodyReadErrorAndEncoding(t *testing.T) {
	for _, encoding := range []string{"identity", "gzip", "br"} {
		body := &trackedBody{
			Reader: failingReader{},
		}

		c := unitClient(roundTripFunc(
			func(req *http.Request) (*http.Response, error) {
				resp := htmlResponse(req, "")
				resp.Body = body
				resp.Header.Set("Content-Encoding", encoding)
				return resp, nil
			},
		))

		_, err := c.Fetch(
			context.Background(),
			"http://public.example",
		)

		kind := Network
		if encoding == "br" {
			kind = ContentType
		}

		assertKind(t, err, kind, 200)

		if !body.closed {
			t.Fatal("response not closed")
		}
	}
}
