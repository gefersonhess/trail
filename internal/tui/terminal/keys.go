package terminal

import (
	"charm.land/cvt"
	tea "github.com/charmbracelet/bubbletea"
)

// Key types msg into the program.
func (t *Terminal) Key(msg tea.KeyMsg) {
	switch {
	case msg.Paste:
		t.screen.Paste(string(msg.Runes))
	case msg.Type == tea.KeyRunes && msg.Alt:
		for _, r := range msg.Runes {
			t.screen.SendKey(cvt.KeyPressEvent{Code: r, Mod: cvt.ModAlt})
		}
	case msg.Type == tea.KeyRunes:
		t.screen.SendText(string(msg.Runes))
	default:
		k, ok := keys[msg.Type]
		if !ok && msg.Type >= tea.KeyCtrlA && msg.Type <= tea.KeyCtrlZ {
			k, ok = cvt.KeyPressEvent{Code: 'a' + rune(msg.Type-tea.KeyCtrlA), Mod: cvt.ModCtrl}, true
		}
		if !ok {
			return
		}
		if msg.Alt {
			k.Mod |= cvt.ModAlt
		}
		t.screen.SendKey(k)
	}
}

// Mouse passes msg on, with its cell counted from the terminal's top left
// one. A program that didn't ask for the mouse never sees it.
func (t *Terminal) Mouse(msg tea.MouseMsg) {
	m := cvt.MouseClick{X: msg.X, Y: msg.Y, Button: cvt.MouseButton(min(max(msg.Button, tea.MouseButtonNone), tea.MouseButton11))}
	if msg.Shift {
		m.Mod |= cvt.ModShift
	}
	if msg.Alt {
		m.Mod |= cvt.ModAlt
	}
	if msg.Ctrl {
		m.Mod |= cvt.ModCtrl
	}
	switch {
	case tea.MouseEvent(msg).IsWheel():
		t.screen.SendMouse(cvt.MouseWheel(m))
	case msg.Action == tea.MouseActionMotion:
		t.screen.SendMouse(cvt.MouseMotion(m))
	case msg.Action == tea.MouseActionRelease:
		t.screen.SendMouse(cvt.MouseRelease(m))
	default:
		t.screen.SendMouse(m)
	}
}

// keys are the keys Bubble Tea names, but for ctrl and a letter.
var keys = map[tea.KeyType]cvt.KeyPressEvent{
	tea.KeyUp:               {Code: cvt.KeyUp},
	tea.KeyDown:             {Code: cvt.KeyDown},
	tea.KeyLeft:             {Code: cvt.KeyLeft},
	tea.KeyRight:            {Code: cvt.KeyRight},
	tea.KeyHome:             {Code: cvt.KeyHome},
	tea.KeyEnd:              {Code: cvt.KeyEnd},
	tea.KeyShiftUp:          {Code: cvt.KeyUp, Mod: cvt.ModShift},
	tea.KeyShiftDown:        {Code: cvt.KeyDown, Mod: cvt.ModShift},
	tea.KeyShiftLeft:        {Code: cvt.KeyLeft, Mod: cvt.ModShift},
	tea.KeyShiftRight:       {Code: cvt.KeyRight, Mod: cvt.ModShift},
	tea.KeyShiftHome:        {Code: cvt.KeyHome, Mod: cvt.ModShift},
	tea.KeyShiftEnd:         {Code: cvt.KeyEnd, Mod: cvt.ModShift},
	tea.KeyCtrlUp:           {Code: cvt.KeyUp, Mod: cvt.ModCtrl},
	tea.KeyCtrlDown:         {Code: cvt.KeyDown, Mod: cvt.ModCtrl},
	tea.KeyCtrlLeft:         {Code: cvt.KeyLeft, Mod: cvt.ModCtrl},
	tea.KeyCtrlRight:        {Code: cvt.KeyRight, Mod: cvt.ModCtrl},
	tea.KeyCtrlHome:         {Code: cvt.KeyHome, Mod: cvt.ModCtrl},
	tea.KeyCtrlEnd:          {Code: cvt.KeyEnd, Mod: cvt.ModCtrl},
	tea.KeyCtrlShiftUp:      {Code: cvt.KeyUp, Mod: cvt.ModCtrl | cvt.ModShift},
	tea.KeyCtrlShiftDown:    {Code: cvt.KeyDown, Mod: cvt.ModCtrl | cvt.ModShift},
	tea.KeyCtrlShiftLeft:    {Code: cvt.KeyLeft, Mod: cvt.ModCtrl | cvt.ModShift},
	tea.KeyCtrlShiftRight:   {Code: cvt.KeyRight, Mod: cvt.ModCtrl | cvt.ModShift},
	tea.KeyCtrlShiftHome:    {Code: cvt.KeyHome, Mod: cvt.ModCtrl | cvt.ModShift},
	tea.KeyCtrlShiftEnd:     {Code: cvt.KeyEnd, Mod: cvt.ModCtrl | cvt.ModShift},
	tea.KeyPgUp:             {Code: cvt.KeyPgUp},
	tea.KeyPgDown:           {Code: cvt.KeyPgDown},
	tea.KeyCtrlPgUp:         {Code: cvt.KeyPgUp, Mod: cvt.ModCtrl},
	tea.KeyCtrlPgDown:       {Code: cvt.KeyPgDown, Mod: cvt.ModCtrl},
	tea.KeyInsert:           {Code: cvt.KeyInsert},
	tea.KeyDelete:           {Code: cvt.KeyDelete},
	tea.KeyEnter:            {Code: cvt.KeyEnter},
	tea.KeyTab:              {Code: cvt.KeyTab},
	tea.KeyShiftTab:         {Code: cvt.KeyTab, Mod: cvt.ModShift},
	tea.KeyEsc:              {Code: cvt.KeyEscape},
	tea.KeyBackspace:        {Code: cvt.KeyBackspace},
	tea.KeySpace:            {Code: cvt.KeySpace},
	tea.KeyCtrlAt:           {Code: cvt.KeySpace, Mod: cvt.ModCtrl},
	tea.KeyCtrlBackslash:    {Code: '\\', Mod: cvt.ModCtrl},
	tea.KeyCtrlCloseBracket: {Code: ']', Mod: cvt.ModCtrl},
	tea.KeyCtrlCaret:        {Code: '^', Mod: cvt.ModCtrl},
	tea.KeyCtrlUnderscore:   {Code: '_', Mod: cvt.ModCtrl},
	tea.KeyF1:               {Code: cvt.KeyF1},
	tea.KeyF2:               {Code: cvt.KeyF2},
	tea.KeyF3:               {Code: cvt.KeyF3},
	tea.KeyF4:               {Code: cvt.KeyF4},
	tea.KeyF5:               {Code: cvt.KeyF5},
	tea.KeyF6:               {Code: cvt.KeyF6},
	tea.KeyF7:               {Code: cvt.KeyF7},
	tea.KeyF8:               {Code: cvt.KeyF8},
	tea.KeyF9:               {Code: cvt.KeyF9},
	tea.KeyF10:              {Code: cvt.KeyF10},
	tea.KeyF11:              {Code: cvt.KeyF11},
	tea.KeyF12:              {Code: cvt.KeyF12},
	tea.KeyF13:              {Code: cvt.KeyF13},
	tea.KeyF14:              {Code: cvt.KeyF14},
	tea.KeyF15:              {Code: cvt.KeyF15},
	tea.KeyF16:              {Code: cvt.KeyF16},
	tea.KeyF17:              {Code: cvt.KeyF17},
	tea.KeyF18:              {Code: cvt.KeyF18},
	tea.KeyF19:              {Code: cvt.KeyF19},
	tea.KeyF20:              {Code: cvt.KeyF20},
}
