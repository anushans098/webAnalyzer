package analyzer

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"webAnalyzer/internal/fetch"
)

type checkFunc func(context.Context, string) (int, error)

func (f checkFunc) Check(
	ctx context.Context,
	raw string,
) (int, error) {
	return f(ctx, raw)
}

func destinations(n int) []LinkDestination {
	result := make([]LinkDestination, n)

	for i := range result {
		result[i] = LinkDestination{
			URL:         fmt.Sprintf("https://example.com/link/%d", i),
			Internal:    true,
			Occurrences: 1,
		}
	}

	return result
}

func TestCheckLinksStatesAndOccurrences(t *testing.T) {
	links := destinations(6)
	links[0].Occurrences = 2
	links[1].Occurrences = 3

	checker := checkFunc(func(
		ctx context.Context,
		raw string,
	) (int, error) {
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > fetch.CheckTimeout {
			t.Error("missing worker check deadline")
		}

		switch raw {
		case links[0].URL:
			return 200, nil

		case links[1].URL:
			return 404, &fetch.Error{
				Kind:       fetch.HTTPStatus,
				StatusCode: 404,
			}

		case links[2].URL:
			return 0, &fetch.Error{
				Kind: fetch.Blocked,
			}

		case links[3].URL:
			return 204, nil

		case links[4].URL:
			return 0, &fetch.Error{
				Kind: fetch.Timeout,
			}

		default:
			return 302, &fetch.Error{
				Kind:       fetch.DNS,
				StatusCode: 302,
			}
		}
	})

	got := CheckLinks(context.Background(), checker, links)

	if got.Accessible != 2 ||
		got.Inaccessible != 3 ||
		got.InaccessibleOccurrences != 5 ||
		got.Blocked != 1 ||
		got.Unchecked != 0 ||
		got.Partial {
		t.Fatalf("unexpected summary: %+v", got)
	}

	for i, link := range links {
		if got.Results[i].URL != link.URL {
			t.Fatal("results are out of document order")
		}
	}

	if got.Results[5].State != LinkInaccessible ||
		got.Results[5].StatusCode != 302 {
		t.Fatal("redirect response incorrectly treated as success")
	}
}

func TestWorkerLimitAndStableOrder(t *testing.T) {
	links := destinations(20)

	entered := make(chan struct{}, len(links))
	release := make(chan struct{})

	var active atomic.Int32
	var peak atomic.Int32

	checker := checkFunc(func(
		ctx context.Context,
		_ string,
	) (int, error) {
		n := active.Add(1)
		defer active.Add(-1)

		for {
			old := peak.Load()
			if n <= old || peak.CompareAndSwap(old, n) {
				break
			}
		}

		entered <- struct{}{}

		select {
		case <-release:
			return 200, nil
		case <-ctx.Done():
			return 0, ctx.Err()
		}
	})

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan AccessibilitySummary, 1)

	go func() {
		done <- CheckLinks(ctx, checker, links)
	}()

	for i := 0; i < MaxLinkWorkers; i++ {
		select {
		case <-entered:
		case <-time.After(2 * time.Second):
			t.Fatal("workers did not run concurrently")
		}
	}

	select {
	case <-entered:
		t.Fatal("more than eight checks started")
	default:
	}

	close(release)

	select {
	case got := <-done:
		if peak.Load() != MaxLinkWorkers ||
			got.Accessible != len(links) {
			t.Fatalf(
				"peak=%d summary=%+v",
				peak.Load(),
				got,
			)
		}

		for i := range links {
			if got.Results[i].URL != links[i].URL {
				t.Fatal("unstable result order")
			}
		}

	case <-time.After(2 * time.Second):
		t.Fatal("workers failed to finish")
	}
}

func TestDestinationCap(t *testing.T) {
	var calls atomic.Int32

	got := CheckLinks(
		context.Background(),
		checkFunc(func(context.Context, string) (int, error) {
			calls.Add(1)
			return 200, nil
		}),
		destinations(MaxLinkDestinations+3),
	)

	if calls.Load() != MaxLinkDestinations ||
		got.Accessible != MaxLinkDestinations ||
		got.Unchecked != 3 ||
		!got.LimitReached ||
		!got.Partial ||
		len(got.Results) != MaxLinkDestinations {
		t.Fatalf(
			"calls=%d summary=%+v",
			calls.Load(),
			got,
		)
	}
}

func TestOverallDeadlineLeavesUnchecked(t *testing.T) {
	ctx, cancel := context.WithTimeout(
		context.Background(),
		20*time.Millisecond,
	)
	defer cancel()

	got := CheckLinks(
		ctx,
		checkFunc(func(
			ctx context.Context,
			_ string,
		) (int, error) {
			<-ctx.Done()
			return 0, ctx.Err()
		}),
		destinations(12),
	)

	if got.Unchecked != 12 ||
		got.Inaccessible != 0 ||
		!got.Partial ||
		!got.DeadlineReached {
		t.Fatalf("unexpected summary: %+v", got)
	}
}

func TestCanceledAndEmptyInputs(t *testing.T) {
	checker := checkFunc(func(
		context.Context,
		string,
	) (int, error) {
		t.Error("unexpected check")
		return 0, nil
	})

	got := CheckLinks(context.Background(), checker, nil)
	if got.Unchecked != 0 || got.Partial {
		t.Fatalf("unexpected empty result: %+v", got)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	got = CheckLinks(ctx, checker, destinations(3))

	if got.Unchecked != 3 || !got.Partial {
		t.Fatalf("unexpected canceled result: %+v", got)
	}
}

func TestDuplicateOccurrencesCheckedOnce(t *testing.T) {
	page, err := Analyze(
		context.Background(),
		[]byte(
			`<a href="/a#one">A</a>`+
				`<a href="/a#two">B</a>`+
				`<a href="/b">C</a>`,
		),
		"https://example.com/",
	)
	if err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	calls := make(map[string]int)

	got := CheckLinks(
		context.Background(),
		checkFunc(func(
			_ context.Context,
			raw string,
		) (int, error) {
			mu.Lock()
			calls[raw]++
			mu.Unlock()

			return 404, &fetch.Error{
				Kind:       fetch.HTTPStatus,
				StatusCode: 404,
			}
		}),
		page.Links.Destinations,
	)

	if len(calls) != 2 ||
		calls["https://example.com/a"] != 1 ||
		calls["https://example.com/b"] != 1 ||
		got.Inaccessible != 2 ||
		got.InaccessibleOccurrences != 3 {
		t.Fatalf("calls=%v summary=%+v", calls, got)
	}
}

func TestReasonsDoNotExposeDiagnosticErrors(t *testing.T) {
	got := classifyLink(
		destinations(1)[0],
		0,
		fmt.Errorf("https://example.com/?secret=hidden"),
	)

	if strings.Contains(got.Reason, "hidden") ||
		got.State != LinkInaccessible {
		t.Fatalf("unsafe result: %+v", got)
	}

	got = classifyLink(
		destinations(1)[0],
		0,
		&fetch.Error{Kind: fetch.InvalidURL},
	)

	if got.State != LinkBlocked {
		t.Fatalf("invalid destination state=%s", got.State)
	}
}
