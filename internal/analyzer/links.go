package analyzer

import (
	"context"
	"errors"
	"net/netip"
	"net/url"
	"strconv"
	"strings"

	"golang.org/x/net/html"
)

type LinkDestination struct {
	URL         string
	Internal    bool
	Occurrences int
}

type LinkSummary struct {
	Internal     int
	External     int
	Excluded     int
	Destinations []LinkDestination
}

type linkCollector struct {
	pageURL   *url.URL
	baseURL   *url.URL
	baseFound bool
	hrefs     []string
}

func (c *linkCollector) collect(node *html.Node) {
	if node.Type != html.ElementNode ||
		node.Namespace != "" {
		return
	}

	if node.Data != "a" && node.Data != "base" {
		return
	}

	href, ok := attribute(node, "href")
	if !ok {
		return
	}

	if node.Data == "a" {
		c.hrefs = append(c.hrefs, href)
		return
	}

	if !c.baseFound {
		if base, err := resolveHTTP(c.pageURL, href); err == nil {
			c.baseURL = base
			c.baseFound = true
		}
	}
}

func attribute(node *html.Node, key string) (string, bool) {
	for _, attr := range node.Attr {
		if attr.Namespace == "" && attr.Key == key {
			return attr.Val, true
		}
	}

	return "", false
}

func validHTTPURL(u *url.URL) bool {
	if u == nil ||
		(u.Scheme != "http" && u.Scheme != "https") ||
		u.Hostname() == "" ||
		u.Opaque != "" {
		return false
	}

	if strings.HasSuffix(u.Host, ":") {
		return false
	}

	if port := u.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return false
		}
	}

	if strings.HasPrefix(u.Host, "[") {
		addr, err := netip.ParseAddr(u.Hostname())
		return err == nil && addr.Is6()
	}

	return !strings.ContainsAny(u.Hostname(), ":%")
}

func resolveHTTP(
	base *url.URL,
	raw string,
) (*url.URL, error) {
	raw = strings.TrimSpace(raw)

	ref, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}

	invalidAbsolute := ref.IsAbs() && !validHTTPURL(ref)
	emptyNetworkHost := strings.HasPrefix(raw, "//") &&
		ref.Host == ""

	if invalidAbsolute || emptyNetworkHost {
		return nil, errors.New("invalid HTTP reference")
	}

	resolved := base.ResolveReference(ref)

	if !validHTTPURL(resolved) {
		return nil, errors.New("not an HTTP destination")
	}

	resolved.Scheme = strings.ToLower(resolved.Scheme)
	resolved.Host = strings.ToLower(resolved.Host)

	// Fragments do not identify a different HTTP resource.
	resolved.Fragment = ""
	resolved.RawFragment = ""

	return resolved, nil
}

func (c *linkCollector) summarize(
	ctx context.Context,
) (LinkSummary, error) {
	var summary LinkSummary

	// Maps a normalized URL to its position in Destinations.
	seen := make(map[string]int)

	for _, raw := range c.hrefs {
		if err := ctx.Err(); err != nil {
			return LinkSummary{}, err
		}

		href := strings.TrimSpace(raw)

		if href == "" || strings.HasPrefix(href, "#") {
			summary.Excluded++
			continue
		}

		destination, err := resolveHTTP(c.baseURL, href)
		if err != nil {
			summary.Excluded++
			continue
		}

		internal := strings.EqualFold(
			destination.Hostname(),
			c.pageURL.Hostname(),
		)

		if internal {
			summary.Internal++
		} else {
			summary.External++
		}

		key := destination.String()

		if index, ok := seen[key]; ok {
			summary.Destinations[index].Occurrences++
			continue
		}

		seen[key] = len(summary.Destinations)

		summary.Destinations = append(
			summary.Destinations,
			LinkDestination{
				URL:         key,
				Internal:    internal,
				Occurrences: 1,
			},
		)
	}

	return summary, nil
}
