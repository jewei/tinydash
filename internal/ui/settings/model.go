package settings

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/jewei/tinydash/internal/core"
	"github.com/jewei/tinydash/internal/engine"
	"github.com/jewei/tinydash/internal/settings"
	"github.com/jewei/tinydash/internal/ui/kit"
)

type section string

const (
	general    section = "General"
	widgets    section = "Widgets"
	clipboard  section = "Clipboard"
	search     section = "Search"
	snippets   section = "Snippets"
	quicklinks section = "Quicklinks"
	about      section = "About"
)

var sections = []section{general, widgets, clipboard, search, snippets, quicklinks, about}

// modKeys is the app-shortcut modifier as the user knows it, on macOS and
// elsewhere.
var modKeys = map[bool]string{true: "⌘", false: "Ctrl"}

// Model is the Settings window's state and behavior. The view binds to its
// signals and calls its methods; all of it runs on the main thread.
type Model struct {
	backend Backend
	// mac and richClipboard say what this OS offers: Spotlight, and saving
	// images and copied files. Tests set them before the view is made.
	mac, richClipboard bool

	section ui.Signal[section]
	// saved is what the backend holds; queue holds the changes on their
	// way, the first one sent.
	saved   *ui.Signal[settings.Settings]
	queue   *ui.Signal[[]pending]
	sending bool
	// err is why the last change failed, unless it says so in its own
	// place (saveOwn), or another error for the page.
	err ui.Signal[string]

	// rec is the launcher shortcut's recorder.
	rec kit.Recording
	// steps are the pauses, saves, and resumes of recording, in order;
	// the first one runs.
	steps []func(next func())

	folders, skipped, cities listEditor
	weatherCity              textField
	// moveFocus is the move button with the focus, for the focus to follow
	// a tab that moves.
	moveFocus ui.Signal[moveButton]

	hidden, aliases, hotkeys *personalList

	confirmClear ui.Signal[bool]

	library *ui.Signal[[]LibraryItem]
	editors map[bool]*libraryEditor
}

type pending struct {
	change func(*settings.Settings)
	done   func(error)
	// own is set when done shows a refusal in its own place, so the page
	// banner does not show it again.
	own bool
}

// moveButton is a button that moves a tab up or down.
type moveButton struct {
	category core.Category
	up       bool
}

// New returns Settings on General, with the saved settings.
func New(b Backend) *Model {
	m := &Model{
		backend: b, mac: mac, richClipboard: richClipboard,
		saved:   ui.NewSignalFunc(b.Settings(), same[settings.Settings]),
		queue:   ui.NewSignalFunc[[]pending](nil, nil),
		library: ui.NewSignalFunc[[]LibraryItem](nil, slices.Equal),
		hidden:  newPersonalList(b.Hidden), aliases: newPersonalList(b.Aliases), hotkeys: newPersonalList(b.Hotkeys),
	}
	m.section.Set(general)
	m.editors = map[bool]*libraryEditor{false: newEditor(m, false), true: newEditor(m, true)}
	m.reload()
	return m
}

func same[T any](a, b T) bool { return reflect.DeepEqual(a, b) }

// Stale reads the saved settings, the library, and the hidden results
// again after they changed elsewhere, as in the launcher. A change on its
// way brings the saved settings back with it.
func (m *Model) Stale() {
	if !m.sending {
		m.saved.Set(m.backend.Settings())
	}
	m.reload()
}

// Close stops recording as the window closes, so the shortcuts turn on
// again.
func (m *Model) Close() { m.stopRecording("") }

func (m *Model) reload() {
	m.reloadPersonal()
	m.reloadLibrary()
}

func (m *Model) reloadPersonal() {
	m.hidden.reload()
	m.aliases.reload()
	m.hotkeys.reload()
}

func (m *Model) reloadLibrary() {
	m.library.Set(m.backend.Library())
	for _, ed := range m.editors {
		ed.listChanged()
	}
}

// values are the saved settings with the changes on their way on top.
func (m *Model) values() settings.Settings {
	v := m.saved.Get()
	for _, p := range m.queue.Get() {
		p.change(&v)
	}
	return v
}

// save sends a change after those before it, applied to the settings
// saved by then. done, if set, gets its outcome.
func (m *Model) save(change func(*settings.Settings), done func(error)) {
	m.enqueue(pending{change: change, done: done})
}

// saveOwn is save for a change whose done shows a refusal itself.
func (m *Model) saveOwn(change func(*settings.Settings), done func(error)) {
	m.enqueue(pending{change: change, done: done, own: true})
}

func (m *Model) enqueue(p pending) {
	m.queue.Set(append(m.queue.Peek(), p))
	m.send()
}

func (m *Model) send() {
	if m.sending || len(m.queue.Peek()) == 0 {
		return
	}
	m.sending = true
	p := m.queue.Peek()[0]
	m.backend.UpdateSettings(p.change, func(saved settings.Settings, err error) {
		m.sending = false
		m.queue.Set(m.queue.Peek()[1:])
		switch {
		case err == nil:
			m.saved.Set(saved)
			m.err.Set("")
		case !p.own:
			m.err.Set(err.Error())
		}
		if p.done != nil {
			p.done(err)
		}
		m.send()
	})
}

func (m *Model) open(s section) {
	m.section.Set(s)
	if s == search {
		m.reloadPersonal()
	}
}

// startRecording pauses the shortcuts and records. If the shortcut cannot
// pause, pressing it would show the launcher instead of being recorded, so
// recording stops and says why.
func (m *Model) startRecording() {
	n := m.rec.Start()
	m.then(func(next func()) {
		m.backend.PauseShortcuts(true, func(err error) {
			m.rec.Fail(n, err)
			next()
		})
	})
}

// stopRecording ends recording with the keys pressed, or "" for none,
// saves new keys, and then turns the shortcuts on again: the saved ones,
// new or old.
func (m *Model) stopRecording(shortcut string) {
	if !m.rec.On() {
		return
	}
	m.rec.Stop()
	n := m.rec.Last()
	changed := shortcut != "" && shortcut != m.values().Shortcut
	m.then(func(next func()) {
		resume := func(saveErr error) {
			m.rec.Fail(n, saveErr)
			m.backend.PauseShortcuts(false, func(err error) {
				m.rec.Resumed(n, err)
				next()
			})
		}
		if changed {
			m.saveOwn(func(s *settings.Settings) { s.Shortcut = shortcut }, resume)
		} else {
			resume(nil)
		}
	})
}

// then runs a step of recording after the steps before it, as pausing,
// saving, and resuming must not overtake each other: a resume that came
// after a newer pause would turn the shortcut on while recording. work
// calls next when it is done.
func (m *Model) then(work func(next func())) {
	m.steps = append(m.steps, work)
	if len(m.steps) == 1 {
		m.runStep()
	}
}

func (m *Model) runStep() {
	if len(m.steps) == 0 {
		return
	}
	m.steps[0](func() {
		m.steps = m.steps[1:]
		m.runStep()
	})
}

// moveTab moves a tab one place up or down, in the saved order. The focus
// stays on the button pressed, or goes to the other one when the tab came
// to the top or the bottom, where the first is off.
func (m *Model) moveTab(category core.Category, up bool) {
	m.save(func(s *settings.Settings) {
		tabs := slices.Clone(s.Tabs)
		from := slices.IndexFunc(tabs, func(t settings.Tab) bool { return t.Category == category })
		to := from + 1
		if up {
			to = from - 1
		}
		if from < 0 || to < 0 || to >= len(tabs) {
			return
		}
		tabs[from], tabs[to] = tabs[to], tabs[from]
		s.Tabs = tabs
	}, nil)
	switch tabs := m.values().Tabs; category {
	case tabs[0].Category:
		up = false
	case tabs[len(tabs)-1].Category:
		up = true
	}
	m.moveFocus.Set(moveButton{category, up})
}

// setTab turns a tab's Show or In All switch. A tab is never both hidden
// and out of All, as Normalize has it, so turning one off while the other
// is off turns the other on; the form shows it at once.
func (m *Model) setTab(category core.Category, shown bool, on bool) {
	m.save(func(s *settings.Settings) {
		tabs := slices.Clone(s.Tabs)
		for i, t := range tabs {
			if t.Category != category {
				continue
			}
			if shown {
				t.Shown = on
			} else {
				t.InAll = on
			}
			if !t.Shown && !t.InAll {
				t.Shown, t.InAll = !shown, shown
			}
			tabs[i] = t
		}
		s.Tabs = tabs
	}, nil)
}

// personalList is a Search list of results the user changed: the hidden
// ones, the aliases, or the hotkeys, each with a button that undoes it.
type personalList struct {
	read  func() []engine.Listed
	items *ui.Signal[[]engine.Listed]
	// focus is the result whose button has the focus, or emptyList.
	focus ui.Signal[core.ID]
	err   ui.Signal[string]
}

// emptyList is the personalList focus that stands for the text of an empty
// list, which takes the focus when no result is left. No result has this ID.
const emptyList core.ID = "list"

func newPersonalList(read func() []engine.Listed) *personalList {
	return &personalList{read: read, items: ui.NewSignalFunc[[]engine.Listed](nil, slices.Equal)}
}

func (l *personalList) reload() { l.items.Set(l.read()) }

// remove undoes the change of a result through the backend, then reads the
// list again and puts the focus on the row now in its place, or on the
// text of the empty list, so keyboard users keep their place.
func (l *personalList) remove(id core.ID, undo func(core.ID, func(error))) {
	l.err.Set("")
	at := slices.IndexFunc(l.items.Peek(), func(r engine.Listed) bool { return r.ID == id })
	undo(id, func(err error) {
		if err != nil {
			l.err.Set(err.Error())
			return
		}
		l.reload()
		next := emptyList
		if items := l.items.Peek(); len(items) > 0 {
			next = items[min(max(at, 0), len(items)-1)].ID
		}
		l.focus.Set(next)
	})
}

func (m *Model) clearHistory() {
	m.backend.ClearClipboard(func(err error) {
		if err != nil {
			m.err.Set(err.Error())
		}
	})
}

// listEditor is a list of text, such as folders, with Add and Remove.
type listEditor struct {
	draft  ui.Signal[string]
	notice ui.Signal[string]
	field  ui.Element
}

// addTo adds the draft to the list that get and set read and write in the
// saved settings, unless it is there. The text stays until the save
// works, so a refused entry can be fixed; the reason shows next to it.
func (m *Model) addTo(l *listEditor, items []string, limit int, ignoreCase bool, get func(*settings.Settings) *[]string) {
	value := strings.TrimSpace(l.draft.Peek())
	if len(items) >= limit || value == "" {
		return
	}
	same := func(item string) bool {
		if ignoreCase {
			return strings.EqualFold(item, value)
		}
		return item == value
	}
	if slices.ContainsFunc(items, same) {
		l.notice.Set(fmt.Sprintf("“%s” is already in the list.", value))
		return
	}
	l.notice.Set("")
	m.save(func(s *settings.Settings) {
		list := get(s)
		if !slices.ContainsFunc(*list, same) {
			*list = append(slices.Clip(*list), value)
		}
	}, func(err error) {
		switch {
		case err != nil:
			l.notice.Set(err.Error())
		case strings.TrimSpace(l.draft.Peek()) == value:
			l.draft.Set("")
		}
	})
}

// removeFrom removes item and gives the focus to the field, so it never
// falls back to the window.
func (m *Model) removeFrom(l *listEditor, item string, get func(*settings.Settings) *[]string) {
	l.notice.Set("")
	m.save(func(s *settings.Settings) {
		list := get(s)
		*list = slices.DeleteFunc(slices.Clone(*list), func(other string) bool { return other == item })
	}, func(err error) {
		if err != nil {
			l.notice.Set(err.Error())
		}
	})
	l.field.Focus()
}

// wholeNumber is the number in a field's draft, rounded and clamped to 1
// through most. An empty or invalid draft is no number, so the saved value
// stays instead of becoming 0.
func wholeNumber(draft string, most int) (int, bool) {
	n, err := strconv.ParseFloat(strings.TrimSpace(draft), 64)
	if err != nil || math.IsNaN(n) || math.IsInf(n, 0) {
		return 0, false
	}
	return int(min(max(math.Round(n), 1), float64(most))), true
}
