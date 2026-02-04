package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"time"

	"github.com/uncanny/sreworker/internal/config"
)

type Client struct {
	claudePath    string
	mcpConfigPath string
	useMCPConfig  bool
}

type MCPServer struct {
	Command string            `json:"command"`
	Args    []string          `json:"args,omitempty"`
	Env     map[string]string `json:"env,omitempty"`
}

type MCPConfig struct {
	MCPServers map[string]MCPServer `json:"mcpServers"`
}

func New(cfg *config.Config) *Client {
	return &Client{
		claudePath:    cfg.ClaudePath,
		mcpConfigPath: cfg.MCPConfigPath,
		useMCPConfig:  cfg.UseMCPConfig,
	}
}

func (c *Client) Execute(ctx context.Context, systemPrompt, userPrompt string, mcpServers json.RawMessage) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	log.Printf("Claude: Starting execution with timeout of 5 minutes")

	// Concatenate system prompt and user prompt with "\n\n" separator
	var fullPrompt string
	if systemPrompt != "" {
		log.Printf("Claude: System prompt length: %d characters", len(systemPrompt))
		fullPrompt = systemPrompt + "\n\n" + userPrompt
	} else {
		fullPrompt = userPrompt
	}
	log.Printf("Claude: Full prompt length: %d characters", len(fullPrompt))

	// Build args: flags first, then prompt, then --mcp-config at the end
	args := []string{
		"--dangerously-skip-permissions",
		"--allowed-tools", "infraquery",
		"--print",
	}

	// Add the full prompt
	args = append(args, fullPrompt)

	// Add --mcp-config after the prompt if enabled
	var mcpConfigToRemove string
	if c.useMCPConfig || (len(mcpServers) > 0 && string(mcpServers) != "null") {
		mcpConfigPath, err := c.prepareMCPConfig(mcpServers)
		if err != nil {
			log.Printf("Claude: Failed to prepare MCP config: %v", err)
			return "", fmt.Errorf("failed to prepare MCP config: %w", err)
		}
		if mcpConfigPath != "" {
			log.Printf("Claude: Using MCP config: %s", mcpConfigPath)
			args = append(args, "--mcp-config", mcpConfigPath)
			if mcpConfigPath != c.mcpConfigPath {
				mcpConfigToRemove = mcpConfigPath
			}
		}
	} else {
		log.Printf("Claude: Skipping MCP config (USE_MCP_CONFIG=false)")
	}

	// Clean up temp config file if needed
	if mcpConfigToRemove != "" {
		defer os.Remove(mcpConfigToRemove)
	}

	log.Printf("Claude: Executing command: %s with %d args", c.claudePath, len(args))
	startTime := time.Now()

	cmd := exec.CommandContext(ctx, c.claudePath, args...)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		duration := time.Since(startTime)
		log.Printf("Claude: Execution failed after %v: %v", duration, err)
		if stderr.Len() > 0 {
			log.Printf("Claude: Stderr: %s", stderr.String())
		}
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("claude execution timed out")
		}
		return "", fmt.Errorf("claude execution failed: %w, stderr: %s", err, stderr.String())
	}

	duration := time.Since(startTime)
	log.Printf("Claude: Execution completed successfully in %v", duration)
	log.Printf("Claude: Output length: %d characters", stdout.Len())

	return stdout.String(), nil
}

func (c *Client) prepareMCPConfig(mcpServers json.RawMessage) (string, error) {
	if len(mcpServers) == 0 || string(mcpServers) == "null" {
		return c.mcpConfigPath, nil
	}

	var servers map[string]MCPServer
	if err := json.Unmarshal(mcpServers, &servers); err != nil {
		return c.mcpConfigPath, nil
	}

	if len(servers) == 0 {
		return c.mcpConfigPath, nil
	}

	config := MCPConfig{
		MCPServers: servers,
	}

	tmpFile, err := os.CreateTemp("", "mcp-config-*.json")
	if err != nil {
		return "", err
	}

	if err := json.NewEncoder(tmpFile).Encode(config); err != nil {
		tmpFile.Close()
		os.Remove(tmpFile.Name())
		return "", err
	}

	tmpFile.Close()
	return tmpFile.Name(), nil
}
