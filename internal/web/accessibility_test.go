package web

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"webAnalyzer/internal/fetch"
)

type linkViewClient struct {
	body  string
	check func(context.Context, string) (int, error)
}

func (c linkViewClient) Fetch(
	context.Context,
	string,
) (*fetch.Page, error) {
	return &fetch.Page{
		FinalURL:    "https://example.com/",
		StatusCode:  200,
		ContentType: "text/html",
		Body:        []byte(c.body),
	}, nil
}

func (c linkViewClient) Check(
	ctx context.Context,
	raw string,
) (int, error) {
	return c.check(ctx, raw)
}

func TestAccessibilityResults(t *testing.T) {
	var mu sync.Mutex
	calls := make(map[string]int)

	client := linkViewClient{
		body: `<title>Example</title>` +
			`<a href="/a#one">A</a>` +
			`<a href="/a#two">B</a>` +
			`<a href="http://127.0.0.1/private">Private</a>` +
			`<a href="/ok">OK</a>` +
			`<a href="/slow">Slow</a>`,

		check: func(
			_ context.Context,
			raw string,
		) (int, error) {
			mu.Lock()
			calls[raw]++
			mu.Unlock()

			switch raw {
			case "https://example.com/a":
				return 404, &fetch.Error{
					Kind:       fetch.HTTPStatus,
					StatusCode: 404,
				}

			case "http://127.0.0.1/private":
				return 0, &fetch.Error{
					Kind: fetch.Blocked,
				}

			case "https://example.com/slow":
				return 0, &fetch.Error{
					Kind: fetch.Timeout,
				}

			default:
				return 200, nil
			}
		},
	}

	handler, err := NewHandler(quietLogger(), client)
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
		`id="accessible-link-count">1</dd>`,
		`id="inaccessible-link-count">2</dd>`,
		`id="affected-link-count">3</dd>`,
		`id="blocked-link-count">1</dd>`,
		`id="unchecked-link-count">0</dd>`,
		"404 Not Found",
		"Example",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}

	if calls["https://example.com/a"] != 1 ||
		len(calls) != 4 {
		t.Fatalf("calls=%v", calls)
	}
}

func TestLinkDeadlinePreservesPageFindings(t *testing.T) {
	client := linkViewClient{
		body: `<title>Keep this title</title>` +
			`<h1>Heading</h1>` +
			`<a href="/slow">Slow</a>`,

		check: func(
			ctx context.Context,
			_ string,
		) (int, error) {
			<-ctx.Done()
			return 0, ctx.Err()
		},
	}

	handler, err := newHandler(
		quietLogger(),
		client,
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

	body := response.Body.String()

	for _, want := range []string{
		"Keep this title",
		`id="partial-link-results"`,
		`id="unchecked-link-count">1</dd>`,
		`id="inaccessible-link-count">0</dd>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}

	if response.Code != 200 {
		t.Fatalf("partial-result status=%d", response.Code)
	}
}

func TestBrowserCancellationDuringLinkChecks(t *testing.T) {
	entered := make(chan struct{})

	client := linkViewClient{
		body: `<a href="/slow">Slow</a>`,
		check: func(
			ctx context.Context,
			_ string,
		) (int, error) {
			close(entered)
			<-ctx.Done()
			return 0, ctx.Err()
		},
	}

	handler, err := NewHandler(quietLogger(), client)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	response := httptest.NewRecorder()
	done := make(chan struct{})

	go func() {
		handler.ServeHTTP(response, submission(ctx))
		close(done)
	}()

	select {
	case <-entered:
	case <-time.After(2 * time.Second):
		t.Fatal("check did not start")
	}

	cancel()

	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("check did not stop")
	}

	if response.Body.Len() != 0 {
		t.Fatal("wrote after browser cancellation")
	}
}
