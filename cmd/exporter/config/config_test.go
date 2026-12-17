package config

import (
	"strings"
	"testing"
	"time"
)

func TestConfig_Validate(t *testing.T) {
	tests := map[string]struct {
		scrapeInterval time.Duration
		wantErr        bool
	}{
		"positive interval is valid": {scrapeInterval: time.Hour},
		"zero interval is rejected":  {scrapeInterval: 0, wantErr: true},
		"negative interval rejected": {scrapeInterval: -time.Minute, wantErr: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var cfg Config
			cfg.Collector.ScrapeInterval = tt.scrapeInterval
			err := cfg.Validate()
			if tt.wantErr {
				if err == nil || !strings.Contains(err.Error(), "scrape-interval") {
					t.Fatalf("expected a scrape-interval error, got %v", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}
