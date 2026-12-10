package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"webAnalyzer/internal/fetch"
)

func TestAnalyzerAndUpstreamErrorStatuses(t *testing.T) {
	tests := []struct {
		name     string
		problem  error
		status   int
		upstream string
	}{
		{"DNS failure", &fetch.Error{Kind: fetch.DNS}, 502, ""},
		{"timeout", &fetch.Error{Kind: fetch.Timeout}, 504, ""},
		{"unwrapped deadline", context.DeadlineExceeded, 504, ""},
		{"unwrapped cancellation", context.Canceled, 504, ""},
		{"unknown failure", errors.New("private diagnostic details"), 502, ""},
		{"upstream forbidden", &fetch.Error{Kind: fetch.HTTPStatus, StatusCode: 403}, 502, "403 Forbidden"},
		{"upstream missing", &fetch.Error{Kind: fetch.HTTPStatus, StatusCode: 404}, 502, "404 Not Found"},
		{"policy rejection", &fetch.Error{Kind: fetch.Blocked}, 403, ""},
		{"invalid URL", &fetch.Error{Kind: fetch.InvalidURL}, 400, ""},
		{"timeout after response", &fetch.Error{Kind: fetch.Timeout, StatusCode: 200}, 504, "200 OK"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h, err := NewHandler(quietLogger(), fetchFunc(func(context.Context, string) (*fetch.Page, error) {
				return nil, tt.problem
			}))
			if err != nil {
				t.Fatal(err)
			}
			response := httptest.NewRecorder()
			h.ServeHTTP(response, submission(context.Background()))
			if response.Code != tt.status {
				t.Fatalf("status=%d, want %d", response.Code, tt.status)
			}
			body := response.Body.String()
			want := fmt.Sprintf("%d %s", tt.status, http.StatusText(tt.status))
			if !strings.Contains(body, `id="response-status"`) || !strings.Contains(body, want) {
				t.Fatalf("missing analyzer response %q", want)
			}
			if tt.upstream != "" {
				if !strings.Contains(body, tt.upstream) {
					t.Errorf("missing upstream %q", tt.upstream)
				}
			} else if strings.Contains(body, `id="upstream-status"`) {
				t.Error("invented an upstream status without a response")
			}
			if strings.Count(body, `role="alert"`) != 1 {
				t.Error("expected one consolidated error alert")
			}
			if strings.Contains(body, "No HTTP response received") {
				t.Error("duplicate technical error explanation remains")
			}
			if tt.name == "DNS failure" && !strings.Contains(body, "Check the address for typos and try again.") {
				t.Error("missing actionable DNS error guidance")
			}
			if strings.Contains(body, "private diagnostic details") {
				t.Error("diagnostic details leaked")
			}
		})
	}
}

func TestValidationDisplaysAnalyzerStatus(t *testing.T) {
	h, err := NewHandler(quietLogger(), fetchFunc(func(context.Context, string) (*fetch.Page, error) {
		t.Fatal("invalid submission must not fetch")
		return nil, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/analyze", strings.NewReader("url=%2Frelative"))
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	body := response.Body.String()
	if response.Code != 400 || !strings.Contains(body, "400 Bad Request") {
		t.Fatalf("unexpected response: %s", body)
	}
	if strings.Contains(body, `id="upstream-status"`) {
		t.Error("validation should not show upstream results")
	}
}

func TestAnalysisFailureDisplaysBothStatuses(t *testing.T) {
	h, err := NewHandler(quietLogger(), fetchFunc(func(context.Context, string) (*fetch.Page, error) {
		return &fetch.Page{FinalURL: "/invalid", StatusCode: 200, Body: []byte("<html></html>")}, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, submission(context.Background()))
	body := response.Body.String()
	if response.Code != 502 || !strings.Contains(body, "502 Bad Gateway") || !strings.Contains(body, "200 OK") || !strings.Contains(body, "Unable to parse the fetched HTML.") {
		t.Fatalf("unexpected analysis response: %s", body)
	}
}
