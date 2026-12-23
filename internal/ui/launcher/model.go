package launcher

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/jewei/tinydash/internal/core"
	"github.com/jewei/tinydash/internal/ui/kit"
)

// historyLimit is how many past searches Up brings back.
const historyLimit = 50

// Model is the launcher's state and behavior. The keymap calls its methods,
// and the view binds to its signals, so a change shows by itself; all of it
// runs on the main thread. A function that reads signals can also serve as
// a binding.
type Model struct {
	backend Backend

	query    *ui.Signal[string]
	category *ui.Signal[core.Category]
	// results are the last search's. searches counts searches, as new
	// results may hold an edited item, whose details load again.
	results  *ui.Signal[[]core.Result]
	searches *ui.Signal[int]
	selected *ui.Signal[int]
	// settings are the backend's as the launcher last read them: as it
	// showed, and after the data changed.
	settings *ui.Signal[ViewSettings]
	// notice is why the last action failed, until the next edit.
	notice *ui.Signal[string]
	// enableError is why clipboard history did not turn on.
	enableError *ui.Signal[string]
	// warnings are problems found at startup that the user has not
	// dismissed yet, oldest first.
	warnings *ui.Signal[[]string]

	// widgets is what the pane showed from the last load. widgetLoads
	// counts loads, so one that a hide dropped never shows. One load runs
	// at a time, also across a hide, as reading the calendars can wait
	// seconds: widgetsLoading is set while it runs, and widgetsAgain asks
	// for one more after it, so changes that come quickly cost two loads
	// at most. widgetsLoaded counts the loads that ended.
	widgets                      *ui.Signal[Widgets]
	widgetLoads                  int
	widgetsLoading, widgetsAgain bool
	widgetsLoaded                *ui.Signal[int]
	// dismissedCard is the ID of the clipboard card the user dismissed,
	// kept while a query hides the pane. jsonFor is the ID of the card
	// whose full JSON view covers the pane, or "": a new card, a hide, an
	// edit, or another tab closes the view, as the Rust app's pane did as
	// it left the screen.
	dismissedCard *ui.Signal[string]
	jsonFor       *ui.Signal[string]
	// shown is set from Show to Hidden. The widgets and the details load
	// only while the panel shows, since loading them reads the clipboard
	// and the disk, and the clocks stand still while it is away.
	shown *ui.Signal[bool]
	// note is the Notepad's text and save state, which outlive the pane:
	// it closes while a query is typed.
	note notepad

	// detailLoads counts loads of details, so only the latest one shows.
	detailLoads int
	details     *ui.Signal[loadedDetails]
	// icons counts the file icons that came, which the rows ask for again.
	icons *ui.Signal[int]

	// history holds queries that ran a result, newest first, only while
	// TinyDash runs: a query can hold private text, so it is never saved.
	// recalled is the entry in the search field, until the user edits it,
	// or -1.
	history  []string
	recalled int

	// running is set while an action runs, so a second one does not start
	// on top of it.
	running *ui.Signal[bool]
	// savingHotkey is set while a hotkey saves; the shortcuts stay paused
	// until it ends, so the saved keys are what the app registers again.
	savingHotkey *ui.Signal[bool]
	// savingFor is the dialog whose save runs.
	savingFor *hotkeyDialog
	// paused is set while the global shortcuts are off for recording.
	paused bool
	// dragPending is set from a press on a drag area until a release. A
	// window manager that moves the panel can take that release; the next
	// one ends it then, which the app takes as no drag.
	dragPending bool

	menu    *ui.Signal[*menu]
	alias   *ui.Signal[*aliasDialog]
	hotkey  *ui.Signal[*hotkeyDialog]
	confirm *ui.Signal[*confirmation]

	// The view sets these as it makes them; input is nil before that.
	input *ui.TextInputElement
	list  *ui.ListElement[core.Result, core.ID]
	// aliasField is the alias dialog's field, which takes the focus back
	// after a failed save so the user can fix the alias.
	aliasField *ui.TextInputElement
	// pointer is where the pointer last was in the window.
	pointer ui.Point
	// repeat is whether the last key came as an auto-repeat. A text field
	// takes Enter before any shortcut and tells no repeat, so the view
	// notes it as the key comes.
	repeat bool
}

type confirmation struct {
	action core.ResultAction
	from   core.ID
}

type aliasDialog struct {
	id     core.ID
	title  string
	text   ui.Signal[string]
	err    ui.Signal[string]
	saving ui.Signal[bool]
}

type hotkeyDialog struct {
	id       core.ID
	title    string
	shortcut string // the hotkey the result has now, or ""
	rec      kit.Recording
}

// New returns a launcher on the All tab with an empty query.
func New(b Backend) *Model {
	m := &Model{
		backend:       b,
		query:         ui.NewSignal(""),
		category:      ui.NewSignal(core.CategoryAll),
		results:       ui.NewSignalFunc[[]core.Result](nil, nil),
		searches:      ui.NewSignal(0),
		selected:      ui.NewSignal(0),
		settings:      ui.NewSignalFunc(b.Settings(), same[ViewSettings]),
		notice:        ui.NewSignal(""),
		enableError:   ui.NewSignal(""),
		warnings:      ui.NewSignalFunc[[]string](nil, nil),
		widgets:       ui.NewSignalFunc(Widgets{}, nil),
		widgetsLoaded: ui.NewSignal(0),
		dismissedCard: ui.NewSignal(""),
		jsonFor:       ui.NewSignal(""),
		shown:         ui.NewSignal(false),
		note:          newNotepad(),
		details:       ui.NewSignalFunc(loadedDetails{}, sameDetails),
		icons:         ui.NewSignal(0),
		recalled:      -1,
		running:       ui.NewSignal(false),
		savingHotkey:  ui.NewSignal(false),
		menu:          ui.NewSignal[*menu](nil),
		alias:         ui.NewSignal[*aliasDialog](nil),
		hotkey:        ui.NewSignal[*hotkeyDialog](nil),
		confirm:       ui.NewSignal[*confirmation](nil),
	}
	m.search(false)
	return m
}

// same is the equality of data that == cannot compare.
func same[T any](a, b T) bool { return reflect.DeepEqual(a, b) }

// Show starts over as the panel shows: an empty query on category, or on
// All for "". Open dialogs and the menu close; a save that still runs ends
// without them.
func (m *Model) Show(category core.Category) {
	if category == "" {
		category = core.CategoryAll
	}
	m.menu.Set(nil)
	m.alias.Set(nil)
	m.confirm.Set(nil)
	m.closeHotkeyNow()
	m.jsonFor.Set("")
	m.notice.Set("")
	m.enableError.Set("")
	m.query.Set("")
	m.recalled = -1
	m.settings.Set(m.backend.Settings())
	m.category.Set(category)
	m.warnings.Set(append(m.warnings.Peek(), m.backend.Warnings()...))
	m.search(false)
	m.shown.Set(true)
	m.loadWidgets()
	m.focusSearch()
}

// Hidden stops recording as the panel hides: recording pauses the
// launcher shortcut and every hotkey, which must work again while the
// panel is away. A hide need not blur the view first. The full JSON view
// closes too, so the next show starts on the widgets. The clipboard card
// goes, with any load on its way: the clipboard may change while the
// panel is away, and the next show reads it again.
func (m *Model) Hidden() {
	m.stopRecording("")
	m.saveNote()
	m.jsonFor.Set("")
	m.shown.Set(false)
	m.changeWidgets(func(w *Widgets) { w.Card = nil })
	m.widgetLoads++
	m.widgetsAgain = false
}

// ShownAgain says that the panel shows again as it was, after a command
// that hid it failed, and loads the widgets again.
func (m *Model) ShownAgain() {
	m.shown.Set(true)
	m.settings.Set(m.backend.Settings())
	m.loadWidgets()
}

// Stale searches again after the data changed, keeping the selected
// result, and loads the widgets again while the panel shows: a setting may
// have changed them. A hidden panel loads them as it shows.
func (m *Model) Stale() {
	m.settings.Set(m.backend.Settings())
	m.search(true)
	if m.shown.Get() {
		m.loadWidgets()
	}
}

// IconsLoaded says that a file icon came that FileIcon had not.
func (m *Model) IconsLoaded() { m.icons.Set(m.icons.Peek() + 1) }

func (m *Model) changeWidgets(change func(*Widgets)) {
	w := m.widgets.Peek()
	change(&w)
	m.widgets.Set(w)
}

func (m *Model) loadWidgets() {
	// The focus timer is in memory: it shows its state at once, also while
	// a load waits on the calendars.
	m.changeWidgets(func(w *Widgets) { w.Focus = m.backend.FocusTimer() })
	if m.widgetsLoading {
		m.widgetsAgain = true
		return
	}
	m.widgetsLoading = true
	m.widgetLoads++
	load := m.widgetLoads
	m.backend.Widgets(func(w Widgets) {
		again := m.widgetsAgain
		m.widgetsLoading, m.widgetsAgain = false, false
		// A load that a hide dropped shows nothing; a show since then
		// asked for its own load after it.
		if load == m.widgetLoads {
			if w.Card == nil || w.Card.ID != m.jsonFor.Get() {
				// Another card, or none, closes the view, so the view
				// never comes back when the first card does.
				m.jsonFor.Set("")
			}
			// The timer may have changed while the load ran.
			w.Focus = m.backend.FocusTimer()
			m.takeNote(w.Note)
			m.widgets.Set(w)
			m.widgetsLoaded.Set(m.widgetsLoaded.Peek() + 1)
		}
		if again && m.shown.Get() {
			m.loadWidgets()
		}
	})
}

// showsWidgets reports whether the widget pane shows: on All with nothing
// typed, while a widget is on.
func (m *Model) showsWidgets() bool {
	return m.category.Get() == core.CategoryAll && m.query.Get() == "" && m.widgets.Get().any()
}

func (w Widgets) any() bool { return w.ClipCards || w.anyCard() }

// anyCard reports whether a widget besides the clipboard cards is on.
func (w Widgets) anyCard() bool {
	return w.Clocks || w.UpNext != nil || w.Weather != nil || w.Focus != nil || w.Disk != nil || w.Note != nil
}

// WidgetsChanged loads the widgets again after one changed on its own, as
// when a phase of the focus timer ends. While the panel is away it loads
// nothing: a load reads the clipboard for its card, and the next Show
// loads anyway.
func (m *Model) WidgetsChanged() {
	if m.shown.Get() {
		m.loadWidgets()
	}
}

// focusActions are the focus timer's actions while the pane shows it, and
// the full JSON view does not cover it.
func (m *Model) focusActions() []FocusAction {
	focus := m.widgets.Get().Focus
	if focus == nil || !m.showsWidgets() || m.showsJSON() {
		return nil
	}
	return focus.Actions
}

func (m *Model) hasFocusTimer() bool { return len(m.focusActions()) > 0 }

// runFocusTimer runs the focus timer's main action, as Mod+P does.
func (m *Model) runFocusTimer() {
	if actions := m.focusActions(); len(actions) > 0 {
		m.controlFocus(actions[0])
	}
}

// controlFocus runs one of the focus timer's actions and shows the
// timer's new state at once, so a second press acts on it. It does not
// wait for an action that runs: the timer is separate from them. A load
// of the widgets that runs takes the timer's state as it ends.
func (m *Model) controlFocus(a FocusAction) {
	timer, err := m.backend.ControlFocus(a.Control)
	m.changeWidgets(func(w *Widgets) { w.Focus = timer })
	m.notice.Set("")
	if err != nil {
		m.notice.Set(err.Error())
	}
}

// warning is the startup warning on screen, or "". An action's failure
// takes its place until the next edit.
func (m *Model) warning() string {
	warnings := m.warnings.Get()
	if m.notice.Get() != "" || len(warnings) == 0 {
		return ""
	}
	return warnings[0]
}

func (m *Model) dismissWarning() {
	if m.warning() != "" {
		m.warnings.Set(m.warnings.Peek()[1:])
	}
}

// TypeQuery puts text in the search field, as a keyword row asks once the
// engine checked it.
func (m *Model) TypeQuery(text string) {
	m.menu.Set(nil)
	m.setQuery(text)
	m.focusSearch()
}

// search shows the results of the query and the tab. keep holds the
// selected result, or its position when it is gone, as after a delete; a
// new query or tab selects the first row.
func (m *Model) search(keep bool) {
	var id core.ID
	selected := m.selected.Peek()
	if old := m.results.Peek(); keep && selected < len(old) {
		id = old[selected].ID
	}
	results := m.backend.Search(m.query.Peek(), m.category.Peek())
	switch i := slices.IndexFunc(results, func(r core.Result) bool { return r.ID == id }); {
	case !keep:
		selected = 0
	case i >= 0:
		selected = i
	default:
		selected = max(0, min(selected, len(results)-1))
	}
	m.results.Set(results)
	m.selected.Set(selected)
	m.searches.Set(m.searches.Peek() + 1)
	m.scrollToSelected()
}

// rows are the results on screen. While the Clipboard tab says history is
// off it shows none, and keys must not act on hidden ones.
func (m *Model) rows() []core.Result {
	if m.clipboardOff() {
		return nil
	}
	return m.results.Get()
}

func (m *Model) selectedRow() (core.Result, bool) {
	rows := m.rows()
	if i := m.selected.Get(); i < len(rows) {
		return rows[i], true
	}
	return core.Result{}, false
}

func (m *Model) clipboardOff() bool {
	return m.category.Get() == core.CategoryClipboard && !m.settings.Get().ClipboardHistory
}

func (m *Model) scrollToSelected() {
	if m.input == nil || m.selected.Peek() >= len(m.rows()) {
		return
	}
	// The list takes the new results first.
	ui.Flush()
	m.list.ScrollTo(m.selected.Peek(), 0)
}

// edited runs after the user changed the search field.
func (m *Model) edited() {
	m.jsonFor.Set("")
	m.recalled = -1
	m.notice.Set("")
	m.search(false)
}

// setQuery puts a query in the search field, with the caret at its end, so
// the user types on there.
func (m *Model) setQuery(q string) {
	m.query.Set(q)
	m.edited()
	if m.input != nil {
		ui.Flush()
		n := utf8.RuneCountInString(q)
		m.input.SetTextSelection(n, n)
	}
}

func (m *Model) setCategory(category core.Category) {
	m.category.Set(category)
	m.jsonFor.Set("")
	m.notice.Set("")
	m.search(false)
}

// tabs are All, then the tabs Settings shows. A hidden tab opened on
// purpose shows while it is open, so the view has a name.
func (m *Model) tabs() []core.Category {
	tabs := append([]core.Category{core.CategoryAll}, m.settings.Get().Tabs...)
	if !slices.Contains(tabs, m.category.Get()) {
		tabs = append(tabs, m.category.Get())
	}
	return tabs
}

// moveCategory goes to the next or previous tab shown. With one tab there
// is nowhere to go, and starting it over would drop the error on screen.
func (m *Model) moveCategory(by int) {
	tabs := m.tabs()
	i := slices.Index(tabs, m.category.Get())
	next := tabs[(i+by+len(tabs))%len(tabs)]
	if next != m.category.Get() {
		m.setCategory(next)
	}
}

func (m *Model) move(by int) {
	m.selected.Set(max(0, min(m.selected.Peek()+by, len(m.rows())-1)))
	m.scrollToSelected()
}

// up brings back a past search on the first row, else moves up. A held Up
// stops at the first row: only a new press brings back a search.
func (m *Model) up(repeat bool) {
	if !repeat && m.recall() {
		return
	}
	m.move(-1)
}

// recall puts the search before the one in the field, when the field is
// empty or Up filled it, and reports whether it did.
func (m *Model) recall() bool {
	if m.selected.Get() != 0 {
		return false
	}
	fromHistory := m.recalled >= 0 && m.recalled < len(m.history) && m.history[m.recalled] == m.query.Get()
	if m.query.Get() != "" && !fromHistory {
		return false
	}
	next := 0
	if fromHistory {
		next = m.recalled + 1
	}
	if next >= len(m.history) {
		return false
	}
	m.setQuery(m.history[next])
	m.recalled = next
	return true
}

func (m *Model) remember(text string) {
	m.history = slices.DeleteFunc(m.history, func(s string) bool { return s == text })
	m.history = slices.Insert(m.history, 0, text)
	m.history = m.history[:min(len(m.history), historyLimit)]
}

// runSelected runs the selected row's main action, or turns clipboard
// history on from the Clipboard tab's empty view.
func (m *Model) runSelected() {
	if m.clipboardOff() {
		m.enableClipboard()
		return
	}
	m.runRow(m.selected.Get(), 0)
}

func (m *Model) runSecondary() { m.runRow(m.selected.Get(), 1) }

// runRow runs the action at position of a row, if both are there.
func (m *Model) runRow(row, position int) {
	rows := m.rows()
	if row < len(rows) && position < len(rows[row].Actions) {
		m.runResult(rows[row], position)
	}
}

// runResult runs one of a result's actions. Usage ranking learns only from
// the main action.
func (m *Model) runResult(r core.Result, position int) {
	var from core.ID
	if position == 0 {
		from = r.ID
	}
	// A keyword row only types; the query worth keeping is the one it starts.
	if q := strings.TrimSpace(m.query.Get()); q != "" && !isTypeQuery(r.Actions[position].Action) {
		m.remember(q)
	}
	m.start(r.Actions[position], r.Title, from)
}

func isTypeQuery(a core.Action) bool {
	_, ok := a.(core.TypeQuery)
	return ok
}

// start runs an action, or first asks for what it needs: an alias, keys,
// or a confirmation.
func (m *Model) start(ra core.ResultAction, title string, from core.ID) {
	switch a := ra.Action.(type) {
	case core.SetAlias:
		d := &aliasDialog{id: a.ID, title: title}
		d.text.Set(a.Alias)
		m.alias.Set(d)
	case core.SetHotkey:
		m.hotkey.Set(&hotkeyDialog{id: a.ID, title: title, shortcut: a.Shortcut})
		m.startRecording()
	default:
		if ra.Confirm != "" {
			m.confirm.Set(&confirmation{action: ra, from: from})
		} else {
			m.perform(ra.Action, from)
		}
	}
}

func (m *Model) perform(a core.Action, from core.ID) {
	if m.running.Get() {
		return
	}
	m.running.Set(true)
	m.notice.Set("")
	m.backend.Run(a, from, func(err error) {
		m.running.Set(false)
		if err != nil {
			m.notice.Set(err.Error())
		}
	})
}

// deletion is the selected row's action that deletes a history entry,
// which Mod+Backspace runs, and its position.
func (m *Model) deletion() (core.Result, int, bool) {
	r, ok := m.selectedRow()
	if !ok {
		return r, 0, false
	}
	i := slices.IndexFunc(r.Actions, func(ra core.ResultAction) bool { return deletesEntry(ra.Action) })
	return r, i, i >= 0
}

func deletesEntry(a core.Action) bool {
	switch a.(type) {
	case core.DeleteClip, core.DeleteCalculation:
		return true
	}
	return false
}

func (m *Model) canDelete() bool {
	_, _, ok := m.deletion()
	return ok
}

func (m *Model) deleteSelected() {
	if r, i, ok := m.deletion(); ok {
		m.runResult(r, i)
	}
}

func (m *Model) openSettings() { m.start(core.Do("Settings", core.OpenSettings{}), "", "") }

func (m *Model) enableClipboard() {
	m.enableError.Set("")
	m.backend.EnableClipboardHistory(func(err error) {
		if err != nil {
			m.enableError.Set(err.Error())
		}
	})
}

// escape closes what is on top: a dialog, then the menu, then the full
// JSON view, then a startup warning; with nothing left it hides the
// launcher with its query, as the Rust app did.
func (m *Model) escape() {
	switch {
	case m.confirm.Get() != nil:
		m.cancelConfirm()
	case m.alias.Get() != nil:
		m.cancelAlias()
	case m.hotkey.Get() != nil && m.hotkey.Get().rec.On():
		m.stopRecording("")
	case m.hotkey.Get() != nil:
		m.closeHotkey()
	case m.menu.Get() != nil:
		m.closeMenu()
	case m.showsJSON():
		m.jsonFor.Set("")
	case m.warning() != "":
		m.dismissWarning()
	default:
		m.backend.Hide()
	}
}

// overlay reports whether a dialog or the menu takes the keyboard.
func (m *Model) overlay() bool {
	return m.menu.Get() != nil || m.alias.Get() != nil || m.hotkey.Get() != nil || m.confirm.Get() != nil
}

// focusInput moves the keyboard to the search field, unless the menu or a
// dialog has it.
func (m *Model) focusInput() {
	if !m.overlay() {
		m.focusSearch()
	}
}

func (m *Model) focusSearch() {
	if m.input != nil {
		// An overlay that just closed lets go of the keyboard first.
		ui.Flush()
		m.input.Focus()
	}
}

func (m *Model) confirmPending() {
	c := m.confirm.Get()
	m.confirm.Set(nil)
	if c != nil {
		m.perform(c.action.Action, c.from)
	}
	m.focusInput()
}

func (m *Model) cancelConfirm() {
	m.confirm.Set(nil)
	m.focusInput()
}

// saveAlias saves the alias typed; empty removes it. The dialog closes once
// it is saved, and shows the reason when it is not.
func (m *Model) saveAlias() {
	d := m.alias.Get()
	if d == nil || d.saving.Peek() {
		return
	}
	if m.running.Get() {
		d.err.Set("Another action is still running. Save again when it ends.")
		return
	}
	m.running.Set(true)
	d.saving.Set(true)
	d.err.Set("")
	m.backend.Run(core.SetAlias{ID: d.id, Alias: d.text.Peek()}, "", func(err error) {
		m.running.Set(false)
		d.saving.Set(false)
		// The launcher may have been shown again meanwhile, with a new start.
		if m.alias.Get() != d {
			return
		}
		if err != nil {
			d.err.Set(err.Error())
			ui.Flush()
			m.aliasField.Focus()
			return
		}
		m.alias.Set(nil)
		m.focusInput()
	})
}

// cancelAlias closes the alias dialog. A save already sent cannot be taken
// back, so it is not cancelled.
func (m *Model) cancelAlias() {
	if d := m.alias.Peek(); d == nil || d.saving.Peek() {
		return
	}
	m.alias.Set(nil)
	m.focusInput()
}

// errHotkeySaving is why recording does not start while a save runs.
var errHotkeySaving = errors.New("Another hotkey is still saving. Record again when it ends.")

// startRecording pauses the global shortcuts, so pressing one records it.
// If they cannot pause, pressing the current one would open the launcher,
// so recording stops and says why.
func (m *Model) startRecording() {
	d := m.hotkey.Get()
	if d == nil {
		return
	}
	// Keys recorded now could not be saved until the running save ends.
	// The dialog's own save keeps its place, so its refusal can show;
	// another dialog's save is the reason given.
	if m.savingHotkey.Get() && m.savingFor == d {
		return
	}
	n := d.rec.Start()
	if m.savingHotkey.Get() {
		d.rec.Fail(n, errHotkeySaving)
		return
	}
	if m.paused {
		return
	}
	if err := m.backend.PauseShortcuts(true); err != nil {
		d.rec.Fail(n, err)
		return
	}
	m.paused = true
}

// stopRecording ends recording with the keys pressed, or "" for none, and
// saves new keys at once.
func (m *Model) stopRecording(shortcut string) {
	d := m.hotkey.Get()
	if d == nil || !d.rec.On() {
		return
	}
	d.rec.Stop()
	if shortcut != "" && shortcut != d.shortcut {
		m.saveHotkey(shortcut)
		return
	}
	m.resumeShortcuts()
}

// saveHotkey saves keys for the result; "" removes its hotkey. The dialog
// closes once they are saved, and shows the reason when they are not.
func (m *Model) saveHotkey(shortcut string) {
	d := m.hotkey.Get()
	if d == nil || m.savingHotkey.Get() {
		return
	}
	n := d.rec.Save()
	m.savingHotkey.Set(true)
	m.savingFor = d
	m.backend.Run(core.SetHotkey{ID: d.id, Shortcut: shortcut}, "", func(err error) {
		m.savingHotkey.Set(false)
		m.savingFor = nil
		if m.hotkey.Get() == d {
			if err != nil {
				d.rec.Fail(n, err)
			} else {
				m.hotkey.Set(nil)
				m.focusInput()
			}
		}
		m.resumeShortcuts()
	})
}

// closeHotkey closes the hotkey dialog, unless a save runs: it cannot be
// taken back.
func (m *Model) closeHotkey() {
	if m.savingHotkey.Get() {
		return
	}
	m.closeHotkeyNow()
	m.focusInput()
}

func (m *Model) closeHotkeyNow() {
	m.hotkey.Set(nil)
	m.resumeShortcuts()
}

// resumeShortcuts turns the global shortcuts on again once nothing records
// and no save runs: the app then registers the keys saved last.
func (m *Model) resumeShortcuts() {
	d := m.hotkey.Peek()
	if !m.paused || m.savingHotkey.Peek() || d != nil && d.rec.On() {
		return
	}
	m.paused = false
	err := m.backend.PauseShortcuts(false)
	switch {
	case d != nil:
		d.rec.Resumed(d.rec.Last(), err)
	case err != nil:
		m.notice.Set(err.Error())
	}
}
