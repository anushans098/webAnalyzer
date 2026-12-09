package main

import (
	"strings"
	"testing"
	"time"
)

func TestLoadConfig(t *testing.T) {
	tests := []struct {
		name         string
		page         string
		analysis     string
		wantPage     time.Duration
		wantAnalysis time.Duration
		wantWrite    time.Duration
		wantError    string
	}{
		{
			name:         "defaults",
			wantPage:     30 * time.Second,
			wantAnalysis: 60 * time.Second,
			wantWrite:    80 * time.Second,
		},
		{
			name:         "custom values",
			page:         "45s",
			analysis:     "90s",
			wantPage:     45 * time.Second,
			wantAnalysis: 90 * time.Second,
			wantWrite:    110 * time.Second,
		},
		{
			name:         "minute units",
			page:         "1m",
			analysis:     "2m",
			wantPage:     time.Minute,
			wantAnalysis: 2 * time.Minute,
			wantWrite:    140 * time.Second,
		},
		{
			name:      "invalid page value",
			page:      "slow",
			wantError: "PAGE_TIMEOUT",
		},
		{
			name:      "page value without units",
			page:      "30",
			wantError: "PAGE_TIMEOUT",
		},
		{
			name:      "zero page timeout",
			page:      "0s",
			wantError: "PAGE_TIMEOUT",
		},
		{
			name:      "negative page timeout",
			page:      "-1s",
			wantError: "PAGE_TIMEOUT",
		},
		{
			name:      "invalid analysis value",
			analysis:  "forever",
			wantError: "ANALYSIS_TIMEOUT",
		},
		{
			name:      "zero analysis timeout",
			analysis:  "0s",
			wantError: "ANALYSIS_TIMEOUT",
		},
		{
			name:      "negative analysis timeout",
			analysis:  "-1s",
			wantError: "ANALYSIS_TIMEOUT",
		},
		{
			name:      "analysis shorter than page",
			page:      "40s",
			analysis:  "30s",
			wantError: "must be greater",
		},
		{
			name:      "analysis equals page",
			page:      "30s",
			analysis:  "30s",
			wantError: "must be greater",
		},
		{
			name:      "duration parsing overflow",
			analysis:  "999999999999999999999h",
			wantError: "ANALYSIS_TIMEOUT",
		},
		{
			name:      "derived write timeout overflow",
			analysis:  "2562047h47m16.854775807s",
			wantError: "too large",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("PAGE_TIMEOUT", tt.page)
			t.Setenv("ANALYSIS_TIMEOUT", tt.analysis)

			got, err := loadConfig()

			if tt.wantError != "" {
				if err == nil ||
					!strings.Contains(err.Error(), tt.wantError) {
					t.Fatalf(
						"error = %v, want containing %q",
						err,
						tt.wantError,
					)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if got.PageTimeout != tt.wantPage ||
				got.AnalysisTimeout != tt.wantAnalysis {
				t.Fatalf("unexpected configuration: %+v", got)
			}

			if got.serverWriteTimeout() != tt.wantWrite {
				t.Fatalf(
					"write timeout = %v, want %v",
					got.serverWriteTimeout(),
					tt.wantWrite,
				)
			}
		})
	}
}
