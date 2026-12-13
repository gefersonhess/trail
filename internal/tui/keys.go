package tui

import (
	"strconv"
	"strings"
)

// maxCount bounds a count typed before a motion, so 99999j doesn't walk a
// huge file one line at a time.
const maxCount = 9999

// keyseq reads multi-key commands such as "]s", "gg", "cc" and "2]]": an
// optional count, then keys until they name a command or can't start one.
type keyseq struct {
	count  int
	prefix []string
}

// feed adds one key. It returns the command once the keys typed so far name
// one of commands, with its count (1 when none was typed). With counts
// false, digits are commands of their own.
func (k *keyseq) feed(key string, commands []string, counts bool) (cmd string, count int, done bool) {
	if counts && len(k.prefix) == 0 && isDigit(key) && (key != "0" || k.count > 0) {
		n, _ := strconv.Atoi(key)
		k.count = min(k.count*10+n, maxCount)
		return "", 0, false
	}
	seq := strings.Join(append(k.prefix, key), "")
	for _, c := range commands {
		if c == seq {
			count = max(k.count, 1)
			k.reset()
			return c, count, true
		}
	}
	for _, c := range commands {
		if strings.HasPrefix(c, seq) && len(key) == 1 {
			k.prefix = append(k.prefix, key)
			return "", 0, false
		}
	}
	k.reset()
	return "", 0, true
}

func (k *keyseq) reset() {
	k.count = 0
	k.prefix = nil
}

// pending is what has been typed of an unfinished command, for the status
// line.
func (k *keyseq) pending() string {
	s := strings.Join(k.prefix, "")
	if k.count > 0 {
		s = strconv.Itoa(k.count) + s
	}
	return s
}

func isDigit(key string) bool {
	return len(key) == 1 && key[0] >= '0' && key[0] <= '9'
}
