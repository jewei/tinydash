package launcher

import (
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jewei/tinydash/internal/ui/kit"
)

// The menu and the dialogs are drawn inside the panel, not as windows or
// native menus: the panel never becomes the key window, and a window or
// menu of its own would take the keyboard from it.

// top is what covers the launcher and takes the keyboard: a dialog, else
// the menu, else nil.
func (m *Model) top() any {
	if cf := m.confirm.Get(); cf != nil {
		return cf
	}
	if d := m.alias.Get(); d != nil {
		return d
	}
	if d := m.hotkey.Get(); d != nil {
		return d
	}
	if mn := m.menu.Get(); mn != nil {
		return mn
	}
	return nil
}

// overlays shows what is on top. actions is the button that opens the menu.
func (m *Model) overlays(actions ui.Element) {
	ui.DynamicOn(m.top, func(top any) {
		switch top := top.(type) {
		case *confirmation:
			m.confirmView(top)
		case *aliasDialog:
			m.aliasView(top)
		case *hotkeyDialog:
			m.hotkeyView(top)
		case *menu:
			m.menuView(top, actions)
		}
	})
}

var floating = s.Of(s.BorderWidth(1), s.BorderColor(p.Border), s.Radius(10), s.Background(p.Paper), s.Shadow(s.BoxShadow{Y: 12, Blur: 40, Color: p.Shadow}))

var (
	menuStyle   = s.Of(floating, s.Width(320), s.MaxHeight(320), s.Overflow(s.Clip))
	menuRow     = s.Of(s.Padding(6, 8), s.Radius(6), s.Gap(8), s.Align(s.Center))
	dialogBack  = s.Of(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0), s.Background(p.Backdrop), s.Justify(s.Center), s.Align(s.Center))
	dialogBox   = s.Of(floating, s.Width(360), s.Padding(24), s.Gap(16))
	buttonRow   = s.Of(s.Gap(8), s.Justify(s.End))
	recorderBox = s.Of(s.MinWidth(140), s.Height(32), s.Padding(0, 12), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.Border), s.Background(p.Field), s.Justify(s.Center), s.Align(s.Center))
	alertText   = s.TextColor(p.Danger)
	hintText    = s.Of(s.FontSize(12), s.TextColor(p.Muted))
)

// menuView is the actions menu above the footer. It takes no backdrop, so
// a press on a tab closes it and goes on to the tab. The Actions button is
// not outside it, so a press there toggles it.
func (m *Model) menuView(mn *menu, actions ui.Element) {
	ui.AttachTo(actions, ui.Placement{Side: ui.SideTop, Align: s.End, Offset: menuGap}, func(ui.Element) {
		ui.Column().Role(ui.RoleDialog).Label("Actions").ObserveInput(m.observe).OnPressOutside(m.closeMenu).Style(menuStyle).Children(func() {
			ui.TextInputBase(mn.filter).Placeholder("Search actions").
				OnTextKey(func(k ui.TextKey) bool { return m.menuKey(mn, k) }).
				OnChange(func() { mn.active.Set(0) }).AutoFocus().Label("Search actions").Style(s.Padding(12), s.NoShrink(true))
			ui.Divider()
			ui.ScrollView().Role(ui.RoleListBox).Label("Actions").Style(s.Padding(4)).Children(func() {
				ui.For(mn.visible, func(item *menuItem) *menuItem { return item }, func(item *menuItem) { m.menuRow(mn, item) })
			})
			ui.Show(func() bool { return len(mn.visible.Get()) == 0 }, func() {
				ui.Text("No matching actions").Role(ui.RoleStatus).Style(s.Padding(0, 12, 8, 12), s.TextColor(p.Muted))
			})
		})
	})
}

// menuGap is the room between the Actions button and the menu.
const menuGap = 17

func (m *Model) menuRow(mn *menu, item *menuItem) {
	chosen := func() bool { return mn.activeItem() == item }
	row := ui.Row().Role(ui.RoleOption).Label(item.label).AccessSelected(chosen)
	ui.Watch(chosen, func(now, _ bool) {
		if now {
			row.ScrollIntoView(ui.ScrollIntoViewOptions{NearestContainer: true})
		}
	})
	// As in a native menu, the item under the pointer is the active one.
	m.onPointed(row, func() {
		for i, it := range mn.visible.Peek() {
			if it == item {
				mn.active.Set(i)
			}
		}
	})
	row.KeepFocus().OnClick(func() { m.chooseMenu(item) }).
		Style(menuRow, s.When(chosen, s.Background(p.Selected))).Children(func() {
		ui.Text(item.label).Style(s.Grow(1), s.SingleLine(true), selectedInk(chosen))
		if item.keys != nil {
			keyCaps(item.keys...)
		}
	})
}

// menuKey takes the menu's keys in its filter. A held Mod+K opened the
// menu; its repeats must not close it again.
func (m *Model) menuKey(mn *menu, k ui.TextKey) bool {
	switch {
	case k.Mods == 0 && k.Key == ui.KeyDown:
		mn.move(1)
	case k.Mods == 0 && k.Key == ui.KeyUp:
		mn.move(-1)
	case k.Mods == 0 && k.Key == ui.KeyEnter:
		if !m.repeat {
			m.chooseMenu(mn.activeItem())
		}
	case k.Mods == 0 && k.Key == ui.KeyEscape, k.Mods == ui.Cmd && k.Key == ui.KeyK:
		if !m.repeat {
			m.closeMenu()
		}
	case k.Key == ui.KeyTab:
		// The filter is the only control: Tab must not leave an open menu.
	default:
		return false
	}
	return true
}

// dialog draws a modal panel over the dimmed launcher. A press outside
// dismisses it; Escape acts as the model's escape does, once while held.
func (m *Model) dialog(role ui.AccessRole, label string, dismiss func(), children func()) {
	c := ui.Current()
	ui.Overlay(func() {
		ui.Column().Modal().OverlayShortcut(0, ui.KeyEscape, func() {
			if !c.ShortcutRepeated() {
				m.escape()
			}
		}).Style(dialogBack).Children(func() {
			ui.Column().Role(role).Label(label).ObserveInput(m.observe).OnPressOutside(dismiss).Style(dialogBox).Children(children)
		})
	})
}

// button runs fn on a click or a new press of Enter or Space: a held Enter
// opened the dialog, and its repeats must not answer it.
func (m *Model) button(b ui.Element, disabled func() bool, fn func()) {
	b.Disabled(disabled).OnClick(func() {
		if !m.repeat {
			fn()
		}
	})
}

func never() bool { return false }

func (m *Model) confirmView(cf *confirmation) {
	m.dialog(ui.RoleAlertDialog, "Confirm", m.cancelConfirm, func() {
		ui.Text(cf.action.Confirm)
		ui.Row().Style(buttonRow).Children(func() {
			// Cancel comes first, so it has the focus and Enter is safe.
			m.button(ui.Button("Cancel").AutoFocus(), never, m.cancelConfirm)
			m.button(ui.Button(cf.action.Label).Style(s.Background(p.Danger), s.TextColor(p.DangerInk), s.Hover(s.Background(p.Danger))), never, m.confirmPending)
		})
	})
}

func (m *Model) aliasView(d *aliasDialog) {
	label := "Alias for " + d.title
	m.dialog(ui.RoleDialog, label, m.cancelAlias, func() {
		ui.Text(label)
		m.aliasField = ui.TextInput(&d.text).OnTextKey(func(k ui.TextKey) bool {
			if k.Key != ui.KeyEnter || k.Mods != 0 {
				return false
			}
			if !m.repeat {
				m.saveAlias()
			}
			return true
		})
		m.aliasField.AutoFocus().Label(label)
		alert(d.err.Get)
		ui.Text("One word. Typing it puts this result first. Leave it empty to remove the alias.").Style(hintText)
		ui.Row().Style(buttonRow).Children(func() {
			m.button(ui.Button("Cancel"), d.saving.Get, m.cancelAlias)
			m.button(ui.PrimaryButton("Save Alias"), d.saving.Get, m.saveAlias)
		})
	})
}

// alert shows a failure while there is one.
func alert(text func() string) {
	ui.DynamicOn(text, func(text string) {
		if text != "" {
			ui.Text(text).Role(ui.RoleAlert).Style(alertText)
		}
	})
}

func (m *Model) hotkeyView(d *hotkeyDialog) {
	label := "Hotkey for " + d.title
	m.dialog(ui.RoleDialog, label, m.closeHotkey, func() {
		ui.Text(label)
		m.recorder(d, label)
		alert(d.rec.Err)
		ui.Text("Press keys with a modifier, such as Control or Alt, or a function key. They run this result from any app. Escape stops recording.").Style(hintText)
		ui.Row().Style(buttonRow).Children(func() {
			if d.shortcut != "" {
				m.button(ui.Button("Remove Hotkey"), m.savingHotkey.Get, func() { m.saveHotkey("") })
			}
			m.button(ui.Button("Close"), m.savingHotkey.Get, m.closeHotkey)
		})
	})
}

// recorder takes every key while it records, so no key reaches the
// launcher or the dialog's buttons; Escape, or leaving it, as for another
// app, stops it. A click or a new press of Enter or Space starts it again.
func (m *Model) recorder(d *hotkeyDialog, label string) {
	ui.Row().Focusable().AutoFocus().Role(ui.RoleButton).Label(func() string {
		switch {
		case d.rec.On():
			return label + ": press the new keys, or Escape to cancel"
		case d.shortcut != "":
			return label + ": " + strings.Join(kit.DisplayKeys(d.shortcut, mac, kit.SuperName), " ")
		}
		return label + ": None"
	}).OnKey(func(ev ui.KeyEvent) bool {
		switch {
		case d.rec.On() && ev.Key == ui.KeyEscape:
			m.stopRecording("")
		case d.rec.On():
			if keys := kit.Accelerator(ev, mac); keys != "" {
				m.stopRecording(keys)
			}
		case ev.Key == ui.KeyEnter || ev.Key == ui.KeySpace:
			if !ev.Repeat {
				m.startRecording()
			}
		default:
			return false
		}
		return true
	}).OnClick(func() {
		if d.rec.On() {
			m.stopRecording("")
		} else {
			m.startRecording()
		}
	}).OnFocusLeave(func() { m.stopRecording("") }).
		Style(recorderBox, s.When(d.rec.On, s.BorderColor(p.Accent))).Children(func() {
		ui.Show(d.rec.On, func() {
			ui.Text("Press keys…").Style(s.TextColor(p.Ink))
		}, func() {
			if d.shortcut != "" {
				keyCaps(kit.DisplayKeys(d.shortcut, mac, kit.SuperName)...)
			} else {
				ui.Text("None").Style(s.TextColor(p.Muted))
			}
		})
	})
}
