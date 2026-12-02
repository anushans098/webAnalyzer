package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"webAnalyzer/internal/fetch"
)

func TestTitleResults(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "normal",
			input:    "<!doctype html><title>Example page</title>",
			expected: "Example page",
		},
		{
			name:     "missing",
			input:    "<!doctype html><p>Example</p>",
			expected: "No title found",
		},
		{
			name:     "empty",
			input:    "<!doctype html><title></title>",
			expected: "No title found",
		},
		{
			name:     "entities escaped",
			input:    "<title>Fish &amp; Chips</title>",
			expected: "Fish &amp; Chips",
		},
		{
			name: "multiple",
			input: "<head><title>First title</title>" +
				"<title>Second title</title></head>",
			expected: "First title",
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

			body := response.Body.String()

			if response.Code != 200 ||
				!strings.Contains(body, `id="page-title"`) ||
				!strings.Contains(body, tt.expected) {
				t.Fatalf(
					"status=%d body=%s",
					response.Code,
					body,
				)
			}

			if calls != 1 {
				t.Fatalf("fetch calls=%d, want 1", calls)
			}

			if tt.name == "multiple" &&
				strings.Contains(body, "Second title") {
				t.Fatal("displayed a later title")
			}
		})
	}
}

func TestTitleEscaping(t *testing.T) {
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
					`<title>&lt;script&gt;alert(&quot;x&quot;)` +
						`&lt;/script&gt; &amp; more</title>`,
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

	body := response.Body.String()

	if response.Code != 200 {
		t.Fatalf("status=%d", response.Code)
	}

	if strings.Contains(body, "<script>") ||
		strings.Contains(body, "</script>") {
		t.Fatal("title was rendered as executable markup")
	}

	if !strings.Contains(body, "&lt;script&gt;") ||
		!strings.Contains(body, "&amp; more") {
		t.Fatal("missing escaped title text")
	}
}
