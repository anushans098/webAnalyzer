package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"webAnalyzer/internal/fetch"
)

func TestLoginFormResults(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "detected",
			input:    `<form><input type="password"></form>`,
			expected: "Likely login form detected",
		},
		{
			name:     "not detected",
			input:    `<form><input type="search"></form>`,
			expected: "No login form detected",
		},
		{
			name:     "outside form",
			input:    `<input type="password">`,
			expected: "No login form detected",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fetchCalls := 0

			handler, err := NewHandler(
				quietLogger(),
				fetchFunc(func(
					context.Context,
					string,
				) (*fetch.Page, error) {
					fetchCalls++

					return &fetch.Page{
						FinalURL:    "https://example.com/",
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
				!strings.Contains(body, `id="login-form"`) ||
				!strings.Contains(body, tt.expected) {
				t.Fatalf(
					"status=%d body=%s",
					response.Code,
					body,
				)
			}

			if strings.Contains(body, `<input type="password"`) {
				t.Fatal("rendered the remote form")
			}

			if fetchCalls != 1 {
				t.Fatalf(
					"fetch calls=%d, want 1",
					fetchCalls,
				)
			}
		})
	}
}
