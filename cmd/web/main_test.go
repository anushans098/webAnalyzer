package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		status int
	}{
		{
			name:   "home page",
			method: http.MethodGet,
			path:   "/",
			status: http.StatusOK,
		},
		{
			name:   "unknown path",
			method: http.MethodGet,
			path:   "/missing",
			status: http.StatusNotFound,
		},
		{
			name:   "unsupported method",
			method: http.MethodPost,
			path:   "/",
			status: http.StatusMethodNotAllowed,
		},
	}

	handler := newHandler()

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			request := httptest.NewRequest(tt.method, tt.path, nil)
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if response.Code != tt.status {
				t.Fatalf(
					"status = %d, want %d",
					response.Code,
					tt.status,
				)
			}

			if tt.status != http.StatusOK {
				return
			}

			if got := response.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
				t.Errorf("Content-Type = %q", got)
			}

			if !strings.Contains(response.Body.String(), "<h1>Web Page Analyzer</h1>") {
				t.Error("home page is missing its heading")
			}
		})
	}
}
