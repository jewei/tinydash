package kit

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
)

// Ports acceleratorFromEvent and displayKeys of src/lib/keys.ts.
func TestAccelerator(t *testing.T) {
	for _, c := range []struct {
		name  string
		ev    ui.KeyEvent
		onMac bool
		want  string
	}{
		{"modifiers in Tauri's order", ui.KeyEvent{Key: ui.KeyK, Mods: ui.Super | ui.Shift | ui.Alt | ui.Ctrl}, false, "Control+Alt+Shift+Super+K"},
		{"a digit", ui.KeyEvent{Key: ui.Key7, Mods: ui.Ctrl}, false, "Control+7"},
		{"a letter needs a strong modifier", ui.KeyEvent{Key: ui.KeyK, Mods: ui.Shift}, false, ""},
		{"Enter alone is no hotkey", ui.KeyEvent{Key: ui.KeyEnter}, false, ""},
		{"a function key alone", ui.KeyEvent{Key: ui.KeyF5}, false, "F5"},
		{"F13 by position", ui.KeyEvent{Code: ui.CodeF13}, true, "F13"},
		{"F24 off macOS", ui.KeyEvent{Code: ui.CodeF24}, false, "F24"},
		{"no F21 on macOS", ui.KeyEvent{Code: ui.CodeF21}, true, ""},
		{"Shift+Space", ui.KeyEvent{Key: ui.KeySpace, Mods: ui.Shift}, false, "Shift+Space"},
		{"an arrow", ui.KeyEvent{Key: ui.KeyUp, Mods: ui.Alt}, false, "Alt+Up"},
		{"a lone modifier", ui.KeyEvent{Code: ui.CodeShiftLeft, Mods: ui.Shift}, true, ""},
		// macOS registers keys by position: AZERTY's A key is Q on a US keyboard.
		{"macOS reads the position", ui.KeyEvent{Key: ui.KeyA, Physical: ui.KeyQ, Mods: ui.Super}, true, "Super+Q"},
		{"elsewhere the layout's letter", ui.KeyEvent{Key: ui.KeyA, Physical: ui.KeyQ, Mods: ui.Ctrl}, false, "Control+A"},
		{"Cyrillic: the letter's position", ui.KeyEvent{Physical: ui.KeyS, Mods: ui.Ctrl}, true, "Control+S"},
		{"signs by position on macOS", ui.KeyEvent{Key: ui.KeySlash, Physical: ui.KeySlash, Mods: ui.Ctrl}, true, "Control+Slash"},
		{"no signs elsewhere", ui.KeyEvent{Key: ui.KeySlash, Mods: ui.Ctrl}, false, ""},
		// Windows AltGr comes as Control+Alt and types no Key.
		{"AltGr+7 types {", ui.KeyEvent{Code: ui.CodeDigit7, Mods: ui.Ctrl | ui.Alt}, false, ""},
		{"a numpad digit", ui.KeyEvent{Key: ui.Key5, Code: ui.CodeNumpad5, Mods: ui.Ctrl}, false, "Control+Numpad5"},
		{"a numpad digit with Num Lock off", ui.KeyEvent{Key: ui.KeyEnd, Code: ui.CodeNumpad1, Mods: ui.Ctrl}, false, ""},
		{"numpad Enter registers as another key off macOS", ui.KeyEvent{Key: ui.KeyEnter, Code: ui.CodeNumpadEnter, Mods: ui.Ctrl}, false, ""},
		{"numpad Enter on macOS", ui.KeyEvent{Key: ui.KeyEnter, Code: ui.CodeNumpadEnter, Mods: ui.Super}, true, "Super+NumpadEnter"},
		{"Scroll Lock off macOS", ui.KeyEvent{Code: ui.CodeScrollLock, Mods: ui.Ctrl}, false, "Control+ScrollLock"},
		{"no Scroll Lock on macOS", ui.KeyEvent{Code: ui.CodeScrollLock, Mods: ui.Super}, true, ""},
	} {
		if got := Accelerator(c.ev, c.onMac); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

func TestDisplayKeys(t *testing.T) {
	for _, c := range []struct {
		accelerator string
		onMac       bool
		superKey    string
		want        []string
	}{
		{"Control+Shift+Space", true, "Super", []string{"⌃", "⇧", "Space"}},
		{"Control+Shift+Space", false, "Super", []string{"Ctrl", "Shift", "Space"}},
		{"Super+Alt+K", true, "Super", []string{"⌘", "⌥", "K"}},
		{"Super+Alt+K", false, "Win", []string{"Win", "Alt", "K"}},
		{"CommandOrControl+Up", false, "Super", []string{"Ctrl", "↑"}},
		{"", true, "Super", nil},
	} {
		if got := DisplayKeys(c.accelerator, c.onMac, c.superKey); !slices.Equal(got, c.want) {
			t.Errorf("%q mac %v: %q, want %q", c.accelerator, c.onMac, got, c.want)
		}
	}
}

func TestRecordsTheLauncherShortcutAsSettingsStoreIt(t *testing.T) {
	for _, c := range []struct {
		ev    ui.KeyEvent
		onMac bool
		want  string
	}{
		{ui.KeyEvent{Key: ui.KeySpace, Mods: ui.Alt}, false, "Alt+Space"},
		{ui.KeyEvent{Key: ui.KeySpace, Mods: ui.Shift}, false, "Shift+Space"},
		{ui.KeyEvent{Key: ui.KeyK, Mods: ui.Shift}, false, ""},
		{ui.KeyEvent{Key: ui.KeyA, Physical: ui.KeyQ, Mods: ui.Super}, true, "Super+Q"},
	} {
		if got := Accelerator(c.ev, c.onMac); got != c.want {
			t.Errorf("%+v: %q, want %q", c.ev, got, c.want)
		}
	}
}
