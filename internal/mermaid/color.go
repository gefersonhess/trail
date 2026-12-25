package mermaid

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const (
	// fontFamily is the one family resvg is given.
	fontFamily = "Liberation Sans"

	// maxVarDepth bounds how far one CSS variable may lead to another, which
	// ends a cycle.
	maxVarDepth = 8

	// maxSVG bounds the SVG once its variables are written out.
	maxSVG = 16 << 20
)

var errTooBig = errors.New("it is too big to draw")

var styleAttr = regexp.MustCompile(`style="([^"]*)"`)

// resolveColors writes out the CSS variables Pele leaves in its SVG for a
// page to set, which resvg doesn't read: the diagram's own first, then the
// palette's.
func resolveColors(svg string, p Palette) (string, error) {
	vars := map[string]string{
		"--pele-bg": p.Background, "--pele-fg": p.Text, "--pele-muted": p.Muted, "--pele-line": p.Line,
		"--pele-surface": p.Surface, "--pele-surface-alt": p.SurfaceAlt, "--pele-border": p.Border,
		"--pele-accent": p.Accent, "--pele-critical": p.Critical, "--pele-error": p.Critical,
		"--pele-font": fontFamily, "--pele-font-mono": fontFamily,
	}
	for i, c := range p.Series {
		vars[fmt.Sprintf("--pele-series-%d", i+1)] = c
	}
	svg = styleAttr.ReplaceAllStringFunc(svg, func(attr string) string {
		var kept []string
		for _, decl := range declarations(strings.TrimSuffix(strings.TrimPrefix(attr, `style="`), `"`)) {
			name, value, ok := strings.Cut(decl, ":")
			if name = strings.TrimSpace(name); ok && strings.HasPrefix(name, "--") {
				vars[name] = strings.TrimSpace(value)
				continue
			}
			kept = append(kept, decl)
		}
		return `style="` + strings.Join(kept, ";") + `"`
	})
	var b strings.Builder
	if err := expand(&b, svg, vars, 0); err != nil {
		return "", err
	}
	return b.String(), nil
}

// declarations splits a style at the semicolons outside parentheses.
func declarations(style string) []string {
	var out []string
	depth, from := 0, 0
	for i, c := range style {
		switch c {
		case '(':
			depth++
		case ')':
			depth--
		case ';':
			if depth == 0 {
				out = append(out, style[from:i])
				from = i + 1
			}
		}
	}
	out = append(out, style[from:])
	kept := out[:0]
	for _, d := range out {
		if d = strings.TrimSpace(d); d != "" {
			kept = append(kept, d)
		}
	}
	return kept
}

// expand writes s to b with each var(--name, fallback) replaced.
func expand(b *strings.Builder, s string, vars map[string]string, depth int) error {
	if depth > maxVarDepth {
		return nil
	}
	for {
		before, rest, found := strings.Cut(s, "var(")
		if b.Len()+len(before) > maxSVG {
			return errTooBig
		}
		b.WriteString(before)
		if !found {
			return nil
		}
		end := closing(rest)
		if end < 0 {
			b.WriteString("var(" + rest)
			return nil
		}
		name, fallback, _ := strings.Cut(rest[:end], ",")
		value := vars[strings.TrimSpace(name)]
		if value == "" {
			value = strings.TrimSpace(fallback)
		}
		if err := expand(b, value, vars, depth+1); err != nil {
			return err
		}
		s = rest[end+1:]
	}
}

// closing is where the parenthesis open before s closes, or -1.
func closing(s string) int {
	depth := 1
	for i := range len(s) {
		switch s[i] {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}
