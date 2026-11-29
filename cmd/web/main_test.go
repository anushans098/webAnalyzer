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
