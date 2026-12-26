package tui

import (
	"slices"
	"strings"
)

// pictureOutput shows images over the cells placeholders names them in.
type pictureOutput interface {
	send(png []byte, cols, rows int) uint32
	free(ids []uint32)
	aspect() float64
}

var (
	_ pictureOutput = (*Graphics)(nil)
	_ pictureOutput = (*pagePictures)(nil)
)

// PagePicture is an image a page draws over Cols×Rows cells.
type PagePicture struct {
	PNG  []byte `json:"png"`
	Cols int    `json:"cols"`
	Rows int    `json:"rows"`
}

// maxPagePicture is the most bytes of a picture from a repository that a page
// is sent: it travels between the lines that answer keys.
const maxPagePicture = 4 << 20

// PageSlice is the part of a picture in one row of cells.
type PageSlice struct {
	ID  uint32
	Row int
}

// PageLook is how the page around the app looks.
type PageLook struct {
	Light bool
}

// pagePictures keeps the images of a page.
type pagePictures struct {
	live map[uint32]PagePicture
	last uint32
}

func (p *pagePictures) send(png []byte, cols, rows int) uint32 {
	p.last++
	p.live[p.last] = PagePicture{PNG: png, Cols: cols, Rows: rows}
	return p.last
}

func (p *pagePictures) free(ids []uint32) {
	for _, id := range ids {
		delete(p.live, id)
	}
}

// aspect is what page.module.css makes of a cell: a row of 18px, and
// characters 0.6 of a 12px font wide.
func (p *pagePictures) aspect() float64 { return 2.5 }

// pagePictures are the pictures on the page's boxes, by id.
func (a *App) pagePictures(page Page) map[uint32]PagePicture {
	out, ok := a.diagrams.out.(*pagePictures)
	if !ok {
		return nil
	}
	shown := map[uint32]PagePicture{}
	add := func(rows []PageRow) {
		for _, r := range rows {
			for _, s := range slices.Concat(r.Spans, r.Other) {
				if s.Picture == nil {
					continue
				}
				if pic, ok := out.live[s.Picture.ID]; ok {
					shown[s.Picture.ID] = pic
				}
			}
		}
	}
	for _, c := range page.Columns {
		for _, b := range c.Boxes {
			add(b.Rows)
		}
	}
	if page.Popup != nil {
		add(page.Popup.Rows)
	}
	return shown
}

// placeholderRow is the row of its picture that a placeholder starts, or -1
// for one that goes on from the cell before.
func placeholderRow(cell string) int {
	marks := []rune(strings.TrimPrefix(cell, placeholder))
	if len(marks) == 0 {
		return -1
	}
	return slices.Index(diacritics, marks[0])
}

func (a *App) look(l PageLook) {
	if a.diagrams.light == l.Light {
		return
	}
	a.diagrams.light = l.Light
	a.diagrams.drawn++
	clear(a.styles.mdCache)
}
