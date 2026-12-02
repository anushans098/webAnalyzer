package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"webAnalyzer/internal/fetch"
)

func TestHTMLVersionResults(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "HTML5",
			input:    "<!doctype html><p>ok",
			expected: "HTML5",
		},
		{
			name: "legacy",
			input: `<!DOCTYPE html PUBLIC "-//W3C//DTD HTML 4.01//EN" ` +
				`"http://www.w3.org/TR/html4/strict.dtd">`,
			expected: "HTML 4.01 Strict",
		},
		{
			name:     "missing",
			input:    "<html><p>ok",
			expected: "Unknown / no doctype",
		},
		{
			name:     "unrecognized",
			input:    `<!doctype html PUBLIC "custom">`,
			expected: "Unrecognized doctype",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0

			handler, err := NewHandler(
				quietLogger(),
				fetchFunc(func(
					context.Context,
					string,
				) (*fetch.Page, error) {
					calls++

					return &fetch.Page{
						FinalURL:    "https://public.example/",
						StatusCode:  200,
						ContentType: "text/html",
						Body:        []byte(tt.input),
					}, nil
				}),
			)
			if err != nil {
				t.Fatal(err)
			}

			response := httptest.NewRecorder()

			handler.ServeHTTP(
				response,
				submission(context.Background()),
			)

			if response.Code != 200 {
				t.Fatalf(
					"status=%d body=%s",
					response.Code,
					response.Body.String(),
				)
			}

			body := response.Body.String()

			if !strings.Contains(body, `id="html-version"`) ||
				!strings.Contains(body, tt.expected) {
				t.Fatalf(
					"missing version %q: %s",
					tt.expected,
					body,
				)
			}

			if calls != 1 {
				t.Fatalf("fetch calls=%d, want 1", calls)
			}
		})
	}
}

func TestHTMLAnalysisFailure(t *testing.T) {
	handler, err := NewHandler(
		quietLogger(),
		fetchFunc(func(
			context.Context,
			string,
		) (*fetch.Page, error) {
			return &fetch.Page{
				FinalURL:    "https://public.example/",
				StatusCode:  200,
				ContentType: "text/html",
				Body: []byte(
					"<!doctype html>" +
						strings.Repeat("<div>", 600),
				),
			}, nil
		}),
	)
	if err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()

	handler.ServeHTTP(
		response,
		submission(context.Background()),
	)

	if response.Code != 502 ||
		!strings.Contains(
			response.Body.String(),
			"Unable to parse the fetched HTML",
		) {
		t.Fatalf(
			"status=%d body=%s",
			response.Code,
			response.Body.String(),
		)
	}

	if !strings.Contains(response.Body.String(), "200 OK") {
		t.Error("missing received upstream status")
	}
}

func TestHTMLAnalysisDeadline(t *testing.T) {
	handler, err := newHandler(
		quietLogger(),
		fetchFunc(func(
			ctx context.Context,
			_ string,
		) (*fetch.Page, error) {
			// Exercise an already-expired analysis context.
			<-ctx.Done()

			return &fetch.Page{
				StatusCode: 200,
				Body:       []byte("<!doctype html>"),
			}, nil
		}),
		20*time.Millisecond,
	)
	if err != nil {
		t.Fatal(err)
	}

	response := httptest.NewRecorder()

	handler.ServeHTTP(
		response,
		submission(context.Background()),
	)

	if response.Code != 504 ||
		!strings.Contains(
			response.Body.String(),
			"The analysis timed out",
		) {
		t.Fatalf(
			"status=%d body=%s",
			response.Code,
			response.Body.String(),
		)
	}
}
