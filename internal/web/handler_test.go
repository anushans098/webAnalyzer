package web

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"webAnalyzer/internal/fetch"
)

func testHandler(t *testing.T) http.Handler {
	t.Helper()

	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	handler, err := NewHandler(
		logger,
		fetchFunc(func(
			_ context.Context,
			raw string,
		) (*fetch.Page, error) {
			return &fetch.Page{
				FinalURL:    raw,
				StatusCode:  200,
				ContentType: "text/html",
				Body:        []byte("<html/>"),
			}, nil
		}),
	)
	if err != nil {
		t.Fatalf("initialize handler: %v", err)
	}

	return handler
}

func TestHomePage(t *testing.T) {
	handler := testHandler(t)
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/", nil)

	handler.ServeHTTP(response, request)

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.Code)
	}

	for _, fragment := range []string{
		`action="/analyze"`,
		`method="post"`,
		`name="url"`,
		`type="url"`,
		`<label for="url">`,
		`>Analyze</button>`,
	} {
		if !strings.Contains(response.Body.String(), fragment) {
			t.Errorf("page is missing %q", fragment)
		}
	}
}

func TestAnalyze(t *testing.T) {
	tests := []struct {
		name   string
		values url.Values
		status int
	}{
		{
			name:   "HTTP accepted",
			values: url.Values{"url": {"http://example.com"}},
			status: http.StatusOK,
		},
		{
			name:   "HTTPS accepted",
			values: url.Values{"url": {"https://example.com"}},
			status: http.StatusOK,
		},
		{
			name:   "missing field",
			values: url.Values{},
			status: http.StatusBadRequest,
		},
		{
			name:   "empty field",
			values: url.Values{"url": {""}},
			status: http.StatusBadRequest,
		},
		{
			name:   "relative URL",
			values: url.Values{"url": {"/page"}},
			status: http.StatusBadRequest,
		},
		{
			name:   "unsupported scheme",
			values: url.Values{"url": {"ftp://example.com"}},
			status: http.StatusBadRequest,
		},
		{
			name:   "malformed URL",
			values: url.Values{"url": {"https://example.com/%zz"}},
			status: http.StatusBadRequest,
		},
		{
			name:   "credentials",
			values: url.Values{"url": {"https://user:secret@example.com"}},
			status: http.StatusBadRequest,
		},
		{
			name: "repeated values",
			values: url.Values{
				"url": {"https://example.com", "https://other.example"},
			},
			status: http.StatusBadRequest,
		},
		{
			name: "URL list",
			values: url.Values{
				"url": {"https://example.com\nhttps://other.example"},
			},
			status: http.StatusBadRequest,
		},
	}

	handler := testHandler(t)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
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

			if response.Code != tt.status {
				t.Fatalf(
					"status = %d, want %d; body: %s",
					response.Code,
					tt.status,
					response.Body.String(),
				)
			}

			accepted := strings.Contains(
				response.Body.String(),
				`id="accepted-heading"`,
			)

			if accepted != (tt.status == http.StatusOK) {
				t.Error("unexpected accepted-result visibility")
			}
		})
	}
}

func TestAnalyzePreservesAndEscapesInput(t *testing.T) {
	input := `<script>alert("x")</script>`

	request := httptest.NewRequest(
		http.MethodPost,
		"/analyze",
		strings.NewReader(url.Values{"url": {input}}.Encode()),
	)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	response := httptest.NewRecorder()
	testHandler(t).ServeHTTP(response, request)

	if response.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", response.Code)
	}

	body := response.Body.String()

	if strings.Contains(body, input) {
		t.Fatal("unescaped submitted HTML appears in response")
	}

	if !strings.Contains(body, `value="&lt;script&gt;`) {
		t.Fatal("escaped submitted value was not preserved")
	}
}

func TestAnalyzeOversizedBody(t *testing.T) {
	body := "url=" + strings.Repeat("a", int(maxFormBytes))

	request := httptest.NewRequest(
		http.MethodPost,
		"/analyze",
		strings.NewReader(body),
	)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")

	response := httptest.NewRecorder()
	testHandler(t).ServeHTTP(response, request)

	if response.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413", response.Code)
	}
}

func TestAnalyzeUnsupportedContentType(t *testing.T) {
	request := httptest.NewRequest(
		http.MethodPost,
		"/analyze",
		strings.NewReader(`{"url":"https://example.com"}`),
	)
	request.Header.Set("Content-Type", "application/json")

	response := httptest.NewRecorder()
	testHandler(t).ServeHTTP(response, request)

	if response.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("status = %d, want 415", response.Code)
	}
}

func TestRoutes(t *testing.T) {
	tests := []struct {
		method string
		path   string
		status int
	}{
		{http.MethodGet, "/missing", http.StatusNotFound},
		{http.MethodPost, "/", http.StatusMethodNotAllowed},
		{http.MethodGet, "/analyze", http.StatusMethodNotAllowed},
		{http.MethodPut, "/analyze", http.StatusMethodNotAllowed},
		{http.MethodGet, "/static/style.css", http.StatusOK},
	}

	handler := testHandler(t)

	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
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
		})
	}
}

func TestHeadingResults(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  [6]int
	}{
		{
			name: "mixed",
			input: "<h1>Main</h1>" +
				"<h2>A</h2><h2>B</h2><h6>Last</h6>",
			want: [6]int{1, 2, 0, 0, 0, 1},
		},
		{
			name:  "zeros",
			input: "<p>No headings</p>",
			want:  [6]int{},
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

			body := strings.Join(
				strings.Fields(response.Body.String()),
				" ",
			)

			if response.Code != 200 ||
				!strings.Contains(
					body,
					"<caption>Heading counts</caption>",
				) {
				t.Fatalf(
					"status=%d body=%s",
					response.Code,
					body,
				)
			}

			for index, count := range tt.want {
				row := fmt.Sprintf(
					`<th scope="row">H%d</th> <td>%d</td>`,
					index+1,
					count,
				)

				if !strings.Contains(body, row) {
					t.Errorf("missing row %s", row)
				}
			}

			if calls != 1 {
				t.Fatalf("fetch calls=%d, want 1", calls)
			}
		})
	}
}
