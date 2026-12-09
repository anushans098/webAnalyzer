package fetch

import (
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

const (
	PageTimeout        = 30 * time.Second
	MaxBodyBytes int64 = 2 * 1024 * 1024
	MaxRedirects       = 5
)

type Page struct {
	FinalURL    string
	StatusCode  int
	ContentType string
	Body        []byte
}

// Client is reusable and safe for concurrent use.
type Client struct {
	http      *http.Client
	transport *http.Transport
}

func New() *Client {
	return newClient(PageTimeout)
}

// NewWithTimeout constructs a client with an explicit page-request timeout.
func NewWithTimeout(timeout time.Duration) (*Client, error) {
	if timeout <= 0 {
		return nil, fmt.Errorf("page timeout must be greater than zero")
	}

	return newClient(timeout), nil
}

func newClient(timeout time.Duration) *Client {
	dialer := &net.Dialer{
		Timeout:   5 * time.Second,
		KeepAlive: 30 * time.Second,
	}

	transport := &http.Transport{
		Proxy:                  nil,
		DialContext:            dialApproved(dialer.DialContext),
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    5 * time.Second,
		ResponseHeaderTimeout:  timeout,
		IdleConnTimeout:        60 * time.Second,
		MaxIdleConns:           64,
		MaxIdleConnsPerHost:    8,
		MaxConnsPerHost:        16,
		MaxResponseHeaderBytes: 1 << 20,

		// Decompress explicitly so the size limit is unambiguous.
		DisableCompression: true,
	}

	return &Client{
		http: &http.Client{
			Timeout: timeout,
			Transport: &policyTransport{
				base:   transport,
				lookup: net.DefaultResolver.LookupNetIP,
			},
			CheckRedirect: checkRedirect,
		},
		transport: transport,
	}
}

func (c *Client) CloseIdleConnections() {
	if c.transport != nil {
		c.transport.CloseIdleConnections()
	}
}

func checkRedirect(
	req *http.Request,
	via []*http.Request,
) error {
	if err := checkURL(req.URL); err != nil {
		return err
	}

	// via includes the initial request.
	// Five redirects permit six requests in total.
	if len(via) > MaxRedirects {
		return &Error{Kind: Redirect}
	}

	return nil
}

// This is created separately for each Fetch call.
type statusTransport struct {
	base http.RoundTripper
	last atomic.Int64
}

func (t *statusTransport) RoundTrip(
	req *http.Request,
) (*http.Response, error) {
	resp, err := t.base.RoundTrip(req)

	if resp != nil {
		t.last.Store(int64(resp.StatusCode))
	}

	return resp, err
}

func (c *Client) Fetch(
	ctx context.Context,
	rawURL string,
) (*Page, error) {
	resp, err := c.request(
		ctx,
		rawURL,
		"text/html, application/xhtml+xml",
	)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	status := resp.StatusCode

	if status < 200 || status >= 400 {
		return nil, &Error{
			Kind:       HTTPStatus,
			StatusCode: status,
		}
	}

	mediaType, _, err := mime.ParseMediaType(
		resp.Header.Get("Content-Type"),
	)
	if err != nil ||
		(mediaType != "text/html" &&
			mediaType != "application/xhtml+xml") {
		return nil, &Error{
			Kind:       ContentType,
			StatusCode: status,
		}
	}

	var reader io.Reader = resp.Body

	encoding := strings.ToLower(
		strings.TrimSpace(resp.Header.Get("Content-Encoding")),
	)

	switch encoding {
	case "", "identity":
		// Read the original body.

	case "gzip":
		gz, err := gzip.NewReader(resp.Body)
		if err != nil {
			return nil, classify(err, status)
		}
		defer gz.Close()

		reader = gz

	default:
		return nil, &Error{
			Kind:       ContentType,
			StatusCode: status,
			Cause:      fmt.Errorf("unsupported content encoding"),
		}
	}

	body, err := io.ReadAll(
		io.LimitReader(reader, MaxBodyBytes+1),
	)
	if err != nil {
		return nil, classify(err, status)
	}

	if int64(len(body)) > MaxBodyBytes {
		return nil, &Error{
			Kind:       TooLarge,
			StatusCode: status,
		}
	}

	if err := ctx.Err(); err != nil {
		return nil, classify(err, status)
	}

	return &Page{
		FinalURL:    resp.Request.URL.String(),
		StatusCode:  status,
		ContentType: mediaType,
		Body:        body,
	}, nil
}

//func (c *Client) Fetch(
//	ctx context.Context,
//	rawURL string,
//) (*Page, error) {
//	// NewRequest normalizes an empty port, so inspect the original first.
//	parsed, err := url.Parse(rawURL)
//	if err != nil {
//		return nil, &Error{
//			Kind:  InvalidURL,
//			Cause: err,
//		}
//	}
//
//	if err := checkURL(parsed); err != nil {
//		return nil, err
//	}
//
//	req, err := http.NewRequestWithContext(
//		ctx,
//		http.MethodGet,
//		rawURL,
//		nil,
//	)
//	if err != nil {
//		return nil, &Error{
//			Kind:  InvalidURL,
//			Cause: err,
//		}
//	}
//
//	if err := checkURL(req.URL); err != nil {
//		return nil, err
//	}
//
//	req.Header.Set("User-Agent", "WebPageAnalyzer/1.0")
//	req.Header.Set("Accept", "text/html, application/xhtml+xml")
//	req.Header.Set("Accept-Encoding", "gzip")
//
//	observer := &statusTransport{
//		base: c.http.Transport,
//	}
//
//	// Each call gets its own status observer while sharing the transport.
//	client := *c.http
//	client.Transport = observer
//
//	resp, err := client.Do(req)
//	if err != nil {
//		if resp != nil && resp.Body != nil {
//			_ = resp.Body.Close()
//		}
//
//		return nil, classify(err, int(observer.last.Load()))
//	}
//	defer resp.Body.Close()
//
//	status := resp.StatusCode
//
//	if status < 200 || status >= 400 {
//		return nil, &Error{
//			Kind:       HTTPStatus,
//			StatusCode: status,
//		}
//	}
//
//	mediaType, _, err := mime.ParseMediaType(
//		resp.Header.Get("Content-Type"),
//	)
//	if err != nil ||
//		(mediaType != "text/html" &&
//			mediaType != "application/xhtml+xml") {
//		return nil, &Error{
//			Kind:       ContentType,
//			StatusCode: status,
//		}
//	}
//
//	var reader io.Reader = resp.Body
//
//	encoding := strings.ToLower(
//		strings.TrimSpace(resp.Header.Get("Content-Encoding")),
//	)
//
//	switch encoding {
//	case "", "identity":
//		// Read the original body.
//
//	case "gzip":
//		gz, err := gzip.NewReader(resp.Body)
//		if err != nil {
//			return nil, classify(err, status)
//		}
//		defer gz.Close()
//
//		reader = gz
//
//	default:
//		return nil, &Error{
//			Kind:       ContentType,
//			StatusCode: status,
//			Cause:      fmt.Errorf("unsupported content encoding"),
//		}
//	}
//
//	body, err := io.ReadAll(
//		io.LimitReader(reader, MaxBodyBytes+1),
//	)
//	if err != nil {
//		return nil, classify(err, status)
//	}
//
//	if int64(len(body)) > MaxBodyBytes {
//		return nil, &Error{
//			Kind:       TooLarge,
//			StatusCode: status,
//		}
//	}
//
//	if err := ctx.Err(); err != nil {
//		return nil, classify(err, status)
//	}
//
//	return &Page{
//		FinalURL:    resp.Request.URL.String(),
//		StatusCode:  status,
//		ContentType: mediaType,
//		Body:        body,
//	}, nil
//}
