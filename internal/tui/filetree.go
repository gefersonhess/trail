package tui

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// groupOpen reports whether a file group is unfolded: as the reviewer left
// it, or open when the review has no paths and its files are all there is.
func (r *review) groupOpen(group string) bool {
	if open, ok := r.wb.unfolded[group]; ok {
		return open
	}
	return group != "hidden" && (r.wb.allOpen || len(r.pathList()) == 0)
}

// treeLess orders paths as a file tree lists them: each folder's
// subfolders before its files, both by name.
func treeLess(a, b string) int {
	da, db := strings.Split(path.Dir(a), "/"), strings.Split(path.Dir(b), "/")
	if path.Dir(a) == "." {
		da = nil
	}
	if path.Dir(b) == "." {
		db = nil
	}
	for i := 0; i < len(da) && i < len(db); i++ {
		if c := strings.Compare(da[i], db[i]); c != 0 {
			return c
		}
	}
	switch {
	case len(da) > len(db):
		return -1
	case len(da) < len(db):
		return 1
	}
	return strings.Compare(path.Base(a), path.Base(b))
}

func sortTree(files []string) {
	slices.SortFunc(files, treeLess)
}

// treeDirs are the folder rows to draw before file, given the folders the
// file before it was in.
func (r *review) treeDirs(a *App, file string, last []string, inner int) ([]string, []string) {
	var dirs []string
	if d := path.Dir(file); d != "." {
		dirs = strings.Split(d, "/")
	}
	same := 0
	for same < len(dirs) && same < len(last) && dirs[same] == last[same] {
		same++
	}
	var rows []string
	for d := same; d < len(dirs); d++ {
		rows = append(rows, a.styles.muted.Render(cell("  "+strings.Repeat("  ", d)+"▾ "+dirs[d]+"/", inner, false)))
	}
	return rows, dirs
}

// treeFile is a file's row in the tree: whether its hunks are all seen, its
// name under its folder, and the lines it adds and removes.
func (r *review) treeFile(a *App, it railItem, cur bool, inner int) string {
	s := a.styles
	style := s.body
	if cur {
		style = s.cursor
	}
	f := r.files[it.file]
	seen := len(f.Hunks) > 0
	plus, minus := 0, 0
	for _, id := range f.Hunks {
		h := r.hunks[id]
		plus += h.New.Count
		minus += h.Old.Count
		seen = seen && r.state.Seen[id]
	}
	mark := s.muted.Render("○ ")
	if seen {
		mark = s.ok.Render("● ")
	}
	depth := strings.Count(it.file, "/")
	lead := style.Render("  " + strings.Repeat("  ", depth))
	counts := ""
	if plus > 0 {
		counts += s.ok.Render(fmt.Sprintf(" +%d", plus))
	}
	if minus > 0 {
		counts += s.danger.Render(fmt.Sprintf(" −%d", minus))
	}
	name := cell(path.Base(it.file), max(inner-lipgloss.Width(lead)-2-lipgloss.Width(counts), 4), false)
	return lead + mark + style.Render(name) + counts
}
