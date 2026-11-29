package web

import (
	"strings"
	"testing"
)

func TestValidateURL(t *testing.T) {
	tests := []struct {
		name  string
		input string
		valid bool
	}{
		{"HTTP", "http://example.com", true},
		{"HTTPS", "https://example.com/page?q=go#title", true},
		{"port", "https://example.com:8443", true},
		{"IPv4 syntax", "http://192.0.2.1", true},
		{"IPv6 syntax", "https://[2001:db8::1]:443", true},
		{"encoded space", "https://example.com/a%20b", true},
		{"URL in query", "https://example.com/?next=https://other.example", true},

		{"empty", "", false},
		{"whitespace", "   ", false},
		{"relative", "/page", false},
		{"missing scheme", "example.com", false},
		{"unsupported scheme", "ftp://example.com", false},
		{"missing hostname", "https:///page", false},
		{"opaque URL", "https:example.com", false},
		{"credentials", "https://user:secret@example.com", false},
		{"username only", "https://user@example.com", false},
		{"space-separated URLs", "https://example.com https://other.example", false},
		{"line-separated URLs", "https://example.com\nhttps://other.example", false},
		{"malformed escape", "https://example.com/%zz", false},
		{"invalid hostname", "https://bad_host.example", false},
		{"empty label", "https://example..com", false},
		{"leading hyphen", "https://-example.com", false},
		{"invalid IPv6", "https://[not-an-ip]", false},
		{"empty port", "https://example.com:", false},
		{"nonnumeric port", "https://example.com:abc", false},
		{"zero port", "https://example.com:0", false},
		{"large port", "https://example.com:65536", false},
		{"too long", "https://example.com/" + strings.Repeat("a", maxURLLength), false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := validateURL(tt.input)

			if !tt.valid {
				if err == nil {
					t.Fatal("expected validation error")
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got == nil || got.Hostname() == "" {
				t.Fatal("expected a parsed URL with a hostname")
			}
		})
	}
}
