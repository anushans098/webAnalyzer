package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"webAnalyzer/internal/fetch"
)

func TestURLInvalidState(t *testing.T) {
	tests := []struct {
		name       string
		values     url.Values
		status     int
		invalid    bool
		fetchCalls int
	}{
		{
			name:       "relative URL",
			values:     url.Values{"url": {"/relative"}},
			status:     400,
			invalid:    true,
			fetchCalls: 0,
		},
		{
			name:       "missing URL",
			values:     url.Values{},
			status:     400,
			invalid:    true,
			fetchCalls: 0,
		},
		{
			name: "repeated URL",
			values: url.Values{
				"url": {
					"https://example.com",
					"https://other.example",
				},
			},
			status:     400,
			invalid:    true,
			fetchCalls: 0,
		},
		{
			name:       "DNS failure",
			values:     url.Values{"url": {"https://example.com"}},
			status:     502,
			invalid:    false,
			fetchCalls: 1,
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
					return nil, &fetch.Error{
						Kind: fetch.DNS,
					}
				}),
			)
			if err != nil {
				t.Fatal(err)
			}

			request := httptest.NewRequest(
				http.MethodPost,
				"/analyze",
				strings.NewReader(tt.values.Encode()),
			)
			request.Header.Set(
				"Content-Type",
				"application/x-www-form-urlencoded",
			)

			response := httptest.NewRecorder()
			handler.ServeHTTP(response, request)

			invalid := strings.Contains(
				response.Body.String(),
				`aria-invalid="true"`,
			)

			if response.Code != tt.status ||
				invalid != tt.invalid ||
				calls != tt.fetchCalls {
				t.Fatalf(
					"status=%d invalid=%v fetchCalls=%d",
					response.Code,
					invalid,
					calls,
				)
			}
		})
	}
}
