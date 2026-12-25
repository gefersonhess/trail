package vim

import (
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

const (
	// maxCount bounds a typed count.
	maxCount = 999
	// maxText is where p stops: a few counted pastes would otherwise fill
	// the memory. It is as much as GitHub takes in a comment.
	maxText = 64 << 10
)

// command is a normal or visual mode command as far as it is typed:
// 2d3w is count 2, op d, inner 3 and then the motion.
type command struct {
	count, inner int
	op           string
	g            bool
}

func (c command) String() string {
	s := ""
	if c.count > 0 {
		s = strconv.Itoa(c.count)
	}
	s += c.op
	if c.inner > 0 {
		s += strconv.Itoa(c.inner)
	}
	if c.g {
		s += "g"
	}
	return s
}

func (c command) times() int {
	return min(max(c.count, 1)*max(c.inner, 1), maxCount)
}

func (c command) counted() bool { return c.count > 0 || c.inner > 0 }

func (e *Editor) commandKey(k string) bool {
	if len(k) == 1 && k[0] >= '0' && k[0] <= '9' {
		n := &e.cmd.count
		if e.cmd.op != "" {
			n = &e.cmd.inner
		}
		if k != "0" || *n > 0 {
			*n = min(*n*10+int(k[0]-'0'), maxCount)
			return true
		}
	}
	c := e.cmd
	if k == "g" && !c.g {
		e.cmd.g = true
		return true
	}
	e.cmd = command{}
	if c.g {
		if k != "g" {
			return true
		}
		k = "gg"
	}
	if k == "esc" {
		if e.mode != Normal {
			e.mode = Normal
			return true
		}
		return c != command{}
	}
	if e.mode != Normal {
		return e.visualKey(k, c)
	}
	if c.op != "" {
		e.operate(c, k)
		return true
	}
	if e.move(k, c) {
		return true
	}
	return e.normalKey(k, c)
}

// move runs a motion on its own.
func (e *Editor) move(k string, c command) bool {
	if e.single && (k == "j" || k == "k" || k == "up" || k == "down") {
		return false
	}
	to, how := e.motion(k, c)
	if how == motionNone {
		return false
	}
	e.at = to
	if k == "$" || k == "end" {
		e.want = math.MaxInt
	} else if how != motionLines || k == "gg" || k == "G" {
		e.want = to.col
	}
	e.clamp()
	return true
}

func (e *Editor) normalKey(k string, c command) bool {
	line := e.lines[e.at.row]
	switch k {
	case "i":
		e.enterInsert()
	case "a":
		e.enterInsert()
		e.at.col = min(e.at.col+1, len(line))
	case "I":
		e.enterInsert()
		e.at = e.indent(e.at.row)
	case "A":
		e.enterInsert()
		e.at.col = len(line)
	case "o", "O":
		if e.single {
			return true
		}
		e.enterInsert()
		start := slices.Clone(line[:e.indent(e.at.row).col])
		if k == "o" {
			e.at.row++
		}
		e.lines = slices.Insert(e.lines, e.at.row, start)
		e.at.col = len(start)
	case "v":
		e.mode, e.anchor = Visual, e.at
	case "V":
		e.mode, e.anchor = VisualLine, e.at
	case "d", "c", "y":
		e.cmd = command{count: c.count, op: k}
	case "x", "delete":
		e.operate(command{count: c.count, op: "d"}, "l")
	case "D":
		e.operate(command{count: c.count, op: "d"}, "$")
	case "C":
		e.operate(command{count: c.count, op: "c"}, "$")
	case "p", "P":
		e.begin()
		e.put(k == "p", c.times())
		e.commit()
	case "u":
		for range c.times() {
			e.step(&e.undo, &e.redo)
		}
		e.clamp()
	case "ctrl+r":
		for range c.times() {
			e.step(&e.redo, &e.undo)
		}
		e.clamp()
	case "ctrl+d", "ctrl+u":
		if e.single {
			return false
		}
		by := max(e.height/2, 1)
		if k == "ctrl+u" {
			by = -by
		}
		e.at = pos{max(0, min(e.at.row+by, len(e.lines)-1)), e.want}
		e.clamp()
	default:
		// q after a count, say, only drops the count.
		return c != command{}
	}
	return true
}

func (e *Editor) visualKey(k string, c command) bool {
	if e.move(k, c) {
		return true
	}
	switch k {
	case "v", "V":
		mode := Visual
		if k == "V" {
			mode = VisualLine
		}
		if e.mode == mode {
			mode = Normal
		}
		e.mode = mode
	case "y", "d", "x", "c":
		from, to := e.selection()
		lines := e.mode == VisualLine
		e.mode = Normal
		if k == "x" {
			k = "d"
		}
		e.apply(k, from, to, lines)
	default:
		return false
	}
	return true
}

// selection is what visual mode covers, its end not included.
func (e *Editor) selection() (from, to pos) {
	from, to = e.anchor, e.at
	if to.before(from) {
		from, to = to, from
	}
	if e.mode == VisualLine {
		return pos{from.row, 0}, pos{to.row, len(e.lines[to.row])}
	}
	to.col = min(to.col+1, len(e.lines[to.row]))
	return from, to
}

// operate runs c's operator over the motion k, or over whole lines when k
// is the operator again.
func (e *Editor) operate(c command, k string) {
	if k == c.op {
		last := min(e.at.row+c.times()-1, len(e.lines)-1)
		e.apply(c.op, pos{e.at.row, 0}, pos{last, len(e.lines[last])}, true)
		return
	}
	from := e.at
	line := e.lines[from.row]
	onWord := from.col < len(line) && !unicode.IsSpace(line[from.col])
	var to pos
	var how motionKind
	if c.op == "c" && k == "w" && onWord {
		// cw on a word leaves the space after it, as Vim does.
		to, how = e.wordRun(from), motionInclusive
		for range c.times() - 1 {
			to = e.wordEnd(to)
		}
	} else {
		to, how = e.motion(k, c)
	}
	switch how {
	case motionNone:
		return
	case motionLines:
		if to.row == from.row && (k == "j" || k == "k" || k == "up" || k == "down") {
			return
		}
		a, b := min(from.row, to.row), max(from.row, to.row)
		e.apply(c.op, pos{a, 0}, pos{b, len(e.lines[b])}, true)
		return
	case motionInclusive:
		to.col = min(to.col+1, len(e.lines[to.row]))
	case motionExclusive:
		if k == "w" && to.row > from.row && to.col <= e.indent(to.row).col {
			// The last word of a line doesn't take the line break with it.
			to = pos{to.row - 1, len(e.lines[to.row-1])}
		}
	}
	if to.before(from) {
		from, to = to, from
	}
	e.apply(c.op, from, to, false)
}

// apply yanks from up to to, and for d and c takes it out.
func (e *Editor) apply(op string, from, to pos, lines bool) {
	if from == to && !lines && op != "c" {
		return
	}
	if from != to || lines {
		e.reg = register{text: e.slice(from, to), lines: lines && !e.single}
	}
	switch {
	case op == "y" && lines:
		e.at.row = from.row
	case op == "y":
		e.at = from
	case op == "c":
		e.enterInsert()
		e.remove(from, to)
	case lines:
		e.begin()
		e.removeLines(from.row, to.row)
		e.commit()
	default:
		e.begin()
		e.remove(from, to)
		e.commit()
	}
	if e.mode != Insert {
		e.clamp()
	}
	e.want = e.at.col
}

// put pastes the register n times, after the cursor or its line, or before.
func (e *Editor) put(after bool, n int) {
	if e.reg.text == "" && !e.reg.lines {
		return
	}
	n = min(n, (maxText-len(e.Value()))/(len(e.reg.text)+1))
	if n < 1 {
		return
	}
	if e.reg.lines {
		row := e.at.row
		if after {
			row++
		}
		var rows [][]rune
		for range n {
			for _, l := range strings.Split(e.reg.text, "\n") {
				rows = append(rows, []rune(l))
			}
		}
		e.lines = append(e.lines[:row:row], append(rows, e.lines[row:]...)...)
		e.at = e.indent(row)
		e.want = e.at.col
		return
	}
	if after {
		e.at.col = min(e.at.col+1, len(e.lines[e.at.row]))
	}
	start := e.at
	e.insert(strings.Repeat(e.reg.text, n))
	if strings.Contains(e.reg.text, "\n") {
		e.at = start
	} else {
		e.at.col--
	}
	e.clamp()
	e.want = e.at.col
}
