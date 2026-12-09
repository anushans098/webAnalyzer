package fetch

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"
)

func TestNewWithTimeout(t *testing.T) {
	for _, timeout := range []time.Duration{
		0,
		-time.Second,
	} {
		if _, err := NewWithTimeout(timeout); err == nil {
			t.Errorf("accepted invalid timeout %v", timeout)
		}
	}

	timeout := 45 * time.Second

	client, err := NewWithTimeout(timeout)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()

	if client.http.Timeout != timeout {
		t.Errorf(
			"client timeout = %v, want %v",
			client.http.Timeout,
			timeout,
		)
	}

	if client.transport.ResponseHeaderTimeout != timeout {
		t.Errorf(
			"header timeout = %v, want %v",
			client.transport.ResponseHeaderTimeout,
			timeout,
		)
	}

	if client.transport.Proxy != nil {
		t.Fatal("environment proxy support must remain disabled")
	}
}

func TestConfiguredPageTimeoutExpires(t *testing.T) {
	client, err := NewWithTimeout(20 * time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()

	// Keep the configured client timeout while replacing network activity
	// with the existing controlled test transport and DNS answers.
	client.http.Transport = unitClient(
		roundTripFunc(func(
			req *http.Request,
		) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}),
	).http.Transport

	// A longer parent deadline ensures this test exercises the page timeout.
	ctx, cancel := context.WithTimeout(
		context.Background(),
		2*time.Second,
	)
	defer cancel()

	_, err = client.Fetch(ctx, "https://public.example/")

	var problem *Error
	if !errors.As(err, &problem) || problem.Kind != Timeout {
		t.Fatalf("error = %v, want fetch timeout", err)
	}

	if ctx.Err() != nil {
		t.Fatal("parent deadline expired before the configured page timeout")
	}
}

func TestEarlierParentDeadlineWins(t *testing.T) {
	client, err := NewWithTimeout(time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.CloseIdleConnections()

	client.http.Transport = unitClient(
		roundTripFunc(func(
			req *http.Request,
		) (*http.Response, error) {
			<-req.Context().Done()
			return nil, req.Context().Err()
		}),
	).http.Transport

	ctx, cancel := context.WithTimeout(
		context.Background(),
		20*time.Millisecond,
	)
	defer cancel()

	_, err = client.Fetch(ctx, "https://public.example/")

	if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
		t.Fatalf("context error = %v, want deadline exceeded", ctx.Err())
	}

	var problem *Error
	if !errors.As(err, &problem) || problem.Kind != Timeout {
		t.Fatalf("error = %v, want fetch timeout", err)
	}
}
