package analyzer

import (
	"context"
	"testing"
)

func TestSameSiteHost(t *testing.T) {
	tests := []struct {
		name   string
		first  string
		second string
		want   bool
	}{
		{
			name:   "same hostname",
			first:  "example.com",
			second: "example.com",
			want:   true,
		},
		{
			name:   "case insensitive",
			first:  "EN-GB.FACEBOOK.COM",
			second: "www.facebook.com",
			want:   true,
		},
		{
			name:   "Facebook sibling subdomains",
			first:  "en-gb.facebook.com",
			second: "www.facebook.com",
			want:   true,
		},
		{
			name:   "Facebook root domain",
			first:  "en-gb.facebook.com",
			second: "facebook.com",
			want:   true,
		},
		{
			name:   "nested subdomain",
			first:  "example.com",
			second: "a.b.example.com",
			want:   true,
		},
		{
			name:   "terminal DNS dot",
			first:  "example.com.",
			second: "www.example.com",
			want:   true,
		},
		{
			name:   "multi label public suffix",
			first:  "news.example.co.uk",
			second: "shop.example.co.uk",
			want:   true,
		},
		{
			name:   "different registrable domains",
			first:  "example.co.uk",
			second: "other.co.uk",
			want:   false,
		},
		{
			name:   "different top level domains",
			first:  "example.com",
			second: "example.org",
			want:   false,
		},
		{
			name:   "deceptive suffix",
			first:  "facebook.com",
			second: "facebook.com.evil.com",
			want:   false,
		},
		{
			name:   "deceptive prefix",
			first:  "facebook.com",
			second: "notfacebook.com",
			want:   false,
		},
		{
			name:   "different private suffix tenants",
			first:  "alice.github.io",
			second: "bob.github.io",
			want:   false,
		},
		{
			name:   "same private suffix tenant",
			first:  "alice.github.io",
			second: "docs.alice.github.io",
			want:   true,
		},
		{
			name:   "same IPv4",
			first:  "8.8.8.8",
			second: "8.8.8.8",
			want:   true,
		},
		{
			name:   "different IPv4 addresses",
			first:  "8.8.8.8",
			second: "9.8.8.8",
			want:   false,
		},
		{
			name:   "equivalent IPv6 representations",
			first:  "2606:4700:4700::1111",
			second: "2606:4700:4700:0:0:0:0:1111",
			want:   true,
		},
		{
			name:   "mapped IPv4",
			first:  "::ffff:8.8.8.8",
			second: "8.8.8.8",
			want:   true,
		},
		{
			name:   "IP and hostname are different",
			first:  "8.8.8.8",
			second: "dns.google",
			want:   false,
		},
		{
			name:   "same single label hostname",
			first:  "localhost",
			second: "LOCALHOST",
			want:   true,
		},
		{
			name:   "different single label hostnames",
			first:  "localhost",
			second: "otherhost",
			want:   false,
		},
		{
			name:   "public suffix has no registrable domain",
			first:  "co.uk",
			second: "example.co.uk",
			want:   false,
		},
		{
			name:   "empty hostname",
			first:  "",
			second: "example.com",
			want:   false,
		},
		{
			name:   "both empty",
			first:  "",
			second: "",
			want:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sameSiteHost(tt.first, tt.second); got != tt.want {
				t.Fatalf(
					"sameSiteHost(%q, %q) = %v, want %v",
					tt.first,
					tt.second,
					got,
					tt.want,
				)
			}

			if got := sameSiteHost(tt.second, tt.first); got != tt.want {
				t.Fatalf(
					"reverse comparison = %v, want %v",
					got,
					tt.want,
				)
			}
		})
	}
}

func TestFacebookLinkClassification(t *testing.T) {
	input := `
<a href="/login/">Relative login</a>
<a href="https://www.facebook.com/help/">Help</a>
<a href="https://facebook.com/privacy/">Privacy</a>
<a href="http://m.facebook.com:8080/about/">About</a>
<a href="https://www.facebook.com/help/#contact">Help again</a>
<a href="https://facebook.com.evil.com/">Unrelated site</a>
<a href="https://example.com/">External site</a>
`

	got, err := Analyze(
		context.Background(),
		[]byte(input),
		"https://en-gb.facebook.com/login/",
	)
	if err != nil {
		t.Fatal(err)
	}

	links := got.Links

	if links.Internal != 5 ||
		links.External != 2 ||
		links.Excluded != 0 {
		t.Fatalf("unexpected counts: %+v", links)
	}

	if len(links.Destinations) != 6 {
		t.Fatalf(
			"destinations = %d, want 6",
			len(links.Destinations),
		)
	}

	for index, destination := range links.Destinations {
		wantInternal := index < 4

		if destination.Internal != wantInternal {
			t.Errorf(
				"destination %q: Internal = %v, want %v",
				destination.URL,
				destination.Internal,
				wantInternal,
			)
		}
	}

	help := links.Destinations[1]

	if help.URL != "https://www.facebook.com/help/" ||
		help.Occurrences != 2 {
		t.Fatalf("unexpected deduplicated help link: %+v", help)
	}
}
