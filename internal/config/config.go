package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// StreamFilter represents a stream and optional topic filter
type StreamFilter struct {
	Stream string
	Topic  string // empty means all topics
}

type Config struct {
	// PostgreSQL
	DatabaseURL string

	// Zulip
	ZulipSite    string
	ZulipEmail   string
	ZulipAPIKey  string
	ZulipFilters []StreamFilter
	ListenDM     bool // Listen to direct messages (default: true)

	// Worker
	RetentionDays        int
	WorkerPollInterval   time.Duration
	ReceiverPollInterval time.Duration

	// Claude/MCP
	ClaudePath       string
	MCPConfigPath    string
	UseMCPConfig     bool // Enable/disable MCP config usage
}

// GetUniqueStreams returns deduplicated stream names for event queue registration
func (c *Config) GetUniqueStreams() []string {
	seen := make(map[string]bool)
	var streams []string
	for _, f := range c.ZulipFilters {
		if !seen[f.Stream] {
			seen[f.Stream] = true
			streams = append(streams, f.Stream)
		}
	}
	return streams
}

// MatchesFilter checks if a stream/topic combination matches any configured filter
func (c *Config) MatchesFilter(stream, topic string) bool {
	for _, f := range c.ZulipFilters {
		if f.Stream == stream {
			if f.Topic == "" || f.Topic == topic {
				return true
			}
		}
	}
	return false
}

func Load() *Config {
	return &Config{
		DatabaseURL: getEnv("DATABASE_URL", "postgres://localhost:5432/sreworker"),

		ZulipSite:    getEnv("ZULIP_SITE", ""),
		ZulipEmail:   getEnv("ZULIP_EMAIL", ""),
		ZulipAPIKey:  getEnv("ZULIP_API_KEY", ""),
		ZulipFilters: parseFilters(getEnv("ZULIP_FILTERS", "")),
		ListenDM:     getEnvBool("ZULIP_LISTEN_DM", true),

		RetentionDays:        getEnvInt("RETENTION_DAYS", 2),
		WorkerPollInterval:   getEnvDuration("WORKER_POLL_INTERVAL", 5*time.Second),
		ReceiverPollInterval: getEnvDuration("RECEIVER_POLL_INTERVAL", 1*time.Second),

		ClaudePath:       getEnv("CLAUDE_PATH", "claude"),
		MCPConfigPath:    getEnv("MCP_CONFIG_PATH", ""),
		UseMCPConfig:     getEnvBool("USE_MCP_CONFIG", false),
	}
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}

func getEnvInt(key string, defaultValue int) int {
	if value := os.Getenv(key); value != "" {
		if i, err := strconv.Atoi(value); err == nil {
			return i
		}
	}
	return defaultValue
}

func getEnvBool(key string, defaultValue bool) bool {
	if value := os.Getenv(key); value != "" {
		if b, err := strconv.ParseBool(value); err == nil {
			return b
		}
	}
	return defaultValue
}

func getEnvDuration(key string, defaultValue time.Duration) time.Duration {
	if value := os.Getenv(key); value != "" {
		if d, err := time.ParseDuration(value); err == nil {
			return d
		}
	}
	return defaultValue
}

// parseFilters parses comma-separated stream:topic filters
// Format: "stream1,stream2:topic1,stream2:topic2"
// - "stream1" means all topics in stream1
// - "stream2:topic1" means only topic1 in stream2
func parseFilters(s string) []StreamFilter {
	if s == "" {
		return nil
	}
	parts := strings.Split(s, ",")
	result := make([]StreamFilter, 0, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if idx := strings.Index(part, ":"); idx > 0 {
			result = append(result, StreamFilter{
				Stream: part[:idx],
				Topic:  part[idx+1:],
			})
		} else {
			result = append(result, StreamFilter{
				Stream: part,
			})
		}
	}
	return result
}
