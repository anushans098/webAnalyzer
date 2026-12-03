package analyzer

import (
	"context"
	"errors"
	"net/url"
	"reflect"
	"testing"
)

func TestLinkCountsAndDeduplication(t *testing.T) {
	input := `
<a href="/about#one">A</a>
<a href="/about#two">B</a>
<a href="https://EXAMPLE.com:8443/account">C</a>
<a href="http://example.com/plain">D</a>
<a href="//other.example/news">E</a>
<a href="https://www.example.com/">F</a>
<a href="mailto:person@example.com">Mail</a>
<a href="#top">Top</a>
<a href="">Empty</a>
<a>No href</a>
<a href="%zz">Invalid</a>
<a href="javascript:void(0)">Script</a>
<a href="tel:123">Call</a>`

	got, err := Analyze(
		context.Background(),
		[]byte(input),
		"https://example.com/docs/page?old=1",
	)
	if err != nil {
		t.Fatal(err)
	}

	if got.Links.Internal != 4 ||
		got.Links.External != 2 ||
		got.Links.Excluded != 6 {
		t.Fatalf("unexpected counts: %+v", got.Links)
	}

	want := []LinkDestination{
		{
			URL:         "https://example.com/about",
			Internal:    true,
			Occurrences: 2,
		},
		{
			URL:         "https://example.com:8443/account",
			Internal:    true,
			Occurrences: 1,
		},
		{
			URL:         "http://example.com/plain",
			Internal:    true,
			Occurrences: 1,
		},
		{
			URL:         "https://other.example/news",
			Internal:    false,
			Occurrences: 1,
		},
		{
			URL:         "https://www.example.com/",
			Internal:    false,
			Occurrences: 1,
		},
	}

	if !reflect.DeepEqual(got.Links.Destinations, want) {
		t.Fatalf(
			"destinations=%+v, want %+v",
			got.Links.Destinations,
			want,
		)
	}
}

func TestLinkResolution(t *testing.T) {
	tests := []struct {
		name     string
		page     string
		input    string
		want     string
		internal int
		external int
	}{
		{
			name:     "relative",
			page:     "https://example.com/docs/page",
			input:    `<a href="next">Next</a>`,
			want:     "https://example.com/docs/next",
			internal: 1,
		},
		{
			name:     "final page host",
			page:     "https://new.example/folder/page",
			input:    `<a href="https://old.example/">Old</a>`,
			want:     "https://old.example/",
			external: 1,
		},
		{
			name: "external base",
			page: "https://example.com/docs/page",
			input: `<base href="https://cdn.example/assets/">` +
				`<a href="item">Item</a>`,
			want:     "https://cdn.example/assets/item",
			external: 1,
		},
		{
			name: "skip invalid base",
			page: "https://example.com/docs/page",
			input: `<base href="javascript:void(0)">` +
				`<base href="/assets/">` +
				`<base href="/ignored/">` +
				`<a href="item">Item</a>`,
			want:     "https://example.com/assets/item",
			internal: 1,
		},
		{
			name: "empty base wins",
			page: "https://example.com/docs/page",
			input: `<base href="">` +
				`<base href="/ignored/">` +
				`<a href="item">Item</a>`,
			want:     "https://example.com/docs/item",
			internal: 1,
		},
		{
			name: "IPv6 same host",
			page: "https://[2606:4700:4700::1111]/",
			input: `<a href="http://[2606:4700:4700::1111]:8080/a">` +
				`A</a>`,
			want:     "http://[2606:4700:4700::1111]:8080/a",
			internal: 1,
		},
		{
			name:     "private destination is only classified",
			page:     "https://example.com/",
			input:    `<a href="http://127.0.0.1/private">Private</a>`,
			want:     "http://127.0.0.1/private",
			external: 1,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Analyze(
				context.Background(),
				[]byte(tt.input),
				tt.page,
			)
			if err != nil {
				t.Fatal(err)
			}

			links := got.Links

			if links.Internal != tt.internal ||
				links.External != tt.external ||
				links.Excluded != 0 ||
				len(links.Destinations) != 1 ||
				links.Destinations[0].URL != tt.want {
				t.Fatalf("unexpected links: %+v", links)
			}
		})
	}
}

func TestBaseAppliesToEarlierAnchors(t *testing.T) {
	input := `<a href="before">Before</a>` +
		`<base href="https://cdn.example/assets/">` +
		`<a href="after">After</a>`

	got, err := Analyze(
		context.Background(),
		[]byte(input),
		"https://example.com/docs/page",
	)
	if err != nil {
		t.Fatal(err)
	}

	destinations := got.Links.Destinations

	if len(destinations) != 2 ||
		destinations[0].URL != "https://cdn.example/assets/before" ||
		destinations[1].URL != "https://cdn.example/assets/after" {
		t.Fatalf("unexpected destinations: %+v", destinations)
	}
}

func TestQueryStringsRemainDistinct(t *testing.T) {
	input := `<a href="?id=1#one">A</a>` +
		`<a href="?id=1#two">B</a>` +
		`<a href="?id=2">C</a>`

	got, err := Analyze(
		context.Background(),
		[]byte(input),
		"https://example.com/page",
	)
	if err != nil {
		t.Fatal(err)
	}

	links := got.Links

	if links.Internal != 3 ||
		len(links.Destinations) != 2 ||
		links.Destinations[0].URL != "https://example.com/page?id=1" ||
		links.Destinations[0].Occurrences != 2 ||
		links.Destinations[1].URL != "https://example.com/page?id=2" {
		t.Fatalf("unexpected links: %+v", links)
	}
}

func TestInvalidDestinationsExcluded(t *testing.T) {
	input := `<a href="http:///missing">A</a>` +
		`<a href="//">B</a>` +
		`<a href="https://example.com:0/">C</a>` +
		`<a href="http://[not-ip]/">D</a>` +
		`<a href="data:text/plain,hello">E</a>`

	got, err := Analyze(
		context.Background(),
		[]byte(input),
		"https://example.com/page",
	)
	if err != nil {
		t.Fatal(err)
	}

	if got.Links.Excluded != 5 ||
		len(got.Links.Destinations) != 0 {
		t.Fatalf("unexpected links: %+v", got.Links)
	}
}

func TestInvalidPageURL(t *testing.T) {
	for _, raw := range []string{
		"",
		"/relative",
		"ftp://example.com",
		"https://user:pass@example.com",
		"https://example.com:65536",
	} {
		if _, err := Analyze(
			context.Background(),
			[]byte("<p>Page</p>"),
			raw,
		); err == nil {
			t.Fatalf("accepted invalid page URL %q", raw)
		}
	}
}

func TestLinkSummaryCancellation(t *testing.T) {
	base, _ := url.Parse("https://example.com/")

	collector := linkCollector{
		pageURL: base,
		baseURL: base,
		hrefs:   []string{"/about"},
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := collector.summarize(ctx)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}
