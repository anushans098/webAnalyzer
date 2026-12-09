package analyzer

import (
	"net/netip"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// sameSiteHost reports whether two hostnames belong to the same
// registrable domain. IP addresses are compared as addresses.
func sameSiteHost(first, second string) bool {
	first = strings.TrimSuffix(strings.ToLower(first), ".")
	second = strings.TrimSuffix(strings.ToLower(second), ".")

	if first == "" || second == "" {
		return false
	}

	if first == second {
		return true
	}

	firstIP, firstIPErr := netip.ParseAddr(first)
	secondIP, secondIPErr := netip.ParseAddr(second)

	// IP addresses must never be grouped using domain suffix rules.
	if firstIPErr == nil || secondIPErr == nil {
		return firstIPErr == nil &&
			secondIPErr == nil &&
			firstIP.Unmap() == secondIP.Unmap()
	}

	firstDomain, err := publicsuffix.EffectiveTLDPlusOne(first)
	if err != nil {
		return false
	}

	secondDomain, err := publicsuffix.EffectiveTLDPlusOne(second)
	if err != nil {
		return false
	}

	return firstDomain == secondDomain
}
