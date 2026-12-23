package launcher

import (
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// saveDelay is how long typing pauses before the note saves.
const saveDelay = 400 * time.Millisecond

// notepad is the Notepad widget's state, ported from Notepad in
// src/launcher/WidgetPane.tsx. A pause in typing, leaving the note, and the
// pane closing save it. A failed save leaves the text unsaved, so the next
// of those, or the pane coming back, tries again.
type notepad struct {
	// text is the note as the field shows it. Once loaded, only the field
	// changes it: a load that read tinydash.db before a save landed would
	// bring back older text.
	text   *ui.Signal[string]
	loaded bool
	// unsaved: text has changes that no save has sent yet.
	unsaved *ui.Signal[bool]
	// cancelPause ends the wait for a pause in typing, after which the note
	// saves.
	cancelPause func()
	// One save runs at a time, so an older text never lands last. saving
	// is set while it runs; again asks for one more save when it ends.
	saving *ui.Signal[bool]
	again  bool
	// failure is why the last save failed, until the next edit.
	failure *ui.Signal[string]
	// field is the note on screen, or nil, and focused whether it has the
	// keyboard.
	field   *ui.TextAreaElement
	focused *ui.Signal[bool]
}

func newNotepad() notepad {
	return notepad{
		text: ui.NewSignal(""), unsaved: ui.NewSignal(false), saving: ui.NewSignal(false),
		failure: ui.NewSignal(""), focused: ui.NewSignal(false), cancelPause: func() {},
	}
}

// takeNote takes the note of a widget load.
func (m *Model) takeNote(n *Note) {
	switch {
	case n == nil:
		// The Notepad is off. A note with nothing left to save, and no
		// save running, loads again when it is turned on. Otherwise it
		// keeps its text: a load may have read the note before the save
		// landed, and a note not saved shows and saves again then.
		if !m.note.unsaved.Peek() && !m.note.saving.Peek() {
			m.note.loaded = false
		}
	case n.Err == nil && !m.note.loaded:
		m.note.text.Set(n.Text)
		m.note.loaded = true
	}
}

// showsNote reports whether the note's field is on screen, or under the
// full JSON view.
func (m *Model) showsNote() bool {
	n := m.widgets.Get().Note
	return n != nil && n.Err == nil && m.showsWidgets()
}

// noteProblem is why the note cannot show while the Notepad is on, or "".
func (m *Model) noteProblem() string {
	if n := m.widgets.Get().Note; n != nil && n.Err != nil {
		return "Could not read the note. " + n.Err.Error()
	}
	return ""
}

// focusNote moves the keyboard to the note, or to the search field when the
// note does not show (Mod+J).
func (m *Model) focusNote() {
	if !m.showsNote() {
		m.focusSearch()
		return
	}
	// The full JSON view covers the note.
	m.jsonFor.Set("")
	ui.Flush()
	m.note.field.Focus()
}

// leaveNote moves the keyboard to the search field (Mod+J, Escape, Tab, or
// Shift+Tab in the note). The note saves as it loses it.
func (m *Model) leaveNote() { m.focusSearch() }

// saveNote sends the note to save, if it has changes no save has sent.
// While a save runs, it waits for that one to end.
func (m *Model) saveNote() {
	m.note.cancelPause()
	if !m.note.unsaved.Peek() {
		return
	}
	if m.note.saving.Peek() {
		m.note.again = true
		return
	}
	m.note.unsaved.Set(false)
	m.note.saving.Set(true)
	m.backend.SaveNote(m.note.text.Peek(), func(err error) {
		m.note.saving.Set(false)
		if err != nil {
			m.note.unsaved.Set(true)
			m.note.failure.Set(err.Error())
		} else {
			m.note.failure.Set("")
		}
		// A save asked for while this one ran has newer text to send.
		if m.note.again {
			m.note.again = false
			m.saveNote()
		}
	})
}

// followNote saves the note as the pane closes, and tries a failed save
// again as the pane comes back. Hidden saves it as the launcher hides.
func (m *Model) followNote() {
	type noteState struct{ launcher, note bool }
	ui.Watch(func() noteState { return noteState{m.shown.Get(), m.showsNote()} }, func(now, was noteState) {
		if now.launcher && now.note != (was.launcher && was.note) {
			m.saveNote()
		}
	})
}

// noteFocused notes that the note got or lost the keyboard. Leaving it
// saves it.
func (m *Model) noteFocused(on bool) {
	m.note.focused.Set(on)
	if !on {
		m.saveNote()
	}
}

// noteEdited saves the note once typing pauses.
func (m *Model) noteEdited() {
	m.note.unsaved.Set(true)
	m.note.failure.Set("")
	m.note.cancelPause()
	m.note.cancelPause = ui.Current().After(saveDelay, m.saveNote)
}

// notepadCard shows the note, at most as tall as room: the pane scrolls, so
// nothing else stops a long note from growing it.
func (m *Model) notepadCard(room func() float32) {
	c := ui.Current()
	note := ui.Column().Role(ui.RoleGroup).Label("Notepad")
	note.Style(cardStyle, s.Grow(1), s.MaxHeight(func() s.Length {
		if h := room(); h > 0 {
			return s.Px(h)
		}
		return s.Percent(100)
	})).Children(func() {
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text("Notepad").Style(hintText, s.FontWeight(600))
			keyCaps(modKey, "J")
			ui.Spacer()
			ui.Text(func() string { return wordCount(m.note.text.Get()) + " · " + m.note.status() }).
				Role(ui.RoleStatus).Style(hintText, s.SingleLine(true))
		})
		m.note.field = ui.TextAreaBase(m.note.text).OnChange(m.noteEdited).Placeholder("Jot something down…")
		m.note.field.Label("Notepad").OnFocus(func(on bool) {
			m.noteFocused(on)
			if on {
				// The note may be below the pane's fold.
				note.ScrollIntoView(ui.ScrollIntoViewOptions{})
			}
		}).Style(s.Grow(1), s.MinHeight(40), s.TextColor(p.Ink))
		ui.DynamicOn(m.note.failure.Get, func(failure string) {
			if failure != "" {
				ui.Text(failure).Role(ui.RoleAlert).Style(hintText, alertText)
			}
		})
	})
	// A note that closes with the keyboard, as when a load cannot read it,
	// leaves no field to type in: the search field takes the keys.
	ui.OnCleanup(func() {
		if m.note.focused.Peek() {
			c.Post(func() {
				m.noteFocused(false)
				m.focusInput()
			})
		}
	})
}

// status says whether the note is saved; the reason of a failure shows
// under the note.
func (n *notepad) status() string {
	switch {
	case n.failure.Get() != "":
		return "Not saved"
	case n.unsaved.Get() || n.saving.Get():
		return "Saving…"
	}
	return "Saved"
}

func wordCount(text string) string {
	if n := len(strings.Fields(text)); n != 1 {
		return strconv.Itoa(n) + " words"
	}
	return "1 word"
}
