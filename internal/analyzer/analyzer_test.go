package analyzer

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestAnalyzeHTMLVersion(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		status  DoctypeStatus
		display string
	}{
		{
			name:    "HTML5",
			input:   "<!doctype html><html></html>",
			status:  Recognized,
			display: "HTML5",
		},
		{
			name:    "mixed case",
			input:   "<!DoCtYpE HTML><p>ok",
			status:  Recognized,
			display: "HTML5",
		},
		{
			name:    "legacy compat",
			input:   `<!doctype html SYSTEM "about:legacy-compat">`,
			status:  Recognized,
			display: "HTML5",
		},
		{
			name:    "imperfect markup",
			input:   "<!doctype html><title>Example</title><p><b>unfinished",
			status:  Recognized,
			display: "HTML5",
		},
		{
			name:    "comments before doctype",
			input:   "<!-- comment -->\n<!doctype html><p>ok",
			status:  Recognized,
			display: "HTML5",
		},
		{
			name:    "missing",
			input:   "<html><body>ok</body></html>",
			status:  Missing,
			display: "Unknown / no doctype",
		},
		{
			name:    "empty",
			input:   "",
			status:  Missing,
			display: "Unknown / no doctype",
		},
		{
			name:    "do not infer from tags",
			input:   "<main><article><video></video></article></main>",
			status:  Missing,
			display: "Unknown / no doctype",
		},
		{
			name:    "doctype in comment",
			input:   "<!-- <!doctype html> --><p>ok",
			status:  Missing,
			display: "Unknown / no doctype",
		},
		{
			name:    "late doctype ignored",
			input:   "<html><body><!doctype html></body></html>",
			status:  Missing,
			display: "Unknown / no doctype",
		},
		{
			name:    "unknown public ID",
			input:   `<!doctype html PUBLIC "-//EXAMPLE//DTD CUSTOM//EN">`,
			status:  Unrecognized,
			display: "Unrecognized doctype",
		},
		{
			name:    "unknown system ID",
			input:   `<!doctype html SYSTEM "https://example.com/custom.dtd">`,
			status:  Unrecognized,
			display: "Unrecognized doctype",
		},
		{
			name:    "empty public ID",
			input:   `<!doctype html PUBLIC "">`,
			status:  Unrecognized,
			display: "Unrecognized doctype",
		},
		{
			name:    "non HTML doctype",
			input:   "<!doctype svg><svg></svg>",
			status:  Unrecognized,
			display: "Unrecognized doctype",
		},
		{
			name:    "first doctype wins",
			input:   `<!doctype html PUBLIC "custom"><!doctype html>`,
			status:  Unrecognized,
			display: "Unrecognized doctype",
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

			if got.HTMLVersion.Status != tt.status ||
				got.HTMLVersion.Display() != tt.display {
				t.Fatalf(
					"finding=%+v display=%q",
					got.HTMLVersion,
					got.HTMLVersion.Display(),
				)
			}
		})
	}
}

func TestSupportedLegacyDoctypes(t *testing.T) {
	tests := []struct {
		publicID string
		systemID string
		version  string
	}{
		{
			"-//W3C//DTD HTML 4.01//EN",
			"http://www.w3.org/TR/html4/strict.dtd",
			"HTML 4.01 Strict",
		},
		{
			"-//W3C//DTD HTML 4.01 Transitional//EN",
			"http://www.w3.org/TR/html4/loose.dtd",
			"HTML 4.01 Transitional",
		},
		{
			"-//W3C//DTD HTML 4.01 Frameset//EN",
			"http://www.w3.org/TR/html4/frameset.dtd",
			"HTML 4.01 Frameset",
		},
		{
			"-//W3C//DTD XHTML 1.0 Strict//EN",
			"http://www.w3.org/TR/xhtml1/DTD/xhtml1-strict.dtd",
			"XHTML 1.0 Strict",
		},
		{
			"-//W3C//DTD XHTML 1.0 Transitional//EN",
			"http://www.w3.org/TR/xhtml1/DTD/xhtml1-transitional.dtd",
			"XHTML 1.0 Transitional",
		},
		{
			"-//W3C//DTD XHTML 1.0 Frameset//EN",
			"http://www.w3.org/TR/xhtml1/DTD/xhtml1-frameset.dtd",
			"XHTML 1.0 Frameset",
		},
		{
			"-//W3C//DTD XHTML 1.1//EN",
			"http://www.w3.org/TR/xhtml11/DTD/xhtml11.dtd",
			"XHTML 1.1",
		},
	}

	for _, tt := range tests {
		t.Run(tt.version, func(t *testing.T) {
			input := `<!DOCTYPE html PUBLIC "` +
				tt.publicID + `" "` +
				tt.systemID + `"><html></html>`

			got, err := Analyze(
				context.Background(),
				[]byte(input),
				"https://example.com/docs/page",
			)
			if err != nil {
				t.Fatal(err)
			}

			want := DoctypeFinding{
				Status:   Recognized,
				Version:  tt.version,
				Name:     "html",
				PublicID: tt.publicID,
				SystemID: tt.systemID,
			}

			if got.HTMLVersion != want {
				t.Fatalf(
					"got %+v, want %+v",
					got.HTMLVersion,
					want,
				)
			}
		})
	}
}

func TestLegacyPublicIDWithAlternateSystemID(t *testing.T) {
	input := `<!DOCTYPE html PUBLIC "-//W3C//DTD XHTML 1.1//EN" "http://127.0.0.1/private.dtd">`

	got, err := Analyze(
		context.Background(),
		[]byte(input),
		"https://example.com/docs/page",
	)
	if err != nil {
		t.Fatal(err)
	}

	if got.HTMLVersion.Display() != "XHTML 1.1" {
		t.Fatalf("got %+v", got.HTMLVersion)
	}
}

func TestAnalyzeCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := Analyze(ctx, []byte("<!doctype html>"), "https://example.com/docs/page")

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestContextReaderCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())

	reader := contextReader{
		ctx:    ctx,
		reader: strings.NewReader("<!doctype html>"),
	}

	cancel()

	_, err := reader.Read(make([]byte, 32))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

func TestAnalyzeRejectsExcessiveDepth(t *testing.T) {
	input := "<!doctype html>" + strings.Repeat("<div>", 600)

	_, err := Analyze(
		context.Background(),
		[]byte(input),
		"https://example.com/docs/page",
	)

	if err == nil {
		t.Fatal("expected a parser depth-limit error")
	}
}
