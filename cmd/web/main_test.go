package main

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
)

func TestServerError(t *testing.T) {
	if err := serverError(http.ErrServerClosed); err != nil {
		t.Fatalf("normal shutdown returned an error: %v", err)
	}

	original := errors.New("listen failed")
	wrapped := serverError(original)

	if !errors.Is(wrapped, original) {
		t.Fatal("serverError did not preserve the underlying error")
	}

	if err := serverError(fmt.Errorf("wrapped: %w", http.ErrServerClosed)); err != nil {
		t.Fatalf("wrapped normal shutdown returned an error: %v", err)
	}
}

func TestServerAddress(t *testing.T) {
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{
			name:  "default",
			value: "",
			want:  "127.0.0.1:8080",
		},
		{
			name:  "container",
			value: "0.0.0.0:8080",
			want:  "0.0.0.0:8080",
		},
		{
			name:  "custom local port",
			value: "127.0.0.1:9090",
			want:  "127.0.0.1:9090",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("HTTP_ADDR", tt.value)

			if got := serverAddress(); got != tt.want {
				t.Fatalf(
					"address=%q, want %q",
					got,
					tt.want,
				)
			}
		})
	}
}
