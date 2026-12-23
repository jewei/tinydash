package settings

import (
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/jewei/tinydash/internal/settings"
)

// textField is text that saves when the field loses the focus or Enter is
// pressed. It shows the saved value while it is not edited.
type textField struct {
	draft   ui.Signal[string]
	editing bool
	// held: the draft was committed and is not saved yet, or its save
	// failed, so the field keeps it rather than the saved value.
	held bool
	// saving counts the saves on their way. While one is, the saved value
	// is not the last one committed, so each commit saves.
	saving int
	// notice says why the last save failed, next to the field: the
	// page's error line may be gone or scrolled out of view.
	notice ui.Signal[string]
}

// text is a row with a textField of at most maxLength characters.
func (m *Model) text(f *textField, label, name, placeholder string, maxLength int, field func(*settings.Settings) *string) {
	saved := func() string { return read(m, field) }
	row(label, "", func() {
		ui.Watch(saved, func(v, _ string) {
			if !f.editing && !f.held {
				f.draft.Set(v)
			}
		})
		commit := func() { m.commitText(f, saved(), field) }
		ui.TextInput(&f.draft).Placeholder(placeholder).MaxLength(maxLength).OnTextKey(enter(commit)).OnChange(func() {
			f.editing, f.held = true, false
			f.notice.Set("")
		}).OnFocus(func(focused bool) {
			if !focused && f.editing {
				commit()
			}
		}).Label(name).Style(fieldWidth)
	})
	alert(f.notice.Get)
}

// enter runs commit on a plain Enter in a text field.
func enter(commit func()) func(ui.TextKey) bool {
	return func(k ui.TextKey) bool {
		if k.Key != ui.KeyEnter || k.Mods != 0 {
			return false
		}
		commit()
		return true
	}
}

// commitText saves the draft without its surrounding spaces, when it is not
// the saved value. The field shows the trimmed text until the save ends;
// after a failure it keeps it and says why, so the text is not lost.
func (m *Model) commitText(f *textField, saved string, field func(*settings.Settings) *string) {
	f.editing = false
	text := strings.TrimSpace(f.draft.Peek())
	f.draft.Set(text)
	if text == saved && f.saving == 0 {
		// Back to the saved value with no save on its way: nothing is
		// held, and an earlier failure no longer applies.
		f.held = false
		f.notice.Set("")
		return
	}
	f.held = true
	f.saving++
	m.saveOwn(func(s *settings.Settings) { *field(s) = text }, func(err error) {
		f.saving--
		if f.draft.Peek() != text {
			return
		}
		if err != nil {
			f.notice.Set("Not saved. " + err.Error())
			return
		}
		f.held = false
		f.notice.Set("")
	})
}
