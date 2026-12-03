package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"webAnalyzer/internal/fetch"
)

func TestLinkResults(t *testing.T) {
	calls := 0

	handler, err := NewHandler(
		quietLogger(),
		fetchFunc(func(
			context.Context,
			string,
		) (*fetch.Page, error) {
			calls++

			return &fetch.Page{
				FinalURL:    "https://final.example/docs/page",
				StatusCode:  200,
				ContentType: "text/html",
				Body: []byte(
					`<a href="/about#one">A</a>` +
						`<a href="/about#two">B</a>` +
						`<a href="https://other.example/">C</a>` +
						`<a href="mailto:a@example.com">Mail</a>`,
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
		t.Fatalf(
			"status=%d body=%s",
			response.Code,
			body,
		)
	}

	for _, want := range []string{
		`id="internal-link-count">2</dd>`,
		`id="external-link-count">1</dd>`,
		`id="excluded-link-count">1</dd>`,
		`id="unique-link-count">2</dd>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}

	if calls != 1 {
		t.Fatalf("fetch calls=%d, want 1", calls)
	}
}
