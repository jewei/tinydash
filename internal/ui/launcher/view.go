package launcher

import (
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jewei/tinydash/internal/core"
	"github.com/jewei/tinydash/internal/settings"
	"github.com/jewei/tinydash/internal/ui/kit"
)

// p holds the colors of the launcher, for the light and the dark theme.
var p = kit.Colors

var page = s.Size(s.Fill, s.Fill)

// View builds the panel's content: give it to the window as ui.View(m.View).
// It runs once; what it shows follows the model's signals.
func (m *Model) View() {
	kit.Themed(func() settings.Theme { return m.settings.Get().Theme })
	m.shortcuts()
	m.followNote()
	var actions ui.Element
	ui.Column().ObserveInput(m.observe).OnPointerMove(m.pointerMoved).Style(page).Children(func() {
		m.searchBar()
		m.tabBar()
		m.noticeBar()
		m.body()
		actions = m.footer()
	})
	m.overlays(actions)
}

// shortcuts binds the keymaps. The menu and the dialogs take the keyboard
// while they show; keys behind them must not act. Keys in the note type
// there: Mod+J, Escape, Tab, and Shift+Tab leave it, for the search field.
func (m *Model) shortcuts() {
	c := ui.Current()
	bind := func(b binding) {
		ui.Shortcut(b.mods, b.key, func() { b.run(m, c.ShortcutRepeated()) })
	}
	ui.Show(func() bool { return !m.overlay() && !m.note.focused.Get() }, func() {
		for _, b := range keymap {
			if b.when == nil {
				bind(b)
			} else {
				ui.Show(func() bool { return b.when(m) }, func() { bind(b) })
			}
		}
	})
	ui.Show(func() bool { return !m.overlay() && m.note.focused.Get() }, func() {
		for _, b := range noteKeymap {
			bind(b)
		}
	})
}

// observe notes whether the last key came as a repeat; a press of the
// pointer is no repeat.
func (m *Model) observe(ev ui.InputEvent) {
	switch ev.Kind {
	case ui.InputKeyDown:
		m.repeat = ev.Repeat
	case ui.InputPointerDown:
		m.repeat = false
	case ui.InputPointerUp:
		// A press on a bar that is let go of moves the panel no more.
		m.endDrag()
	}
}

func (m *Model) endDrag() {
	if m.dragPending {
		m.dragPending = false
		m.backend.DragEnded()
	}
}

// pointerMoved notes where the pointer is in the window, over what does not
// follow it itself.
func (m *Model) pointerMoved(x, y float32) { m.pointer = ui.Point{X: x, Y: y} }

// onPointed runs fn as the pointer moves over el. Only a real move counts,
// to another place in the window: an event under a still pointer, as when
// a modifier changes, must not take the selection from the keyboard.
func (m *Model) onPointed(el ui.Element, fn func()) {
	el.OnPointerMove(func(x, y float32) {
		wx, wy := el.LocalToWindow(x, y)
		if at := (ui.Point{X: wx, Y: wy}); at != m.pointer {
			m.pointer = at
			fn()
		}
	})
}

// part shows a piece of the view for the data that read gives, or nothing
// for nil. It makes the piece anew only when the data changes, not each
// time it is loaded.
func part[T any](read func() *T, show func(T)) {
	data := ui.NewMemoFunc(read, same[*T])
	ui.DynamicOn(data.Get, func(v *T) {
		if v != nil {
			show(*v)
		}
	})
}

// clock is the window's time, set again after next, which says how long
// what it shows stays right, or 0 for ever. It is no timer that polls, and
// it stands still while the panel is away.
func (m *Model) clock(next func(now time.Time) time.Duration) *ui.Signal[time.Time] {
	c := ui.Current()
	now := ui.NewSignal(c.Now())
	ui.Watch(m.shown.Get, func(shown, _ bool) {
		if !shown {
			return
		}
		cancel := func() {}
		var tick func()
		tick = func() {
			now.Set(c.Now())
			if wait := next(now.Peek()); wait > 0 {
				cancel = c.After(wait, tick)
			}
		}
		tick()
		ui.OnCleanup(func() { cancel() })
	})
	return now
}

func (m *Model) searchBar() {
	ui.Row().Style(s.Padding(16, 24, 8, 24), s.Gap(12), s.Align(s.Center)).Children(func() {
		ui.Icon(glyphs["search"]).Style(s.FontSize(20), s.TextColor(p.Accent))
		m.input = ui.TextInputBase(m.query).Placeholder("Search apps, files, clipboard, and more").OnChange(m.edited).
			// The field takes Enter and its editing keys, such as
			// Mod+Backspace, before any shortcut; it leaves those the keymap
			// does not take.
			OnTextKey(func(k ui.TextKey) bool { return m.press(k.Mods, k.Key, m.repeat) })
		m.input.AutoFocus().Label("Search").Style(s.Grow(1), s.FontSize(22))
	})
}

var (
	tabStyle  = s.Of(s.Padding(4, 12), s.Radius(999))
	tabChosen = s.Of(s.Background(p.Selected), s.Hover(s.Background(p.Selected)))
	tabHover  = s.Hover(s.Background(p.Hover))
)

func (m *Model) tabBar() {
	m.dragArea(ui.Row(), s.Padding(4, 16, 12, 16), s.Gap(4), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.Rule)).Children(func() {
		ui.Row().Role(ui.RoleTabList).Label("Categories").Style(s.Gap(4), s.Grow(1)).Children(func() {
			ui.For(m.tabs, func(tab core.Category) core.Category { return tab }, func(tab core.Category) {
				chosen := func() bool { return m.category.Get() == tab }
				m.barButton(ui.ButtonBase()).Role(ui.RoleTab).Label(categoryLabels[tab]).AccessSelected(chosen).OnClick(func() {
					m.setCategory(tab)
					m.focusSearch()
				}).Style(tabStyle, tabHover, s.When(chosen, tabChosen)).Children(func() {
					ui.Text(categoryLabels[tab]).Style(s.TextColor(p.Muted), s.When(chosen, s.TextColor(p.SelectedInk), s.FontWeight(600)))
				})
			})
		})
		ui.Show(func() bool { return len(m.tabs()) > 1 }, func() {
			ui.Row().Style(s.Gap(4), s.Align(s.Center)).Children(func() {
				keyCaps("Tab")
				ui.Text("next").Style(hintText)
			})
		})
	})
}

// dragArea makes the empty parts of a bar move the panel, which has no
// title bar; its buttons still take their clicks. The focus stays in the
// search field, so typing goes on after the move. A double press does
// nothing: on a title bar it would maximize, and the panel is not that
// kind of window.
func (m *Model) dragArea(bar ui.Element, look ...s.Attr) ui.Element {
	return bar.DragWindow().OnWindowDoubleClick(func() {}).ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown && ev.Button == 0 && ev.Clicks < 2 {
			m.dragPending = true
			m.backend.DragStarted()
		}
	}).Style(look...)
}

// barButton is a control inside a drag area: a press on it is its click,
// not a drag. The area hears the press first, so the control takes back
// what the area told the app.
func (m *Model) barButton(control ui.Element) ui.Element {
	return control.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown {
			m.endDrag()
		}
	})
}

// notice is what went wrong. A startup warning has a Dismiss button; an
// action's failure goes with the next edit.
type notice struct {
	text      string
	dismisses bool
}

func (m *Model) noticeBar() {
	ui.DynamicOn(func() notice {
		if text := m.notice.Get(); text != "" {
			return notice{text, false}
		}
		return notice{m.warning(), true}
	}, func(n notice) {
		if n.text == "" {
			return
		}
		ui.Row().Role(ui.RoleAlert).Style(s.Padding(8, 24), s.Gap(8), s.Align(s.Center), s.Background(p.Notice)).Children(func() {
			ui.Icon(glyphs["warning"]).Style(s.FontSize(16))
			ui.Text(n.text).Style(s.FontSize(12), s.Grow(1))
			if n.dismisses {
				footerButton("Dismiss", "esc").OnClick(func() {
					m.dismissWarning()
					m.focusInput()
				})
			}
		})
	})
}

type pane uint8

const (
	noPane pane = iota
	widgetsPane
	jsonPane
	detailsOfResult
)

// pane is what shows beside the results: the widget pane on an empty All
// search, or the full JSON view over it, or else the selected result's
// details.
func (m *Model) pane() pane {
	switch {
	case m.showsJSON():
		return jsonPane
	case m.showsWidgets():
		return widgetsPane
	case m.showsDetails():
		return detailsOfResult
	}
	return noPane
}

func (m *Model) body() {
	ui.Watch(m.wantedDetails, func(want, _ wantedDetails) { m.loadDetails(want) })
	// The Solid app split the body 11 to 9 between the results and the pane.
	ui.Row().Style(s.Grow(1), s.Height(0), s.Align(s.Stretch)).Children(func() {
		ui.Column().Style(s.Grow(11), s.Basis(0)).Children(m.resultsView)
		ui.DynamicOn(m.pane, func(shows pane) {
			switch shows {
			case widgetsPane:
				m.widgetPane()
			case jsonPane:
				part(m.card, m.jsonView)
			case detailsOfResult:
				m.detailsPane()
			}
		})
	})
}

// resultsState is what the results area shows: the list, or why it is
// empty.
type resultsState struct {
	list, clipboardOff, typed bool
	category                  core.Category
}

func (m *Model) resultsState() resultsState {
	switch {
	case m.clipboardOff():
		return resultsState{clipboardOff: true}
	case len(m.rows()) > 0:
		return resultsState{list: true}
	case strings.TrimSpace(m.query.Get()) != "":
		return resultsState{typed: true}
	}
	return resultsState{category: m.category.Get()}
}

func (m *Model) resultsView() {
	ui.DynamicOn(m.resultsState, func(state resultsState) {
		switch {
		case state.list:
			m.list = ui.List(m.rows, func(r core.Result) core.ID { return r.ID }, m.row).
				Label("Results").Role(ui.RoleListBox).RowStyle(bareRow).KeepFocus().Style(s.Grow(1), s.Padding(8))
		case state.clipboardOff:
			empty("Clipboard history is off", func() {
				muted("TinyDash saves text you copy, on this computer only. Passwords are skipped.")
				ui.PrimaryButton("Turn On Clipboard History").OnClick(m.enableClipboard).Style(s.AlignSelf(s.Stretch))
				alert(m.enableError.Get)
			})
		default:
			m.emptyResults(state)
		}
	})
}

// bareRow takes away the look mygo gives the rows of a list.
var bareRow = s.Of(s.Padding(0), s.Background(s.Transparent))

// emptyResults says what an empty list means, by tab, before and after
// typing.
func (m *Model) emptyResults(state resultsState) {
	switch {
	case state.typed:
		empty("No results", func() {
			muted(func() string { return "Nothing matches “" + strings.TrimSpace(m.query.Get()) + "”." })
		})
	case state.category == core.CategoryClipboard:
		empty("Nothing copied yet", func() { muted("Text you copy appears here, newest first.") })
	case state.category == core.CategorySnippets:
		empty("No snippets yet", func() {
			muted("Save text you type often, or links you open with a keyword.")
			ui.PrimaryButton("Add in Settings").OnClick(m.openSettings)
		})
	case state.category == core.CategoryFiles:
		empty("Search your files", func() {
			muted("Type part of a file or folder name. Choose the folders in Settings.")
		})
	default:
		empty("What do you need?", func() {
			for _, tip := range []string{
				"Type an app, file, snippet, or emoji name",
				"Calculate 12 * 8, 5 ft to cm, 100 usd to eur; = lists past results",
				"Ask time in tokyo or next friday + 2 weeks",
				"Generate password, or search the web with g rust",
				"? lists every keyword; ↑ brings back a past search",
			} {
				muted("• " + tip)
			}
		})
	}
}

func empty(title string, children func()) {
	ui.Column().Style(s.Grow(1), s.Padding(24), s.Gap(12), s.Justify(s.Center)).Children(func() {
		ui.Text(title).Role(ui.RoleHeading).Style(s.Font(kit.DisplayFont), s.FontSize(24), s.TextColor(p.Ink))
		children()
	})
}

func muted[V ui.StringValue](text V) ui.Element { return ui.Text(text).Style(s.TextColor(p.Muted)) }

// selectedInk is the text of a row that chosen says is selected.
func selectedInk(chosen func() bool) s.Attr {
	return s.Of(s.TextColor(p.Ink), s.When(chosen, s.TextColor(p.SelectedInk), s.FontWeight(600)))
}

var (
	rowStyle  = s.Of(s.Height(52), s.Padding(0, 12), s.Gap(12), s.Align(s.Center), s.Radius(10))
	rowChosen = s.Of(s.Background(p.Selected), s.BorderWidth(1), s.BorderColor(p.Edge))
)

// row shows a result: its icon, title, subtitle, and on the right a pin,
// its kind while selected, and the key that runs it.
func (m *Model) row(r core.Result, lr ui.ListRow) {
	chosen := func() bool { return lr.Index() == m.selected.Get() }
	lr.Element().Label(r.Title).AccessSelected(chosen)
	row := ui.Row().KeepFocus()
	m.onPointed(row, func() { m.selected.Set(lr.Index()) })
	// A click runs the row the user sees; a right-click opens its actions.
	row.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && opensMenu(ev.Button, ev.Mods) {
			m.selected.Set(lr.Index())
			m.openMenu()
		}
	}).OnClick(func() {
		if opensMenu(0, ui.Current().Modifiers()) {
			return
		}
		m.selected.Set(lr.Index())
		m.runRow(lr.Index(), 0)
		m.focusInput()
	}).Style(rowStyle, s.When(chosen, rowChosen)).Children(func() {
		m.icon(r, 32)
		ui.Column().Style(s.Grow(1), s.Gap(1)).Children(func() {
			ui.Text(r.Title).Style(s.SingleLine(true), selectedInk(chosen))
			if r.Subtitle != "" {
				ui.Text(r.Subtitle).Style(hintText, s.SingleLine(true))
			}
		})
		ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
			if r.Pinned {
				ui.Icon(glyphs["pin"]).Label("Pinned").Style(s.FontSize(13), s.TextColor(p.Muted))
			}
			ui.Show(chosen, func() { ui.Text(kinds[r.Kind].label).Style(hintText) })
			ui.Show(func() bool { return lr.Index() < 9 }, func() { rowKeyCaps(lr) })
		})
	})
}

// opensMenu reports whether a press opens a context menu, as the desktop
// has it: the secondary button, or Control and a click on macOS.
func opensMenu(button int, mods ui.Modifiers) bool {
	return button == 1 || mac && button == 0 && mods&ui.Ctrl != 0
}

// icon is a file's system icon, an emoji, a color swatch, or a glyph, in a
// square of size: 32 on a row, 56 in the details.
func (m *Model) icon(r core.Result, size float32) {
	ui.Row().Style(s.Width(size), s.Height(size), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
		if r.Icon.File == "" {
			drawnIcon(r, size/32)
			return
		}
		// The app loads the icon in the background, and keeps the newest
		// ones only: an icon that came stays here.
		var icon *ui.Bitmap
		file := ui.NewMemo(func() *ui.Bitmap {
			if icon == nil {
				m.icons.Get()
				icon = m.backend.FileIcon(r.Icon.File)
			}
			return icon
		})
		ui.DynamicOn(file.Get, func(icon *ui.Bitmap) {
			if icon != nil {
				ui.Image(icon).Style(s.Width(size), s.Height(size))
			} else {
				drawnIcon(r, size/32)
			}
		})
	})
}

func drawnIcon(r core.Result, scale float32) {
	switch {
	case r.Icon.Emoji != "":
		ui.Text(r.Icon.Emoji).Style(s.FontSize(26 * scale))
	case r.Icon.Color != "":
		ui.Box().Style(s.Width(24*scale), s.Height(24*scale), s.Radius(6*scale), s.Background(s.Hex(r.Icon.Color)), s.BorderWidth(1), s.BorderColor(p.Border))
	default:
		name := string(r.Icon.Symbol)
		if glyphs[name] == nil {
			name = kinds[r.Kind].glyph
		}
		if svg := glyphs[name]; svg != nil {
			ui.Icon(svg).Style(s.FontSize(19*scale), s.TextColor(p.Muted))
		}
	}
}

// footer shows what Enter runs and the Actions button, which it returns:
// the menu opens above it.
func (m *Model) footer() (actions ui.Element) {
	m.dragArea(ui.Row(), s.Height(40), s.Padding(0, 16), s.Gap(12), s.Align(s.Center), s.BorderWidth(1, 0, 0, 0), s.BorderColor(p.Rule)).Children(func() {
		main := func() string {
			if r, ok := m.selectedRow(); ok && len(r.Actions) > 0 {
				return r.Actions[0].Label
			}
			return ""
		}
		ui.Show(func() bool { return main() != "" }, func() {
			ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
				ui.Text(main).Style(s.FontSize(12), s.TextColor(p.Ink))
				keyCaps("↩")
			})
		})
		ui.Spacer()
		ui.Show(m.canClearHistory, func() {
			m.barButton(footerButton("Clear History…")).OnClick(func() {
				m.menu.Set(nil)
				m.start(clearHistory, "", "")
			})
		})
		actions = m.barButton(footerButton("Actions", modKey, "K")).OnClick(func() {
			if m.menu.Peek() != nil {
				m.closeMenu()
			} else {
				m.openMenu()
			}
		})
	})
	return actions
}

func footerButton(label string, keys ...string) ui.Element {
	return ui.ButtonBase().Label(label).Style(s.Padding(4, 8), s.Radius(6), s.Gap(8), s.Hover(s.Background(p.Hover))).Children(func() {
		ui.Text(label).Style(hintText, s.FontWeight(600))
		if keys != nil {
			keyCaps(keys...)
		}
	})
}

var keyCap = s.Of(s.FontSize(11), s.Padding(0, 5), s.Radius(4), s.BorderWidth(1), s.BorderColor(p.Border), s.TextColor(p.Muted))

// keyCaps shows the keys of a shortcut, such as ⌘ K.
func keyCaps(keys ...string) {
	ui.Row().Style(s.Gap(3)).Children(func() {
		for _, k := range keys {
			ui.Text(k).Style(keyCap)
		}
	})
}

// rowKeyCaps shows the keys that run a row, whose digit follows its place.
func rowKeyCaps(lr ui.ListRow) {
	ui.Row().Style(s.Gap(3)).Children(func() {
		ui.Text(modKey).Style(keyCap)
		ui.Text(func() string { return strconv.Itoa(lr.Index() + 1) }).Style(keyCap)
	})
}
