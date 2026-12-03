package analyzer

import (
	"context"
	"testing"
)

func TestAnalyzeTitle(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		title   string
		display string
	}{
		{
			name:    "normal",
			input:   "<title>Example page</title>",
			title:   "Example page",
			display: "Example page",
		},
		{
			name:    "entities",
			input:   "<title>Fish &amp; Chips &lt;3</title>",
			title:   "Fish & Chips <3",
			display: "Fish & Chips <3",
		},
		{
			name:    "whitespace",
			input:   "<title> \n Hello\t world\u00a0 again \r\n </title>",
			title:   "Hello world again",
			display: "Hello world again",
		},
		{
			name:    "missing",
			input:   "<h1>Example</h1>",
			title:   "",
			display: "No title found",
		},
		{
			name:    "empty",
			input:   "<title></title>",
			title:   "",
			display: "No title found",
		},
		{
			name:    "whitespace only",
			input:   "<title> \n\t </title>",
			title:   "",
			display: "No title found",
		},
		{
			name:    "multiple",
			input:   "<head><title>First</title><title>Second</title></head>",
			title:   "First",
			display: "First",
		},
		{
			name:    "first empty",
			input:   "<head><title></title><title>Second</title></head>",
			title:   "",
			display: "No title found",
		},
		{
			name:    "SVG title is not page title",
			input:   "<svg><title>Diagram</title></svg>",
			title:   "",
			display: "No title found",
		},
		{
			name:    "HTML title before SVG",
			input:   "<title>Page</title><svg><title>Diagram</title></svg>",
			title:   "Page",
			display: "Page",
		},
		{
			name:    "imperfect markup",
			input:   "<title>Example</title><p><b>unfinished",
			title:   "Example",
			display: "Example",
		},
		{
			name:    "markup as text",
			input:   `<title>&lt;script&gt;alert(&quot;x&quot;)&lt;/script&gt;</title>`,
			title:   `<script>alert("x")</script>`,
			display: `<script>alert("x")</script>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Analyze(
				context.Background(),
				[]byte(tt.input),
				"https://example.com/docs/page",
			)
			if err != nil {
				t.Fatal(err)
			}

			if got.Title != tt.title ||
				got.TitleDisplay() != tt.display {
				t.Fatalf(
					"Title=%q display=%q, want %q and %q",
					got.Title,
					got.TitleDisplay(),
					tt.title,
					tt.display,
				)
			}
		})
	}
}
