package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/gefersonhess/trail/internal/config"
)

// agentTimeout bounds one run: a review prompt answers in a minute or two,
// and a stuck agent must not hold the ai pane forever.
const agentTimeout = 5 * time.Minute

var errUnknownAgent = errors.New("unknown AI agent")

// runAgent runs one fresh agent session on prompt in an empty directory and
// returns its answer (ADR 0020).
func runAgent(ctx context.Context, agent config.Agent, prompt string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, agentTimeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "trail-ai-")
	if err != nil {
		return "", fmt.Errorf("making the agent's directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	var cmd *exec.Cmd
	switch agent {
	case config.AgentClaude:
		cmd = exec.CommandContext(ctx, "claude", "-p", "--output-format", "json")
		cmd.Stdin = strings.NewReader(prompt)
	case config.AgentPi:
		//nolint:gosec // G204: the program is pi and the prompt one argument; no shell runs.
		cmd = exec.CommandContext(ctx, "pi", "-p", prompt)
	case config.AgentNone:
	}
	if cmd == nil {
		return "", errUnknownAgent
	}
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("running the agent: %w: %s", err, firstLine(stderr.String()))
	}
	if agent != config.AgentClaude {
		return string(out), nil
	}
	var result struct {
		Result  string `json:"result"`
		IsError bool   `json:"is_error"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		return "", fmt.Errorf("reading claude's answer: %w", err)
	}
	if result.IsError {
		return "", fmt.Errorf("claude: %s", firstLine(result.Result))
	}
	return result.Result, nil
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}
