package main

import (
	"fmt"
	"os"
	"time"

	"webAnalyzer/internal/fetch"
)

const (
	defaultAnalysisTimeout = 60 * time.Second
	serverReadTimeout      = 10 * time.Second
	responseWriteGrace     = 10 * time.Second
)

type config struct {
	PageTimeout     time.Duration
	AnalysisTimeout time.Duration
}

func loadConfig() (config, error) {
	var cfg config

	pageTimeout, err := durationFromEnv("PAGE_TIMEOUT", fetch.PageTimeout)
	if err != nil {
		return cfg, err
	}

	analysisTimeout, err := durationFromEnv(
		"ANALYSIS_TIMEOUT",
		defaultAnalysisTimeout,
	)
	if err != nil {
		return cfg, err
	}

	if analysisTimeout <= pageTimeout {
		return cfg, fmt.Errorf(
			"ANALYSIS_TIMEOUT must be greater than PAGE_TIMEOUT",
		)
	}

	// Prevent overflow when deriving the HTTP server write timeout.
	const maxDuration time.Duration = 1<<63 - 1

	if analysisTimeout > maxDuration-serverReadTimeout-responseWriteGrace {
		return cfg, fmt.Errorf("ANALYSIS_TIMEOUT is too large")
	}

	cfg.PageTimeout = pageTimeout
	cfg.AnalysisTimeout = analysisTimeout

	return cfg, nil
}

func durationFromEnv(
	name string,
	fallback time.Duration,
) (time.Duration, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}

	duration, err := time.ParseDuration(value)
	if err != nil || duration <= 0 {
		return 0, fmt.Errorf(
			"%s must be a positive duration such as 30s or 2m",
			name,
		)
	}

	return duration, nil
}

func (cfg config) serverWriteTimeout() time.Duration {
	return serverReadTimeout + cfg.AnalysisTimeout + responseWriteGrace
}
