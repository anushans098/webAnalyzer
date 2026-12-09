package web

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"webAnalyzer/internal/fetch"
)

func TestNewHandlerWithTimeoutRejectsInvalidValues(t *testing.T) {
	for _, timeout := range []time.Duration{
		0,
		-time.Second,
	} {
		_, err := NewHandlerWithTimeout(
			quietLogger(),
			fetchFunc(func(
				context.Context,
				string,
			) (*fetch.Page, error) {
				t.Fatal("fetch must not run during handler construction")
				return nil, nil
			}),
			timeout,
		)

		if err == nil {
			t.Errorf("accepted invalid timeout %v", timeout)
		}
	}
}

func TestConfiguredAnalysisDeadline(t *testing.T) {
	handler, err := NewHandlerWithTimeout(
		quietLogger(),
		fetchFunc(func(
			ctx context.Context,
			_ string,
		) (*fetch.Page, error) {
			<-ctx.Done()

			return nil, &fetch.Error{
				Kind:  fetch.Timeout,
				Cause: ctx.Err(),
			}
		}),
		20*time.Millisecond,
	)
	if err != nil {
		t.Fatal(err)
	}

	parent, cancel := context.WithTimeout(
		context.Background(),
		2*time.Second,
	)
	defer cancel()

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, submission(parent))

	if response.Code != http.StatusGatewayTimeout {
		t.Fatalf(
			"status = %d, want %d",
			response.Code,
			http.StatusGatewayTimeout,
		)
	}

	if parent.Err() != nil {
		t.Fatal("parent deadline expired before the analysis timeout")
	}
}
