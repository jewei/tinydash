package settings

import (
	"slices"

	"github.com/egoist/mygo/ui"
)

// libraryEditor creates, edits, and deletes snippets or quicklinks. Each
// kind has its own, which keeps an unsaved edit, and a save that still
// runs, while another section shows.
type libraryEditor struct {
	m         *Model
	quicklink bool
	// id is the open item's ID, or 0 for a new one; name, keyword, and text
	// are its fields.
	id                  ui.Signal[int64]
	name, keyword, text ui.Signal[string]
	// session counts the items opened in the editor, a new one included:
	// the reply to a save or delete, and its error, change only the item it
	// came from.
	session    int
	err        ui.Signal[string]
	confirming ui.Signal[bool]
	// busy is set while a save or delete runs, so a double click cannot
	// save twice.
	busy ui.Signal[bool]
	// focus is the control with the focus. A control that does not show yet
	// takes it as soon as it shows.
	focus ui.Signal[libraryFocus]
}

type libraryFocus uint8

const (
	focusNone libraryFocus = iota
	focusName
	focusKeep
	focusDelete
)

func newEditor(m *Model, quicklink bool) *libraryEditor {
	ed := &libraryEditor{m: m, quicklink: quicklink}
	return ed
}

// draft is the open item with the edits.
func (ed *libraryEditor) draft() LibraryItem {
	return LibraryItem{ID: ed.id.Peek(), Quicklink: ed.quicklink, Name: ed.name.Peek(), Keyword: ed.keyword.Peek(), Text: ed.text.Peek()}
}

func (ed *libraryEditor) noun() string {
	if ed.quicklink {
		return "Quicklink"
	}
	return "Snippet"
}

// items are the saved items of the editor's kind.
func (ed *libraryEditor) items() []LibraryItem {
	var out []LibraryItem
	for _, it := range ed.m.library.Get() {
		if it.Quicklink == ed.quicklink {
			out = append(out, it)
		}
	}
	return out
}

func (ed *libraryEditor) edit(item LibraryItem) {
	ed.session++
	ed.id.Set(item.ID)
	ed.name.Set(item.Name)
	ed.keyword.Set(item.Keyword)
	ed.text.Set(item.Text)
	ed.err.Set("")
	ed.confirming.Set(false)
}

// savedName is the name Delete asks with: the saved one, not an unsaved
// edit.
func (ed *libraryEditor) savedName() string {
	id := ed.id.Get()
	for _, it := range ed.m.library.Get() {
		if it.ID == id {
			return it.Name
		}
	}
	return ed.name.Get()
}

// listChanged keeps an open item that a delete removed open as a new one,
// with its text, so Save adds it again instead of failing.
func (ed *libraryEditor) listChanged() {
	id := ed.id.Peek()
	if id != 0 && !slices.ContainsFunc(ed.m.library.Peek(), func(it LibraryItem) bool { return it.ID == id }) {
		ed.id.Set(0)
		ed.confirming.Set(false)
	}
}

// begin starts a write, unless one runs, and returns the session it came
// from.
func (ed *libraryEditor) begin() (int, bool) {
	if ed.busy.Peek() {
		return 0, false
	}
	ed.busy.Set(true)
	ed.err.Set("")
	return ed.session, true
}

// end finishes a write: the list shows what the backend now holds, also
// after a failure.
func (ed *libraryEditor) end() {
	ed.busy.Set(false)
	ed.m.reloadLibrary()
}

// save sends the draft. Typing goes on while it runs: the reply replaces
// the draft only if nothing changed, and otherwise gives a new item its
// ID. Another item opened meanwhile stays as it is.
func (ed *libraryEditor) save() {
	from, ok := ed.begin()
	if !ok {
		return
	}
	sent := ed.draft()
	ed.m.backend.SaveLibraryItem(sent, func(saved LibraryItem, err error) {
		open := ed.session == from
		switch {
		case err != nil && open:
			ed.err.Set(err.Error())
		case err != nil:
		case open && ed.draft() == sent:
			ed.edit(saved)
		case open:
			ed.id.Set(saved.ID)
		}
		ed.end()
	})
}

func (ed *libraryEditor) remove() {
	id := ed.id.Peek()
	if id == 0 {
		return
	}
	from, ok := ed.begin()
	if !ok {
		return
	}
	ed.m.backend.DeleteLibraryItem(id, func(err error) {
		open := ed.session == from
		switch {
		case err != nil && open:
			ed.err.Set(err.Error())
		case err == nil && open:
			ed.edit(LibraryItem{})
			ed.focus.Set(focusName)
		}
		ed.end()
	})
}

func (ed *libraryEditor) askDelete() {
	ed.confirming.Set(true)
	ed.focus.Set(focusKeep)
}

func (ed *libraryEditor) keep() {
	ed.confirming.Set(false)
	ed.focus.Set(focusDelete)
}
