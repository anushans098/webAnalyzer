package fetch

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"
)

const CheckTimeout = 5 * time.Second

// Check closes the final response without reading its body.
// Accessible destinations do not have to contain HTML.
func (c *Client) Check(
	ctx context.Context,
	rawURL string,
) (int, error) {
	ctx, cancel := context.WithTimeout(ctx, CheckTimeout)
	defer cancel()

	resp, err := c.request(ctx, rawURL, "*/*")
	if err != nil {
		var problem *Error

		if errors.As(err, &problem) {
			return problem.StatusCode, err
		}

		return 0, err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return resp.StatusCode, &Error{
			Kind:       HTTPStatus,
			StatusCode: resp.StatusCode,
		}
	}

	return resp.StatusCode, nil
}

// Fetch and Check share request construction and the restricted transport.
func (c *Client) request(
	ctx context.Context,
	rawURL string,
	accept string,
) (*http.Response, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return nil, &Error{
			Kind:  InvalidURL,
			Cause: err,
		}
	}

	if err := checkURL(parsed); err != nil {
		return nil, err
	}

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		rawURL,
		nil,
	)
	if err != nil {
		return nil, &Error{
			Kind:  InvalidURL,
			Cause: err,
		}
	}

	if err := checkURL(req.URL); err != nil {
		return nil, err
	}

	req.Header.Set("User-Agent", "WebPageAnalyzer/1.0")
	req.Header.Set("Accept", accept)
	req.Header.Set("Accept-Encoding", "gzip")

	observer := &statusTransport{
		base: c.http.Transport,
	}

	client := *c.http
	client.Transport = observer

	resp, err := client.Do(req)
	if err != nil {
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}

		return nil, classify(
			err,
			int(observer.last.Load()),
		)
	}

	return resp, nil
}
