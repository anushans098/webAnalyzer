package fetch

import (
	"context"
	"net/http"
	"testing"
	"time"
)

func TestCheckStatusContentAndBodyClosure(t *testing.T) {
	for _, status := range []int{200, 204, 302, 404, 503} {
		body := &trackedBody{
			Reader: failingReader{},
		}

		c := unitClient(roundTripFunc(
			func(req *http.Request) (*http.Response, error) {
				deadline, ok := req.Context().Deadline()

				if !ok || time.Until(deadline) > CheckTimeout {
					t.Error("missing five-second check deadline")
				}

				if req.Method != http.MethodGet {
					t.Errorf("method=%s", req.Method)
				}

				return &http.Response{
					StatusCode: status,
					Header: http.Header{
						"Content-Type": {"image/png"},
					},
					Body:    body,
					Request: req,
				}, nil
			},
		))

		got, err := c.Check(
			context.Background(),
			"https://public.example/image.png",
		)

		if got != status {
			t.Fatalf("status=%d, want %d", got, status)
		}

		if status >= 400 {
			assertKind(t, err, HTTPStatus, status)
		} else if err != nil {
			t.Fatal(err)
		}

		if !body.closed {
			t.Fatal("final response body was not closed")
		}
	}
}

func TestCheckPolicyAndRedirect(t *testing.T) {
	c := New()
	defer c.CloseIdleConnections()

	status, err := c.Check(
		context.Background(),
		"http://127.0.0.1/private",
	)

	if status != 0 {
		t.Fatalf("invented status=%d", status)
	}
	assertKind(t, err, Blocked, 0)

	requests := 0

	c = unitClient(roundTripFunc(
		func(req *http.Request) (*http.Response, error) {
			requests++

			resp := htmlResponse(req, "")
			resp.StatusCode = 302
			resp.Header.Set(
				"Location",
				"http://169.254.169.254/metadata",
			)

			return resp, nil
		},
	))

	status, err = c.Check(
		context.Background(),
		"https://public.example",
	)

	assertKind(t, err, Blocked, 302)

	if status != 302 || requests != 1 {
		t.Fatalf(
			"status=%d requests=%d",
			status,
			requests,
		)
	}
}

func TestCheckCancellationAndEarlierDeadline(t *testing.T) {
	c := unitClient(roundTripFunc(
		func(req *http.Request) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		},
	))

	ctx, cancel := context.WithTimeout(
		context.Background(),
		20*time.Millisecond,
	)
	defer cancel()

	_, err := c.Check(ctx, "https://public.example")
	assertKind(t, err, Timeout, 0)

	ctx, stop := context.WithCancel(context.Background())
	stop()

	_, err = c.Check(ctx, "https://public.example")
	assertKind(t, err, Canceled, 0)
}
