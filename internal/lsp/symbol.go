package lsp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
)

// Definition is where a name is declared. File is relative to the workspace
// root, or the whole path on this machine when Outside, such as in the
// standard library. A server can answer with code that is in no file, such as
// jdtls for a class it only has compiled: File is then empty.
type Definition struct {
	File    string
	Outside bool
	At      Position
}

// Hover is what the server says about the name at at in file, as markdown, or
// empty when it says nothing.
func (c *Client) Hover(ctx context.Context, file string, at Position) (string, error) {
	var answer struct {
		Contents json.RawMessage `json:"contents"`
	}
	if err := c.askAt(ctx, "textDocument/hover", file, at, &answer); err != nil {
		return "", fmt.Errorf("asking about a name: %w", err)
	}
	return hoverText(answer.Contents), nil
}

// hoverText reads every shape the protocol has for a hover: markup, a string,
// code in a language, or a list of the last two.
func hoverText(raw json.RawMessage) string {
	var text string
	if json.Unmarshal(raw, &text) == nil {
		return strings.TrimSpace(text)
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) == nil {
		parts := make([]string, 0, len(list))
		for _, item := range list {
			if part := hoverText(item); part != "" {
				parts = append(parts, part)
			}
		}
		return strings.Join(parts, "\n\n")
	}
	var marked struct {
		Language string `json:"language"`
		Value    string `json:"value"`
	}
	if json.Unmarshal(raw, &marked) != nil || strings.TrimSpace(marked.Value) == "" {
		return ""
	}
	if marked.Language != "" {
		return "```" + marked.Language + "\n" + marked.Value + "\n```"
	}
	return strings.TrimSpace(marked.Value)
}

// Definitions lists where the name at at in file is declared, none when the
// server knows nothing there.
func (c *Client) Definitions(ctx context.Context, file string, at Position) ([]Definition, error) {
	type location struct {
		URI   string   `json:"uri"`
		Range lspRange `json:"range"`
	}
	var answer json.RawMessage
	if err := c.askAt(ctx, "textDocument/definition", file, at, &answer); err != nil {
		return nil, fmt.Errorf("asking for a definition: %w", err)
	}
	if len(answer) == 0 {
		return nil, nil
	}
	var locations []location
	if err := json.Unmarshal(answer, &locations); err != nil {
		var one location
		if json.Unmarshal(answer, &one) != nil {
			return nil, fmt.Errorf("decoding a definition: %w", err)
		}
		locations = []location{one}
	}
	found := make([]Definition, 0, len(locations))
	for _, l := range locations {
		d := Definition{At: Position{Line: l.Range.Start.line()}}
		parsed, err := url.Parse(l.URI)
		if err != nil {
			return nil, fmt.Errorf("reading a definition's location: %w", err)
		}
		if parsed.Scheme != "file" {
			d.Outside = true
			found = append(found, d)
			continue
		}
		whole := filepath.FromSlash(parsed.Path)
		d.At.Column = c.bytesBefore(whole, l.Range.Start)
		d.File, err = c.relative(l.URI)
		if errors.Is(err, errOutsideOfRoot) {
			d.File, d.Outside, err = whole, true, nil
		}
		if err != nil {
			return nil, fmt.Errorf("reading a definition's location: %w", err)
		}
		found = append(found, d)
	}
	return found, nil
}

func (c *Client) askAt(ctx context.Context, method, file string, at Position, answer any) error {
	if err := c.takeTurn(ctx); err != nil {
		return fmt.Errorf("taking a turn: %w", err)
	}
	defer func() { <-c.turn }()
	column, err := c.column(file, at)
	if err != nil {
		return fmt.Errorf("locating the name: %w", err)
	}
	params := map[string]any{
		"textDocument": map[string]string{"uri": fileURI(filepath.Join(c.root, filepath.FromSlash(file)))},
		"position":     map[string]int{"line": int(at.Line) - 1, "character": column},
	}
	if err := c.request(ctx, method, params, answer); err != nil {
		return c.explain(err)
	}
	return nil
}

// bytesBefore is p's column in bytes. A file that can't be read gives the
// start of the line.
func (c *Client) bytesBefore(file string, p lspPosition) int {
	if !c.utf16 {
		return p.Character
	}
	src, err := os.ReadFile(file) //nolint:gosec // G304: the language server named it, and only a column of it is told.
	if err != nil {
		return 0
	}
	lines := bytes.Split(src, []byte("\n"))
	if p.Line < 0 || p.Line >= len(lines) {
		return 0
	}
	line, at := lines[p.Line], 0
	for units := 0; units < p.Character && at < len(line); {
		r, size := utf8.DecodeRune(line[at:])
		units++
		if r > 0xFFFF {
			units++
		}
		at += size
	}
	return at
}
