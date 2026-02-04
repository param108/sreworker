package config

import (
	"os"
	"testing"
	"time"
)

func TestLoad(t *testing.T) {
	os.Setenv("DATABASE_URL", "postgres://test:test@localhost:5432/test")
	os.Setenv("ZULIP_SITE", "https://test.zulipchat.com")
	os.Setenv("ZULIP_EMAIL", "bot@test.com")
	os.Setenv("ZULIP_API_KEY", "test-api-key")
	os.Setenv("ZULIP_FILTERS", "stream1,stream2:topic1,stream2:topic2")
	os.Setenv("RETENTION_DAYS", "7")
	os.Setenv("WORKER_POLL_INTERVAL", "10s")
	defer func() {
		os.Unsetenv("DATABASE_URL")
		os.Unsetenv("ZULIP_SITE")
		os.Unsetenv("ZULIP_EMAIL")
		os.Unsetenv("ZULIP_API_KEY")
		os.Unsetenv("ZULIP_FILTERS")
		os.Unsetenv("RETENTION_DAYS")
		os.Unsetenv("WORKER_POLL_INTERVAL")
	}()

	cfg := Load()

	if cfg.DatabaseURL != "postgres://test:test@localhost:5432/test" {
		t.Errorf("expected DatabaseURL to be set, got %s", cfg.DatabaseURL)
	}

	if cfg.ZulipSite != "https://test.zulipchat.com" {
		t.Errorf("expected ZulipSite to be set, got %s", cfg.ZulipSite)
	}

	if cfg.ZulipEmail != "bot@test.com" {
		t.Errorf("expected ZulipEmail to be set, got %s", cfg.ZulipEmail)
	}

	if cfg.ZulipAPIKey != "test-api-key" {
		t.Errorf("expected ZulipAPIKey to be set, got %s", cfg.ZulipAPIKey)
	}

	if len(cfg.ZulipFilters) != 3 {
		t.Errorf("expected 3 filters, got %d", len(cfg.ZulipFilters))
	}

	if cfg.RetentionDays != 7 {
		t.Errorf("expected RetentionDays to be 7, got %d", cfg.RetentionDays)
	}

	if cfg.WorkerPollInterval != 10*time.Second {
		t.Errorf("expected WorkerPollInterval to be 10s, got %v", cfg.WorkerPollInterval)
	}
}

func TestLoadDefaults(t *testing.T) {
	os.Unsetenv("DATABASE_URL")
	os.Unsetenv("ZULIP_FILTERS")
	os.Unsetenv("RETENTION_DAYS")

	cfg := Load()

	if cfg.DatabaseURL != "postgres://localhost:5432/sreworker" {
		t.Errorf("expected default DatabaseURL, got %s", cfg.DatabaseURL)
	}

	if cfg.ZulipFilters != nil {
		t.Errorf("expected nil filters, got %v", cfg.ZulipFilters)
	}

	if cfg.RetentionDays != 2 {
		t.Errorf("expected default RetentionDays 2, got %d", cfg.RetentionDays)
	}

	if cfg.WorkerPollInterval != 5*time.Second {
		t.Errorf("expected default WorkerPollInterval 5s, got %v", cfg.WorkerPollInterval)
	}
}

func TestParseFilters(t *testing.T) {
	tests := []struct {
		input    string
		expected []StreamFilter
	}{
		{"", nil},
		{"stream1", []StreamFilter{{Stream: "stream1"}}},
		{"stream1:topic1", []StreamFilter{{Stream: "stream1", Topic: "topic1"}}},
		{"stream1,stream2:topic1", []StreamFilter{{Stream: "stream1"}, {Stream: "stream2", Topic: "topic1"}}},
		{" stream1 , stream2:topic2 ", []StreamFilter{{Stream: "stream1"}, {Stream: "stream2", Topic: "topic2"}}},
	}

	for _, tt := range tests {
		result := parseFilters(tt.input)
		if len(result) != len(tt.expected) {
			t.Errorf("parseFilters(%q) = %v, want %v", tt.input, result, tt.expected)
			continue
		}
		for i := range result {
			if result[i].Stream != tt.expected[i].Stream || result[i].Topic != tt.expected[i].Topic {
				t.Errorf("parseFilters(%q)[%d] = %v, want %v", tt.input, i, result[i], tt.expected[i])
			}
		}
	}
}

func TestGetUniqueStreams(t *testing.T) {
	cfg := &Config{
		ZulipFilters: []StreamFilter{
			{Stream: "stream1"},
			{Stream: "stream2", Topic: "topic1"},
			{Stream: "stream2", Topic: "topic2"},
			{Stream: "stream1", Topic: "topic3"},
		},
	}

	streams := cfg.GetUniqueStreams()
	if len(streams) != 2 {
		t.Errorf("expected 2 unique streams, got %d: %v", len(streams), streams)
	}
}

func TestMatchesFilter(t *testing.T) {
	cfg := &Config{
		ZulipFilters: []StreamFilter{
			{Stream: "stream1"},                    // all topics
			{Stream: "stream2", Topic: "topic1"},   // specific topic
			{Stream: "stream2", Topic: "topic2"},   // another specific topic
		},
	}

	tests := []struct {
		stream   string
		topic    string
		expected bool
	}{
		{"stream1", "any-topic", true},
		{"stream1", "another-topic", true},
		{"stream2", "topic1", true},
		{"stream2", "topic2", true},
		{"stream2", "topic3", false},
		{"stream3", "topic1", false},
	}

	for _, tt := range tests {
		result := cfg.MatchesFilter(tt.stream, tt.topic)
		if result != tt.expected {
			t.Errorf("MatchesFilter(%q, %q) = %v, want %v", tt.stream, tt.topic, result, tt.expected)
		}
	}
}
