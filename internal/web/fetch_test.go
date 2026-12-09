package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"webAnalyzer/internal/fetch"
)

type fetchFunc func(
	context.Context,
	string,
) (*fetch.Page, error)

func (f fetchFunc) Fetch(
	ctx context.Context,
	raw string,
) (*fetch.Page, error) {
	return f(ctx, raw)
}

func (f fetchFunc) Check(
	context.Context,
	string,
) (int, error) {
	return 200, nil
}

func submission(ctx context.Context) *http.Request {
	req := httptest.NewRequest(
		http.MethodPost,
		"/analyze",
		strings.NewReader(
			"url=https%3A%2F%2Fpublic.example%2F%3Fsecret%3Dhidden",
		),
	)

	req.Header.Set(
		"Content-Type",
		"application/x-www-form-urlencoded",
	)

	return req.WithContext(ctx)
}

func quietLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestFetchErrorViewsAndSafeLogs(t *testing.T) {
	tests := []struct {
		kind     fetch.Kind
		upstream int
		status   int
	}{
		{fetch.HTTPStatus, 404, 502},
		{fetch.DNS, 0, 502},
		{fetch.TLS, 0, 502},
		{fetch.Network, 0, 502},
		{fetch.Blocked, 0, 403},
		{fetch.Redirect, 302, 502},
		{fetch.ContentType, 200, 502},
		{fetch.TooLarge, 200, 502},
		{fetch.Timeout, 0, 504},
	}

	for _, tt := range tests {
		t.Run(string(tt.kind), func(t *testing.T) {
			var logs bytes.Buffer

			logger := slog.New(
				slog.NewJSONHandler(&logs, nil),
			)

			h, err := NewHandler(
				logger,
				fetchFunc(func(
					context.Context,
					string,
				) (*fetch.Page, error) {
					return nil, &fetch.Error{
						Kind:       tt.kind,
						StatusCode: tt.upstream,
						Cause: errors.New(
							"https://public.example/?secret=hidden",
						),
					}
				}),
			)
			if err != nil {
				t.Fatal(err)
			}

			response := httptest.NewRecorder()
			h.ServeHTTP(
				response,
				submission(context.Background()),
			)

			if response.Code != tt.status {
				t.Fatalf(
					"status=%d, want %d",
					response.Code,
					tt.status,
				)
			}

			body := response.Body.String()

			if tt.upstream == 0 && strings.Contains(body, `id="upstream-status"`) {
				t.Error("invented an upstream status without a response")
			}

			if tt.upstream == 404 &&
				!strings.Contains(body, "404 Not Found") {
				t.Error("missing upstream status")
			}

			if strings.Contains(logs.String(), "hidden") ||
				strings.Contains(logs.String(), "public.example") {
				t.Fatal("logs leaked a URL or diagnostic cause")
			}
		})
	}
}

func TestFetchedHTMLIsNotRendered(t *testing.T) {
	h, err := NewHandler(
		quietLogger(),
		fetchFunc(func(
			context.Context,
			string,
		) (*fetch.Page, error) {
			return &fetch.Page{
				FinalURL:    "https://public.example/",
				StatusCode:  200,
				ContentType: "text/html",
				Body:        []byte("<script>remoteCode()</script>"),
			}, nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()
	h.ServeHTTP(response, submission(context.Background()))

	if response.Code != 200 ||
		!strings.Contains(response.Body.String(), "Page fetched") {
		t.Fatal("missing success view")
	}

	if strings.Contains(response.Body.String(), "remoteCode") {
		t.Fatal("remote HTML was rendered")
	}
}

func TestAnalysisAdmissionAndSlotRelease(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	entered := make(chan struct{}, maxActiveAnalyses)
	release := make(chan struct{})
	done := make(chan int, maxActiveAnalyses)

	h, err := NewHandler(
		quietLogger(),
		fetchFunc(func(
			ctx context.Context,
			raw string,
		) (*fetch.Page, error) {
			entered <- struct{}{}

			select {
			case <-release:
				return &fetch.Page{
					FinalURL:   raw,
					StatusCode: 200,
				}, nil

			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < maxActiveAnalyses; i++ {
		go func() {
			response := httptest.NewRecorder()
			h.ServeHTTP(response, submission(ctx))
			done <- response.Code
		}()
	}

	for i := 0; i < maxActiveAnalyses; i++ {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("requests did not enter")
		}
	}

	busy := httptest.NewRecorder()
	h.ServeHTTP(busy, submission(ctx))

	if busy.Code != 503 ||
		busy.Header().Get("Retry-After") == "" {
		t.Fatal("fifth analysis was not rejected")
	}

	close(release)

	for i := 0; i < maxActiveAnalyses; i++ {
		select {
		case status := <-done:
			if status != 200 {
				t.Errorf("admitted status=%d", status)
			}

		case <-time.After(2 * time.Second):
			t.Fatal("requests did not finish")
		}
	}

	next := httptest.NewRecorder()
	h.ServeHTTP(next, submission(ctx))

	if next.Code != 200 {
		t.Fatal("analysis slots were not released")
	}
}

func TestOverallAnalysisDeadline(t *testing.T) {
	h, err := newHandler(
		quietLogger(),
		fetchFunc(func(
			ctx context.Context,
			_ string,
		) (*fetch.Page, error) {
			<-ctx.Done()

			return nil, &fetch.Error{
				Kind:  fetch.Timeout,
				Cause: ctx.Err(),
			}
		}),
		20*time.Millisecond,
	)
	if err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()
	h.ServeHTTP(response, submission(context.Background()))

	if response.Code != 504 {
		t.Fatalf("status=%d, want 504", response.Code)
	}
}

func TestBrowserCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	entered := make(chan struct{})
	done := make(chan struct{})

	h, err := NewHandler(
		quietLogger(),
		fetchFunc(func(
			ctx context.Context,
			_ string,
		) (*fetch.Page, error) {
			close(entered)
			<-ctx.Done()
			return nil, ctx.Err()
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()

	go func() {
		h.ServeHTTP(response, submission(ctx))
		close(done)
	}()

	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("fetch did not start")
	}

	cancel()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("browser cancellation did not propagate")
	}

	if response.Body.Len() != 0 {
		t.Fatal("wrote response after browser cancellation")
	}
}

func TestFailedFetchReleasesSlot(t *testing.T) {
	h, err := NewHandler(
		quietLogger(),
		fetchFunc(func(
			context.Context,
			string,
		) (*fetch.Page, error) {
			return nil, &fetch.Error{Kind: fetch.DNS}
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	for i := 0; i < maxActiveAnalyses+2; i++ {
		response := httptest.NewRecorder()
		h.ServeHTTP(response, submission(context.Background()))

		if response.Code != 502 {
			t.Fatalf(
				"request %d: status=%d",
				i,
				response.Code,
			)
		}
	}
}
func TestProductionAnalysisDeadline(t *testing.T) {
	h, err := NewHandler(
		quietLogger(),
		fetchFunc(func(
			ctx context.Context,
			raw string,
		) (*fetch.Page, error) {
			deadline, ok := ctx.Deadline()
			if !ok {
				t.Fatal("analysis context has no deadline")
			}

			remaining := time.Until(deadline)

			if remaining > 60*time.Second ||
				remaining < 55*time.Second {
				t.Errorf(
					"remaining deadline = %v, want approximately 60s",
					remaining,
				)
			}

			return &fetch.Page{
				FinalURL:   raw,
				StatusCode: http.StatusOK,
			}, nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	h.ServeHTTP(
		httptest.NewRecorder(),
		submission(context.Background()),
	)
}
