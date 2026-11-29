package fetch

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

var deniedV4 = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.31.196.0/24"),
	netip.MustParsePrefix("192.52.193.0/24"),
	netip.MustParsePrefix("192.88.99.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("192.175.48.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
}

var globalV6 = netip.MustParsePrefix("2000::/3")

var deniedV6 = []netip.Prefix{
	netip.MustParsePrefix("2001::/23"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("2620:4f:8000::/48"),
	netip.MustParsePrefix("3fff::/20"),
}

func publicAddress(addr netip.Addr) bool {
	if !addr.IsValid() || addr.Zone() != "" {
		return false
	}

	// Apply the IPv4 policy to IPv4-mapped IPv6 addresses.
	addr = addr.Unmap()

	if !addr.IsGlobalUnicast() || addr.IsPrivate() {
		return false
	}

	if addr.Is4() {
		for _, block := range deniedV4 {
			if block.Contains(addr) {
				return false
			}
		}

		return true
	}

	// Restrict IPv6 to the selected global-unicast range.
	// This excludes ULA, link-local, site-local, multicast and NAT64 prefixes.
	if !globalV6.Contains(addr) {
		return false
	}

	for _, block := range deniedV6 {
		if block.Contains(addr) {
			return false
		}
	}

	return true
}

func checkURL(u *url.URL) error {
	if u == nil ||
		(u.Scheme != "http" && u.Scheme != "https") ||
		u.Hostname() == "" ||
		u.User != nil ||
		u.Opaque != "" {
		return &Error{Kind: InvalidURL}
	}

	if strings.HasSuffix(u.Host, ":") {
		return &Error{Kind: InvalidURL}
	}

	if port := u.Port(); port != "" {
		number, err := strconv.Atoi(port)
		if err != nil || number < 1 || number > 65535 {
			return &Error{Kind: InvalidURL}
		}
	}

	if addr, err := netip.ParseAddr(u.Hostname()); err == nil {
		if !publicAddress(addr) {
			return &Error{Kind: Blocked}
		}
	} else if strings.ContainsAny(u.Hostname(), ":%") ||
		strings.HasPrefix(u.Host, "[") {
		return &Error{Kind: InvalidURL}
	}

	return nil
}

type lookupFunc func(
	context.Context,
	string,
	string,
) ([]netip.Addr, error)

type dialFunc func(
	context.Context,
	string,
	string,
) (net.Conn, error)

type approvedTarget struct {
	host      string
	addresses []netip.Addr
}

type targetKey struct{}

func approvedAddresses(
	ctx context.Context,
	host string,
	lookup lookupFunc,
) ([]netip.Addr, error) {
	var addresses []netip.Addr

	if addr, err := netip.ParseAddr(host); err == nil {
		addresses = []netip.Addr{addr}
	} else {
		var err error

		addresses, err = lookup(ctx, "ip", host)
		if err != nil {
			return nil, err
		}
	}

	if len(addresses) == 0 {
		return nil, &net.DNSError{
			Err:        "no addresses",
			Name:       host,
			IsNotFound: true,
		}
	}

	// Validate every answer before permitting any connection.
	for _, addr := range addresses {
		if !publicAddress(addr) {
			return nil, &Error{Kind: Blocked}
		}
	}

	return addresses, nil
}

// This wrapper runs for every request, including redirect hops and requests
// that might reuse an existing connection.
type policyTransport struct {
	base   http.RoundTripper
	lookup lookupFunc
}

func (t *policyTransport) RoundTrip(
	req *http.Request,
) (*http.Response, error) {
	if err := checkURL(req.URL); err != nil {
		return nil, err
	}

	addresses, err := approvedAddresses(
		req.Context(),
		req.URL.Hostname(),
		t.lookup,
	)
	if err != nil {
		return nil, err
	}

	target := approvedTarget{
		host:      req.URL.Hostname(),
		addresses: addresses,
	}

	ctx := context.WithValue(req.Context(), targetKey{}, target)

	return t.base.RoundTrip(req.Clone(ctx))
}

func dialApproved(dial dialFunc) dialFunc {
	return func(
		ctx context.Context,
		network string,
		address string,
	) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil {
			return nil, &Error{
				Kind:  Blocked,
				Cause: err,
			}
		}

		target, ok := ctx.Value(targetKey{}).(approvedTarget)
		if !ok ||
			!strings.EqualFold(target.host, host) ||
			len(target.addresses) == 0 {
			return nil, &Error{Kind: Blocked}
		}

		var lastErr error

		for _, addr := range target.addresses {
			if !publicAddress(addr) {
				return nil, &Error{Kind: Blocked}
			}

			if err := ctx.Err(); err != nil {
				return nil, err
			}

			// Pass a numeric IP to the real dialer: no second DNS lookup.
			conn, err := dial(
				ctx,
				network,
				net.JoinHostPort(addr.Unmap().String(), port),
			)
			if err == nil {
				return conn, nil
			}

			lastErr = err
		}

		if lastErr == nil {
			lastErr = errors.New("no usable addresses")
		}

		return nil, lastErr
	}
}
