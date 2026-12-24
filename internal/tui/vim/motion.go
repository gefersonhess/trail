package vim

import "unicode"

type motionKind int

const (
	motionNone motionKind = iota
	// motionExclusive stops an operator before the character it lands on,
	// and motionInclusive after it.
	motionExclusive
	motionInclusive
	// motionLines makes an operator take whole lines.
	motionLines
)

// motion is where k takes the cursor. It may be one past a line's end,
// which only operators want.
func (e *Editor) motion(k string, c command) (pos, motionKind) {
	n, p := c.times(), e.at
	line := e.lines[p.row]
	last := len(e.lines) - 1
	switch k {
	case "h", "left", "backspace":
		return pos{p.row, max(p.col-n, 0)}, motionExclusive
	case "l", "right", " ":
		return pos{p.row, min(p.col+n, len(line))}, motionExclusive
	case "0", "home":
		return pos{p.row, 0}, motionExclusive
	case "^":
		return e.indent(p.row), motionExclusive
	case "$", "end":
		row := min(p.row+n-1, last)
		return pos{row, max(len(e.lines[row])-1, 0)}, motionInclusive
	case "w":
		for range n {
			p = e.wordForward(p)
		}
		return p, motionExclusive
	case "b":
		for range n {
			p = e.wordBack(p)
		}
		return p, motionExclusive
	case "e":
		for range n {
			p = e.wordEnd(p)
		}
		return p, motionInclusive
	case "j", "down":
		return pos{min(p.row+n, last), e.want}, motionLines
	case "k", "up":
		return pos{max(p.row-n, 0), e.want}, motionLines
	case "gg":
		return e.indent(min(n-1, last)), motionLines
	case "G":
		if !c.counted() {
			n = last + 1
		}
		return e.indent(min(n-1, last)), motionLines
	}
	return p, motionNone
}

type class int

const (
	classSpace class = iota
	classWord
	classPunct
)

// class is what kind of word the character at p is part of. Past a line's
// end is space.
func (e *Editor) class(p pos) class {
	line := e.lines[p.row]
	if p.col >= len(line) || unicode.IsSpace(line[p.col]) {
		return classSpace
	}
	if r := line[p.col]; r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) {
		return classWord
	}
	return classPunct
}

// wordForward is the start of the next word. An empty line is a word.
func (e *Editor) wordForward(p pos) pos {
	if c := e.class(p); c != classSpace {
		for e.class(p) == c {
			p.col++
		}
	}
	for e.class(p) == classSpace {
		if p.col < len(e.lines[p.row]) {
			p.col++
			continue
		}
		if p.row == len(e.lines)-1 {
			return p
		}
		p = pos{p.row + 1, 0}
		if len(e.lines[p.row]) == 0 {
			return p
		}
	}
	return p
}

func (e *Editor) wordBack(p pos) pos {
	for {
		if p.col == 0 {
			if p.row == 0 {
				return p
			}
			p = pos{p.row - 1, len(e.lines[p.row-1])}
			if p.col == 0 {
				return p
			}
		}
		p.col--
		if e.class(p) != classSpace {
			break
		}
	}
	for p.col > 0 && e.class(pos{p.row, p.col - 1}) == e.class(p) {
		p.col--
	}
	return p
}

func (e *Editor) wordEnd(p pos) pos {
	p.col++
	for e.class(p) == classSpace {
		if p.col < len(e.lines[p.row]) {
			p.col++
			continue
		}
		if p.row == len(e.lines)-1 {
			return pos{p.row, max(len(e.lines[p.row])-1, 0)}
		}
		p = pos{p.row + 1, 0}
	}
	return e.wordRun(p)
}

// wordRun is the last character of the word p is on.
func (e *Editor) wordRun(p pos) pos {
	for c := e.class(p); e.class(pos{p.row, p.col + 1}) == c; {
		p.col++
	}
	return p
}
