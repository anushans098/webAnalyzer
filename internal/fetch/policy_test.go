package fetch

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"testing"
)

func TestPublicAddress(t *testing.T) {
	allowed := []string{
		"8.8.8.8",
		"1.1.1.1",
		"2606:4700:4700::1111",
		"::ffff:8.8.8.8",
	}

	for _, raw := range allowed {
		if !publicAddress(netip.MustParseAddr(raw)) {
			t.Errorf("public address rejected: %s", raw)
		}
	}

	blocked := []string{
		"0.0.0.0",
		"10.1.2.3",
		"100.64.0.1",
		"127.0.0.1",
		"169.254.169.254",
		"172.16.0.1",
		"192.0.0.9",
		"192.0.2.1",
		"192.31.196.1",
		"192.52.193.1",
		"192.88.99.1",
		"192.168.1.1",
		"192.175.48.1",
		"198.18.0.1",
		"198.51.100.1",
		"203.0.113.1",
		"224.0.0.1",
		"240.0.0.1",
		"255.255.255.255",
		"::",
		"::1",
		"::ffff:127.0.0.1",
		"::ffff:10.0.0.1",
		"64:ff9b::7f00:1",
		"64:ff9b:1::1",
		"100::1",
		"2001::1",
		"2001:db8::1",
		"2002:7f00:1::",
		"2620:4f:8000::1",
		"3fff::1",
		"5f00::1",
		"fc00::1",
		"fe80::1",
		"fec0::1",
		"ff02::1",
		"fe80::1%eth0",
	}

	for _, raw := range blocked {
		if publicAddress(netip.MustParseAddr(raw)) {
			t.Errorf("forbidden address allowed: %s", raw)
		}
	}

	if publicAddress(netip.Addr{}) {
		t.Error("invalid address allowed")
	}
}

func TestMixedDNSRejectsBeforeTransport(t *testing.T) {
	called := false

	rt := &policyTransport{
		base: roundTripFunc(
			func(*http.Request) (*http.Response, error) {
				called = true
				return nil, errors.New("must not be called")
			},
		),
		lookup: func(
			context.Context,
			string,
			string,
		) ([]netip.Addr, error) {
			return []netip.Addr{
				netip.MustParseAddr("8.8.8.8"),
				netip.MustParseAddr("127.0.0.1"),
			}, nil
		},
	}

	req, _ := http.NewRequest(
		http.MethodGet,
		"http://mixed.example",
		nil,
	)

	_, err := rt.RoundTrip(req)
	assertKind(t, err, Blocked, 0)

	if called {
		t.Fatal("mixed DNS answer reached the network transport")
	}
}

func TestPolicyRechecksDNSOnEveryRequest(t *testing.T) {
	lookups := 0
	requests := 0

	c := unitClient(roundTripFunc(
		func(req *http.Request) (*http.Response, error) {
			requests++
			return htmlResponse(req, "ok"), nil
		},
	))

	c.http.Transport.(*policyTransport).lookup = func(
		context.Context,
		string,
		string,
	) ([]netip.Addr, error) {
		lookups++

		if lookups == 1 {
			return []netip.Addr{
				netip.MustParseAddr("8.8.8.8"),
			}, nil
		}

		return []netip.Addr{
			netip.MustParseAddr("127.0.0.1"),
		}, nil
	}

	if _, err := c.Fetch(
		context.Background(),
		"http://rebind.example",
	); err != nil {
		t.Fatal(err)
	}

	_, err := c.Fetch(
		context.Background(),
		"http://rebind.example",
	)
	assertKind(t, err, Blocked, 0)

	if requests != 1 {
		t.Fatalf("transport requests=%d, want 1", requests)
	}
}

func TestDialUsesApprovedSnapshotWithoutDNS(t *testing.T) {
	lookupCalls := 0
	var destination string

	first, second := net.Pipe()
	defer second.Close()

	dial := dialApproved(func(
		_ context.Context,
		_ string,
		address string,
	) (net.Conn, error) {
		destination = address
		return first, nil
	})

	rt := &policyTransport{
		lookup: func(
			context.Context,
			string,
			string,
		) ([]netip.Addr, error) {
			lookupCalls++

			return []netip.Addr{
				netip.MustParseAddr("8.8.8.8"),
			}, nil
		},
		base: roundTripFunc(
			func(req *http.Request) (*http.Response, error) {
				if req.URL.Hostname() != "public.example" {
					t.Error("original hostname was replaced")
				}

				conn, err := dial(
					req.Context(),
					"tcp",
					"public.example:443",
				)
				if err != nil {
					return nil, err
				}
				_ = conn.Close()

				return htmlResponse(req, "ok"), nil
			},
		),
	}

	req, _ := http.NewRequest(
		http.MethodGet,
		"https://public.example",
		nil,
	)

	resp, err := rt.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()

	if lookupCalls != 1 || destination != "8.8.8.8:443" {
		t.Fatalf(
			"lookups=%d destination=%s",
			lookupCalls,
			destination,
		)
	}

	// A connection without a validated snapshot is rejected.
	_, err = dial(
		context.Background(),
		"tcp",
		"public.example:443",
	)
	assertKind(t, err, Blocked, 0)
}

func TestDialFallbackAndCancellation(t *testing.T) {
	attempts := 0

	dial := dialApproved(func(
		context.Context,
		string,
		string,
	) (net.Conn, error) {
		attempts++
		return nil, errors.New("connection refused")
	})

	ctx := context.WithValue(
		context.Background(),
		targetKey{},
		approvedTarget{
			host: "public.example",
			addresses: []netip.Addr{
				netip.MustParseAddr("8.8.8.8"),
				netip.MustParseAddr("1.1.1.1"),
			},
		},
	)

	if _, err := dial(
		ctx,
		"tcp",
		"public.example:80",
	); err == nil || attempts != 2 {
		t.Fatalf("attempts=%d err=%v", attempts, err)
	}

	canceled, cancel := context.WithCancel(ctx)
	cancel()

	if _, err := dial(
		canceled,
		"tcp",
		"public.example:80",
	); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected cancellation, got %v", err)
	}
}

func TestProductionConfiguration(t *testing.T) {
	c := New()
	defer c.CloseIdleConnections()

	if c.transport.Proxy != nil {
		t.Error("environment proxies must be disabled")
	}

	if c.transport.TLSClientConfig != nil &&
		c.transport.TLSClientConfig.InsecureSkipVerify {
		t.Error("TLS verification must remain enabled")
	}

	if c.http.Timeout != PageTimeout ||
		c.http.CheckRedirect == nil ||
		c.transport.DialContext == nil {
		t.Error("required safeguards missing")
	}

	for _, raw := range []string{
		"http://127.0.0.1",
		"http://[::1]",
		"http://[::ffff:127.0.0.1]",
	} {
		_, err := c.Fetch(context.Background(), raw)
		assertKind(t, err, Blocked, 0)
	}
}
