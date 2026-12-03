package analyzer

import (
	"context"
	"testing"
)

func TestAnalyzeHeadings(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  [6]int
	}{
		{
			name: "mixed",
			input: "<h1>Main</h1><h2>A</h2><h3>B</h3>" +
				"<h4>C</h4><h5>D</h5><h6>E</h6>",
			want: [6]int{1, 1, 1, 1, 1, 1},
		},
		{
			name:  "repeated",
			input: "<h2>A</h2><h2>B</h2><h2>C</h2>",
			want:  [6]int{0, 3, 0, 0, 0, 0},
		},
		{
			name:  "empty",
			input: "<h1></h1><h2> </h2>",
			want:  [6]int{1, 1, 0, 0, 0, 0},
		},
		{
			name:  "none",
			input: "<p>No headings</p>",
			want:  [6]int{},
		},
		{
			name:  "malformed",
			input: "<h1>first<h2>second<h2>third<h6>last",
			want:  [6]int{1, 2, 0, 0, 0, 1},
		},
		{
			name: "hidden",
			input: `<h2 hidden>A</h2>` +
				`<h3 style="display:none">B</h3>`,
			want: [6]int{0, 1, 1, 0, 0, 0},
		},
		{
			name:  "uppercase",
			input: "<H1>A</H1><H6>B</H6>",
			want:  [6]int{1, 0, 0, 0, 0, 1},
		},
		{
			name: "text is not a heading",
			input: `<script>const text = "<h1>Fake</h1>";</script>` +
				`<!-- <h2>Fake</h2> -->` +
				`<h7>Other</h7>` +
				`<div role="heading" aria-level="1">ARIA heading</div>`,
			want: [6]int{},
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

			if got.Headings != tt.want {
				t.Fatalf(
					"Headings=%v, want %v",
					got.Headings,
					tt.want,
				)
			}
		})
	}
}

func TestAnalyzeCombinedFindings(t *testing.T) {
	input := "<!doctype html>" +
		"<title>Hello &amp; welcome</title>" +
		"<h1>Main</h1><h2>Section</h2>"

	got, err := Analyze(
		context.Background(),
		[]byte(input),
		"https://example.com/docs/page",
	)
	if err != nil {
		t.Fatal(err)
	}

	if got.HTMLVersion.Display() != "HTML5" ||
		got.Title != "Hello & welcome" ||
		got.Headings != [6]int{1, 1, 0, 0, 0, 0} {
		t.Fatalf("unexpected result: %+v", got)
	}
}
