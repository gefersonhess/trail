package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/gefersonhess/trail/internal/config"
)

// agentTimeout bounds one run: a review prompt answers in a minute or two,
// and a stuck agent must not hold the ai pane forever.
const agentTimeout = 5 * time.Minute

var (
	errUnknownAgent  = errors.New("unknown AI agent")
	errNoPiOutput    = errors.New("pi returned no JSON events")
	errEmptyPiAnswer = errors.New("pi returned an empty answer")
)

// runAgent runs one fresh agent session on prompt in an empty directory and
// returns its answer (ADR 0020).
func runAgent(ctx context.Context, ai config.AI, prompt string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, agentTimeout)
	defer cancel()
	dir, err := os.MkdirTemp("", "trail-ai-")
	if err != nil {
		return "", fmt.Errorf("making the agent's directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()
	var cmd *exec.Cmd
	switch ai.Agent {
	case config.AgentClaude:
		args := []string{"-p", "--output-format", "json"}
		if m := strings.TrimSpace(ai.Model); m != "" {
			args = append(args, "--model", m)
		}
		cmd = exec.CommandContext(ctx, "claude", args...)
		cmd.Stdin = strings.NewReader(prompt)
	case config.AgentPi:
		args := []string{
			"--mode", "json",
			"--no-session",
			"--no-tools",
			"--no-mcp",
			"--no-skills",
			"--no-prompt-templates",
			"--no-context-files",
		}
		if m := strings.TrimSpace(ai.Model); m != "" {
			args = append(args, "--model", m)
		}
		if ai.Thinking != config.ThinkingDefault {
			args = append(args, "--thinking", string(ai.Thinking))
		}
		args = append(args, "-p")
		cmd = exec.CommandContext(ctx, "pi", args...)
		cmd.Stdin = strings.NewReader(prompt)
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
	switch ai.Agent {
	case config.AgentClaude:
		return parseClaudeJSON(out)
	case config.AgentPi:
		return parsePiJSON(out)
	case config.AgentNone:
		return "", errUnknownAgent
	}
	return "", errUnknownAgent
}

func parseClaudeJSON(out []byte) (string, error) {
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

type piContent struct {
	Type string `json:"type"`
	Text string `json:"text"`
}

type piMessage struct {
	Role         string          `json:"role"`
	StopReason   string          `json:"stopReason"`
	ErrorMessage string          `json:"errorMessage"`
	Content      json.RawMessage `json:"content"`
}

type piAssistantEvent struct {
	Type   string     `json:"type"`
	Reason string     `json:"reason"`
	Error  *piMessage `json:"error"`
}

type piEvent struct {
	Type                  string            `json:"type"`
	Message               *piMessage        `json:"message"`
	Messages              []piMessage       `json:"messages"`
	AssistantMessageEvent *piAssistantEvent `json:"assistantMessageEvent"`
}

// parsePiJSON reduces `pi --mode json` NDJSON stdout into the assistant's
// final text. Non-JSON lines (e.g. extension startup logs) are skipped, and
// in-run provider errors are read from stopReason because pi exits 0 in JSON
// mode even when the model call errors or aborts.
func parsePiJSON(out []byte) (string, error) {
	r := bufio.NewReader(bytes.NewReader(out))
	var text strings.Builder
	var providerErr string
	records := 0
	for {
		line, err := r.ReadBytes('\n')
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) > 0 && trimmed[0] == '{' {
			var ev piEvent
			if json.Unmarshal(trimmed, &ev) == nil {
				records++
				if msg, decided := piEventError(&ev); decided {
					providerErr = msg
				}
				if ev.Type == "message_end" && ev.Message != nil && ev.Message.Role == "assistant" {
					var blocks []piContent
					if json.Unmarshal(ev.Message.Content, &blocks) == nil {
						for _, c := range blocks {
							if c.Type == "text" {
								text.WriteString(c.Text)
							}
						}
					}
				}
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", fmt.Errorf("reading pi's answer: %w", err)
		}
	}
	if providerErr != "" {
		return "", fmt.Errorf("pi: %s", firstLine(providerErr))
	}
	if text.Len() == 0 {
		if records == 0 {
			return "", errNoPiOutput
		}
		return "", errEmptyPiAnswer
	}
	return text.String(), nil
}

func piEventError(ev *piEvent) (string, bool) {
	switch ev.Type {
	case "message_update":
		ae := ev.AssistantMessageEvent
		if ae == nil || ae.Type != "error" {
			return "", false
		}
		if msg, decided := piMessageError(ae.Error); decided && msg != "" {
			return msg, true
		}
		if ae.Reason == "aborted" {
			return "request aborted", true
		}
		return "request errored", true
	case "message_end", "turn_end":
		return piMessageError(ev.Message)
	case "agent_end":
		for i := len(ev.Messages) - 1; i >= 0; i-- {
			if msg, decided := piMessageError(&ev.Messages[i]); decided {
				return msg, true
			}
		}
	}
	return "", false
}

func piMessageError(m *piMessage) (string, bool) {
	if m == nil || m.Role != "assistant" {
		return "", false
	}
	switch m.StopReason {
	case "error":
		if msg := strings.TrimSpace(m.ErrorMessage); msg != "" {
			return msg, true
		}
		return "request errored", true
	case "aborted":
		if msg := strings.TrimSpace(m.ErrorMessage); msg != "" {
			return msg, true
		}
		return "request aborted", true
	case "stop", "length", "toolUse":
		return "", true
	}
	return "", false
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}
