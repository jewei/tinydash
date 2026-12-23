package settings

import (
	"slices"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jewei/tinydash/internal/core"
	"github.com/jewei/tinydash/internal/engine"
	"github.com/jewei/tinydash/internal/settings"
	"github.com/jewei/tinydash/internal/ui/kit"
)

var categoryLabels = map[core.Category]string{
	core.CategoryAll: "All", core.CategoryApps: "Apps", core.CategoryFiles: "Files",
	core.CategoryClipboard: "Clipboard", core.CategorySnippets: "Snippets",
	core.CategoryEmoji: "Emoji", core.CategorySystem: "System",
}

type option[T any] struct {
	value T
	label string
}

var themes = []option[settings.Theme]{{settings.ThemeSystem, "Match System"}, {settings.ThemeLight, "Light"}, {settings.ThemeDark, "Dark"}}

var engines = []option[settings.SearchEngine]{{"google", "Google"}, {"duckDuckGo", "DuckDuckGo"}, {"bing", "Bing"}, {"brave", "Brave"}}

var skinTones = []option[uint8]{
	{0, "👋 Default"}, {1, "👋🏻 Light"}, {2, "👋🏼 Medium-light"},
	{3, "👋🏽 Medium"}, {4, "👋🏾 Medium-dark"}, {5, "👋🏿 Dark"},
}

var units = []option[settings.TemperatureUnit]{{settings.Celsius, "Celsius (°C)"}, {settings.Fahrenheit, "Fahrenheit (°F)"}}

var languages = []option[settings.EmojiLanguage]{{"zh", "Chinese (Simplified)"}, {"ms", "Malay"}, {"es", "Spanish"}}

// The limits match those that settings.Normalize and the clocks widget
// apply.
const (
	folderLimit = 50
	cityLimit   = 3
)

// p is the palette the views draw with; the window's theme picks from its
// pairs.
var p = kit.Colors

// View builds the window's content: give it to the window as
// ui.View(m.View).
func (m *Model) View() {
	kit.Themed(func() settings.Theme { return m.values().Theme })
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch), s.Background(p.Paper)).Children(func() {
		m.sidebar()
		ui.DynamicOn(m.section.Get, func(open section) {
			ui.ScrollView().Style(s.Grow(1), s.Padding(24, 32), s.Gap(12)).Children(func() {
				ui.Text(string(open)).Role(ui.RoleHeading).Style(s.Font(kit.DisplayFont), s.FontSize(24), s.TextColor(p.Ink))
				alert(m.err.Get)
				switch open {
				case general:
					m.general()
				case widgets:
					m.widgets()
				case clipboard:
					m.clipboard()
				case search:
					m.search()
				case snippets:
					m.libraryView(m.editors[false])
				case quicklinks:
					m.libraryView(m.editors[true])
				case about:
					aboutView(m.backend.About())
				}
			})
		})
	})
	ui.AlertDialog(&m.confirmClear, "Clear clipboard history?", "This deletes every entry except pinned ones.",
		ui.AlertButton{Label: "Cancel"},
		ui.AlertButton{Label: "Clear History", Destructive: true, OnClick: m.clearHistory})
}

var (
	hintText   = s.Of(s.FontSize(12), s.TextColor(p.Muted))
	inkText    = s.TextColor(p.Ink)
	dangerText = s.TextColor(p.Danger)
	listRow    = s.Of(s.Gap(8), s.Padding(4, 0), s.Align(s.Center))
	tabRow     = s.Of(s.Gap(8), s.Padding(6, 0), s.Align(s.Center))
	ruled      = s.Of(s.Padding(8, 0), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.Rule))
	fieldWidth = s.Width(200)
)

func (m *Model) sidebar() {
	ui.Column().Role(ui.RoleNavigation).Label("Settings sections").Style(s.Width(180), s.Padding(16, 8), s.Gap(2), s.Background(p.Field)).Children(func() {
		for _, sec := range sections {
			chosen := func() bool { return m.section.Get() == sec }
			sidebarButton(string(sec), chosen).OnClick(func() { m.open(sec) }).Style(s.Padding(6, 12)).Children(func() {
				ui.Text(string(sec)).Style(inkText, s.When(chosen, s.TextColor(p.SelectedInk), s.FontWeight(s.Semibold)))
			})
		}
	})
}

// sidebarButton opens what it names, and is the current page while chosen.
func sidebarButton(name string, chosen func() bool) ui.Element {
	b := ui.ButtonBase().Label(name).Style(s.Radius(6), s.Justify(s.Start), s.Hover(s.Background(p.Hover)), s.When(chosen, s.Background(p.Selected), s.Hover(s.Background(p.Selected))))
	ui.Effect(func() {
		if chosen() {
			b.Current(ui.CurrentPage)
		} else {
			b.Current(ui.CurrentNone)
		}
	})
	return b
}

// alert shows a failure while there is one.
func alert(text func() string) {
	ui.DynamicOn(text, func(text string) {
		if text != "" {
			ui.Text(text).Role(ui.RoleAlert).Style(dangerText)
		}
	})
}

func (m *Model) general() {
	row("Launcher shortcut", "Shows or hides TinyDash from any app.", func() { m.recorderView() })
	alert(m.rec.Err)
	m.choice("Appearance", "", themes, func(st *settings.Settings) *settings.Theme { return &st.Theme })
	m.toggle("Hide when another app is focused", "", func(st *settings.Settings) *bool { return &st.HideOnBlur })
	m.toggle("Open at login", "Starts hidden, ready for the shortcut.", func(st *settings.Settings) *bool { return &st.LaunchAtLogin })
	m.toggle(trayName, "", func(st *settings.Settings) *bool { return &st.ShowTrayIcon })
	centered := func() bool { return m.values().LauncherPosition == nil }
	row("Launcher position", func() string {
		if centered() {
			return "Opens in the center of the screen."
		}
		return "Opens where you last dragged it."
	}, func() {
		// AccessDisabled, not Disabled: a disabled button would drop the
		// keyboard focus.
		ui.Button("Center").AccessDisabled(centered).OnClick(func() {
			if !centered() {
				m.save(func(st *settings.Settings) { st.LauncherPosition = nil }, nil)
			}
		})
	})

	heading("Tabs")
	intro("Choose which tabs show after All, and in what order. Turn off “in All” to keep a tab's results out of All, such as emoji; its tab still finds them. A tab is never both hidden and out of All: turning one off turns the other on.")
	m.tabsView()
}

func (m *Model) widgets() {
	intro("Widgets show next to the results of an empty All search.")
	m.toggle("Clocks", "Local time and up to three cities.", func(st *settings.Settings) *bool { return &st.ShowClocks })
	if m.mac {
		m.toggle("Up Next", "Shows the rest of today's events and the reminders due today. macOS asks for access to Calendars and Reminders when you turn this on.",
			func(st *settings.Settings) *bool { return &st.ShowUpNext })
	}
	m.toggle("Disk space", "Free space on the disk of your home folder.", func(st *settings.Settings) *bool { return &st.ShowDiskSpace })
	m.toggle("Weather", "Current weather for one city from Open-Meteo, which receives the city name and its location.",
		func(st *settings.Settings) *bool { return &st.ShowWeather })
	m.toggle("Clipboard cards", "When you copy a color, a Unix time, or JSON, a card shows it decoded. The text is read when widgets show, never saved. macOS may ask you to let TinyDash paste.",
		func(st *settings.Settings) *bool { return &st.ShowClipboardCards })
	m.toggle("Notepad", "One scratch note, saved on this computer.", func(st *settings.Settings) *bool { return &st.ShowNotepad })
	m.toggle("Focus timer", "Focus sessions with breaks. A notification says when each one ends.", func(st *settings.Settings) *bool { return &st.ShowFocusTimer })
	heading("Clock cities")
	m.listView(&m.cities, "City to add", "Tokyo, London, or Europe/Paris", cityLimit, true,
		func(st *settings.Settings) *[]string { return &st.ClockCities })
	heading("Weather")
	m.text(&m.weatherCity, "City", "Weather city", "Singapore", settings.MaxWeatherCityChars, func(st *settings.Settings) *string { return &st.WeatherCity })
	m.choice("Temperature", "", units, func(st *settings.Settings) *settings.TemperatureUnit { return &st.TemperatureUnit })
	heading("Focus timer")
	m.number("Focus minutes", "Minutes in each focus session.", settings.FocusMinutesMax, func(st *settings.Settings) *uint16 { return &st.FocusMinutes })
	m.number("Short break minutes", "Minutes after each session.", settings.BreakMinutesMax, func(st *settings.Settings) *uint16 { return &st.ShortBreakMinutes })
	m.number("Long break minutes", "Minutes after the last session of a cycle.", settings.BreakMinutesMax, func(st *settings.Settings) *uint16 { return &st.LongBreakMinutes })
	m.number("Sessions before a long break", "", settings.SessionsMax, func(st *settings.Settings) *uint8 { return &st.SessionsBeforeLongBreak })
}

func (m *Model) clipboard() {
	m.toggle("Save clipboard history", "Kept on this computer, unencrypted. Copies marked secret, such as passwords, are skipped.",
		func(st *settings.Settings) *bool { return &st.ClipboardHistoryEnabled })
	m.number("Entries to keep", "Pinned entries do not count.", settings.ClipboardLimitMax, func(st *settings.Settings) *uint32 { return &st.ClipboardHistoryLimit })
	if m.richClipboard {
		m.toggle("Save images", "Up to 32 images, not counting pins. Large images are skipped.",
			func(st *settings.Settings) *bool { return &st.ClipboardCaptureImages })
		m.toggle("Save copied files", "Saves references to files, not their contents.",
			func(st *settings.Settings) *bool { return &st.ClipboardCaptureFiles })
	}
	row("Clear history", "Deletes every entry except pinned ones.", func() {
		ui.Button("Clear History…").OnClick(func() { m.confirmClear.Set(true) })
	})
}

func (m *Model) search() {
	m.choice("Web search", "Used for the web search at the end of All results.", engines, func(st *settings.Settings) *settings.SearchEngine { return &st.SearchEngine })
	m.toggle("Currency rates", "Off until you turn it on. Downloads the daily ECB rate table; your amounts stay on this computer. Turning it off deletes the saved rates.",
		func(st *settings.Settings) *bool { return &st.CurrencyRatesEnabled })
	m.choice("Emoji skin tone", "", skinTones, func(st *settings.Settings) *uint8 { return &st.EmojiSkinTone })

	heading("Emoji keywords")
	intro("English names and :shortcodes: always work. Add keywords in:")
	for _, language := range languages {
		m.switchRow(language.label, "", func() bool { return slices.Contains(m.values().EmojiLanguages, language.value) }, func(on bool) {
			m.save(func(st *settings.Settings) {
				list := slices.DeleteFunc(slices.Clone(st.EmojiLanguages), func(l settings.EmojiLanguage) bool { return l == language.value })
				if on {
					list = append(list, language.value)
				}
				st.EmojiLanguages = list
			}, nil)
		})
	}

	heading("Folders")
	intro("TinyDash searches the names of files and folders here. It never reads file contents. Hidden files are skipped.")
	m.listView(&m.folders, "Folder to add", "~/Projects", folderLimit, false,
		func(st *settings.Settings) *[]string { return &st.FileSearchFolders })
	heading("Skip folders named")
	m.listView(&m.skipped, "Folder name to skip", "node_modules", folderLimit, false,
		func(st *settings.Settings) *[]string { return &st.FileSearchExcludedDirs })
	if m.mac {
		m.toggle("Also search with Spotlight", "The Files tab also finds names anywhere in your home folder, from the Spotlight index, below the results from these folders. Hidden files and the folder names above are skipped.",
			func(st *settings.Settings) *bool { return &st.SpotlightFiles })
	}

	heading("Aliases")
	intro("Typing an alias puts its result first. Up to 500.")
	m.personalView(m.aliases, personalText{
		list:  "Aliases",
		empty: "None. To add one, choose Add Alias in a result's actions (" + modKeys[m.mac] + " K).",
		value: func(r engine.Listed) { ui.Text(r.Value).Style(inkText, s.FontWeight(s.Semibold)) },
		label: func(r engine.Listed) string { return "Remove the alias " + r.Value + " of " + r.Title },
	}, m.backend.RemoveAlias)

	heading("Hotkeys")
	intro("Keys that run a result from any app. Up to 50.")
	m.personalView(m.hotkeys, personalText{
		list:  "Hotkeys",
		empty: "None. To add one, choose Set Hotkey in a result's actions (" + modKeys[m.mac] + " K).",
		value: func(r engine.Listed) { keyCaps(kit.DisplayKeys(r.Value, m.mac, kit.SuperName)...) },
		label: func(r engine.Listed) string { return "Remove the hotkey of " + r.Title },
	}, m.backend.RemoveHotkey)

	heading("Hidden results")
	intro("Search leaves these out. Up to 500.")
	m.personalView(m.hidden, personalText{
		list:   "Hidden results",
		empty:  "None. To hide one, choose Hide from Results in its actions (" + modKeys[m.mac] + " K).",
		button: "Show Again",
		label:  func(r engine.Listed) string { return "Show " + r.Title + " again" },
	}, m.backend.Unhide)
}

// credits name the work of others that TinyDash ships or downloads.
var credits = []string{
	"Figtree and Caprasimo fonts, SIL Open Font License 1.1",
	"Emoji names and shortcodes from the emojis crate (MIT or Apache-2.0) and GitHub's gemoji (MIT)",
	"Emoji keywords from Unicode CLDR, Unicode License V3",
	"EFF Large Wordlist by the Electronic Frontier Foundation, CC BY 4.0",
	"Exchange rates from the European Central Bank through Frankfurter",
	"Weather data by Open-Meteo.com, CC BY 4.0",
	"Built with Go, mygo, purego, and go-text: BSD, MIT, and Apache-2.0 licenses",
}

// aboutView shows the version, where TinyDash keeps its files, and the
// credits. Each path and link sits on its own line under its label and can
// break anywhere, as a Windows path has no spaces; all are selectable, so
// they can be copied.
func aboutView(a About) {
	version := "TinyDash " + a.Version
	if a.Version == "" {
		version = "TinyDash, run from source"
	}
	ui.Text(version).Role(ui.RoleHeading).Style(s.FontSize(17), s.FontWeight(s.Semibold), inkText)
	intro("A small, keyboard-first launcher.")
	if a.Settings == a.Data {
		labeled("Settings and saved data", a.Data)
	} else {
		labeled("Settings", a.Settings)
		labeled("Saved data", a.Data)
	}
	labeled("New versions", "https://github.com/jewei/tinydash/releases")
	labeled("Source and license (MIT)", "https://github.com/jewei/tinydash")
	heading("Credits")
	ui.Column().Role(ui.RoleList).Label("Credits").Style(s.Gap(4)).Children(func() {
		for _, credit := range credits {
			ui.Text(credit).Role(ui.RoleListItem).Style(s.TextColor(p.Muted))
		}
	})
}

// labeled is a label with a selectable value under it, as a group named by
// the label.
func labeled(label, value string) {
	ui.Column().Role(ui.RoleGroup).Label(label).Style(ruled, s.Gap(2)).Children(func() {
		ui.Text(label).AccessHidden(true).Style(hintText)
		ui.Text(value).Selectable().Style(inkText)
	})
}

// row is one labeled setting: text on the left, its control on the right.
// The row is a group named and described by its text, so a screen reader
// reads the description with the control.
func row[D ui.StringValue](label string, description D, control func()) {
	described := any(description) != any("")
	group := ui.Row().Role(ui.RoleGroup).Label(label).Style(ruled, s.Gap(16), s.Align(s.Center))
	if described {
		group.Description(description)
	}
	group.Children(func() {
		ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(2)).Children(func() {
			ui.Text(label).AccessHidden(true).Style(inkText)
			if described {
				ui.Text(description).AccessHidden(true).Style(hintText)
			}
		})
		control()
	})
}

func heading(text string) {
	ui.Text(text).Role(ui.RoleHeading).Style(s.FontSize(17), s.FontWeight(s.Semibold), inkText, s.Margin(12, 0, 0, 0))
}

func intro(text string) { ui.Text(text).Style(s.TextColor(p.Muted)) }

// follow is a control's own signal: it holds what value gives, and takes it
// again whenever it changes.
func follow[T comparable](value func() T) *ui.Signal[T] {
	control := ui.NewSignal(ui.Untrack(value))
	ui.Watch(value, func(v, _ T) { control.Set(v) })
	return control
}

// toggle is a row with a switch for the setting that field points to.
func (m *Model) toggle(label, description string, field func(*settings.Settings) *bool) {
	m.switchRow(label, description, func() bool { return read(m, field) }, func(on bool) {
		m.save(func(st *settings.Settings) { *field(st) = on }, nil)
	})
}

// read is the value of a setting with the changes on their way.
func read[T any](m *Model, field func(*settings.Settings) *T) T {
	v := m.values()
	return *field(&v)
}

func (m *Model) switchRow(label, description string, value func() bool, set func(bool)) {
	row(label, description, func() { toggleSwitch(label, value, set) })
}

// toggleSwitch shows value, and gives set what the user asks for. It shows
// value again after that, as a change can be refused at once.
func toggleSwitch(name string, value func() bool, set func(bool)) {
	on := follow(value)
	ui.Switch(on, "").OnChange(func() {
		set(on.Peek())
		on.Set(value())
	}).Label(name)
}

// choice is a row with a drop-down of options for the setting that field
// points to.
func (m *Model) choice[T comparable](label, description string, options []option[T], field func(*settings.Settings) *T) {
	labels := make([]string, len(options))
	for i, o := range options {
		labels[i] = o.label
	}
	value := func() string {
		v := read(m, field)
		if i := slices.IndexFunc(options, func(o option[T]) bool { return o.value == v }); i >= 0 {
			return options[i].label
		}
		return ""
	}
	row(label, description, func() {
		chosen := follow(value)
		ui.Select(chosen, labels).OnChange(func() {
			if i := slices.Index(labels, chosen.Peek()); i >= 0 {
				m.save(func(st *settings.Settings) { *field(st) = options[i].value }, nil)
			}
			chosen.Set(value())
		}).Label(label).Style(fieldWidth)
	})
}

// number is a row with a field for a whole number from 1 to most, which
// saves when the field loses the focus or Enter is pressed. A field that
// saved each key would save the 5 on the way to 500, and drop the clipboard
// entries over it.
func (m *Model) number[N uint8 | uint16 | uint32](label, description string, most int, field func(*settings.Settings) *N) {
	saved := func() string { return strconv.Itoa(int(read(m, field))) }
	row(label, description, func() {
		var draft ui.Signal[string]
		editing := false
		ui.Watch(saved, func(v, _ string) {
			if !editing {
				draft.Set(v)
			}
		})
		commit := func() {
			editing = false
			if n, ok := wholeNumber(draft.Peek(), most); ok && N(n) != read(m, field) {
				m.save(func(st *settings.Settings) { *field(st) = N(n) }, nil)
			}
			draft.Set(saved())
		}
		ui.TextInput(&draft).OnTextKey(enter(commit)).OnChange(func() { editing = true }).OnFocus(func(focused bool) {
			if !focused && editing {
				commit()
			}
		}).Label(label).Style(s.Width(96))
	})
}

// recorderView is the launcher shortcut: a click, Enter, or Space records
// the next keys pressed, and Escape, another click, or leaving it stops.
func (m *Model) recorderView() {
	const label = "Launcher shortcut"
	shortcut := func() string { return m.values().Shortcut }
	keys := func(shortcut string) []string { return kit.DisplayKeys(shortcut, m.mac, kit.SuperName) }
	ui.Row().Focusable().Role(ui.RoleButton).Label(func() string {
		if m.rec.On() {
			return label + ": press the new keys, or Escape to cancel"
		}
		return label + ": " + strings.Join(keys(shortcut()), " ")
	}).OnKey(func(ev ui.KeyEvent) bool {
		switch {
		case m.rec.On() && ev.Key == ui.KeyEscape:
			m.stopRecording("")
		case m.rec.On():
			if keys := kit.Accelerator(ev, m.mac); keys != "" {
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
		if m.rec.On() {
			m.stopRecording("")
		} else {
			m.startRecording()
		}
	}).OnFocusLeave(func() { m.stopRecording("") }).
		Style(s.MinWidth(160), s.Height(32), s.Padding(0, 12), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.Border), s.Background(p.Field), s.Justify(s.Center), s.Align(s.Center),
			s.When(m.rec.On, s.BorderColor(p.Accent))).Children(func() {
		ui.Show(m.rec.On, func() {
			ui.Text("Press keys…").Style(inkText)
		}, func() {
			ui.DynamicOn(shortcut, func(shortcut string) { keyCaps(keys(shortcut)...) })
		})
	})
}

// keyCaps shows the keys of a shortcut, such as ⌃ ⇧ Space.
func keyCaps(keys ...string) {
	ui.Row().Style(s.Gap(3)).Children(func() {
		for _, k := range keys {
			ui.Text(k).Style(hintText, s.Padding(0, 5), s.Radius(4), s.BorderWidth(1), s.BorderColor(p.Border))
		}
	})
}

// listView shows a list of text with Remove on each entry, and a field and
// Add below it. A failure shows next to the field: the page's error line
// may be scrolled out of view.
func (m *Model) listView(l *listEditor, label, placeholder string, limit int, ignoreCase bool, field func(*settings.Settings) *[]string) {
	items := func() []string { return read(m, field) }
	full := func() bool { return len(items()) >= limit }
	add := func() { m.addTo(l, items(), limit, ignoreCase, field) }
	ui.Column().Style(s.Gap(6)).Children(func() {
		ui.Column().Role(ui.RoleList).Label(label).Children(func() {
			ui.Show(func() bool { return len(items()) == 0 }, func() { intro("None") })
			ui.For(items, func(item string) string { return item }, func(item string) {
				ui.Row().Role(ui.RoleListItem).Style(listRow).Children(func() {
					ui.Text(item).Style(inkText, s.Grow(1))
					linkButton("Remove", "Remove "+item).OnClick(func() { m.removeFrom(l, item, field) })
				})
			})
		})
		ui.Row().Style(s.Gap(8)).Children(func() {
			l.field = ui.TextInput(&l.draft).Placeholder(placeholder).OnTextKey(enter(add)).
				OnChange(func() { l.notice.Set("") }).Label(label).Style(s.Grow(1))
			ui.Button("Add").Label("Add to " + label).Disabled(full).OnClick(add)
		})
		status(func() string {
			if notice := l.notice.Get(); notice != "" || !full() {
				return notice
			}
			return "The list is full (" + strconv.Itoa(limit) + "). Remove one to add another."
		}, hintText)
	})
}

// status shows what a list has to say, if anything.
func status(text func() string, look s.Attr) {
	ui.DynamicOn(text, func(text string) {
		if text != "" {
			ui.Text(text).Role(ui.RoleStatus).Style(look)
		}
	})
}

func linkButton(text, label string) ui.Element {
	return ui.ButtonBase().Label(label).Style(s.Padding(2, 6), s.Radius(4), s.Hover(s.Background(p.Hover))).Children(func() {
		ui.Text(text).Style(s.TextColor(p.Accent))
	})
}

// tabsView lists the launcher's tabs after All: show or hide each one, keep
// its results in or out of All, and move it. Rows are keyed by category,
// so a button keeps the focus as its row moves.
func (m *Model) tabsView() {
	tabs := func() []settings.Tab { return m.values().Tabs }
	order := func() []core.Category {
		out := make([]core.Category, len(tabs()))
		for i, tab := range tabs() {
			out[i] = tab.Category
		}
		return out
	}
	ui.Column().Role(ui.RoleList).Label("Tabs, in order").Children(func() {
		ui.Row().Role(ui.RoleListItem).Style(tabRow).Children(func() {
			ui.Text(categoryLabels[core.CategoryAll]).Style(inkText, s.Grow(1))
			intro("Always shown, always first")
		})
		ui.For(order, func(category core.Category) core.Category { return category }, func(category core.Category) {
			name := categoryLabels[category]
			tab := func() settings.Tab {
				all := tabs()
				return all[slices.IndexFunc(all, func(t settings.Tab) bool { return t.Category == category })]
			}
			move := func(text, label string, up bool, off func() bool) {
				linkButton(text, label).FocusBind(&m.moveFocus, moveButton{category, up}).Disabled(off).OnClick(func() { m.moveTab(category, up) })
			}
			ui.Row().Role(ui.RoleListItem).Style(tabRow).Children(func() {
				ui.Text(name).Style(inkText, s.Grow(1))
				move("↑", "Move "+name+" up", true, func() bool { return tabs()[0].Category == category })
				move("↓", "Move "+name+" down", false, func() bool { return tabs()[len(tabs())-1].Category == category })
				toggleSwitch("Show "+name, func() bool { return tab().Shown }, func(on bool) { m.setTab(category, true, on) })
				ui.Text("Show").Style(hintText)
				toggleSwitch(name+" in All", func() bool { return tab().InAll }, func(on bool) { m.setTab(category, false, on) })
				ui.Text("In All").Style(hintText)
			})
		})
	})
}

// personalText is what a personal list says.
type personalText struct {
	list, empty string
	// button is the text of each row's button; "" is Remove.
	button string
	// value, if set, draws the alias or keys before the title.
	value func(engine.Listed)
	label func(engine.Listed) string
}

// personalView lists the results of l, each with a button that undoes the
// change.
func (m *Model) personalView(l *personalList, text personalText, undo func(core.ID, func(error))) {
	button := text.button
	if button == "" {
		button = "Remove"
	}
	ui.Column().Role(ui.RoleList).Label(text.list).Children(func() {
		ui.Show(func() bool { return len(l.items.Get()) == 0 }, func() {
			ui.Text(text.empty).FocusBind(&l.focus, emptyList).TabStop(false).Style(s.TextColor(p.Muted))
		})
		ui.For(l.items, func(r engine.Listed) core.ID { return r.ID }, func(r engine.Listed) {
			ui.Row().Role(ui.RoleListItem).Style(listRow).Children(func() {
				ui.Column().Style(s.Grow(1)).Children(func() {
					ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
						if text.value != nil {
							text.value(r)
						}
						ui.Text(r.Title).Style(inkText)
					})
					ui.Text(r.Subtitle).Style(hintText)
				})
				linkButton(button, text.label(r)).FocusBind(&l.focus, r.ID).OnClick(func() { l.remove(r.ID, undo) })
			})
		})
	})
	status(l.err.Get, s.Of(s.FontSize(12), dangerText))
}

var libraryHelp = map[bool]string{
	false: "Enter copies the text. Placeholders: {date}, {time}, {datetime}, {clipboard}, and {query}, the text typed after the keyword, as in “hi Sam” (it needs a keyword).",
	true:  "Opens an http, https, or mailto URL, or an absolute or ~ path. {query} is replaced by text typed after the keyword, as in “jira ABC-12”. Also: {clipboard}, {date}, {time}, and {datetime}.",
}

func (m *Model) libraryView(ed *libraryEditor) {
	ui.Row().Style(s.Gap(24), s.Align(s.Start)).Children(func() {
		ui.Column().Style(s.Width(220), s.Gap(8)).Children(func() {
			ui.Button("New " + ed.noun()).OnClick(func() { ed.edit(LibraryItem{}) })
			ui.Column().Role(ui.RoleList).Label(ed.noun() + "s").Style(s.Gap(2)).Children(func() {
				ui.Show(func() bool { return len(ed.items()) == 0 }, func() { intro("No " + strings.ToLower(ed.noun()) + "s yet") })
				ui.For(ed.items, func(it LibraryItem) int64 { return it.ID }, func(it LibraryItem) {
					name := it.Name
					if it.Keyword != "" {
						name += " " + it.Keyword
					}
					sidebarButton(name, func() bool { return ed.id.Get() == it.ID }).OnClick(func() { ed.edit(it) }).Style(s.Padding(6, 8)).Children(func() {
						ui.Row().Style(s.Gap(8)).Children(func() {
							ui.Text(it.Name).Style(inkText, s.Grow(1), s.SingleLine(true))
							if it.Keyword != "" {
								ui.Text(it.Keyword).Style(hintText)
							}
						})
					})
				})
			})
		})
		ui.Column().Style(s.Grow(1), s.Gap(8)).Children(func() { m.libraryForm(ed) })
	})
}

// libraryForm edits the open item. It sets no length limits: the backend
// counts characters, as the user does, and says what is too long.
func (m *Model) libraryForm(ed *libraryEditor) {
	caption := func(text string) { ui.Text(text).AccessHidden(true).Style(inkText) }
	caption("Name")
	ui.TextInput(&ed.name).Label("Name").FocusBind(&ed.focus, focusName)
	caption("Keyword (optional, one word)")
	ui.TextInput(&ed.keyword).Label("Keyword")
	if ed.quicklink {
		caption("URL or path")
		ui.TextInput(&ed.text).Placeholder("https://example.com/search?q={query}").Label("URL or path")
	} else {
		caption("Text")
		ui.TextArea(&ed.text).Label("Text").Style(s.Height(160))
	}
	ui.Text(libraryHelp[ed.quicklink]).Style(hintText)
	alert(ed.err.Get)
	ui.Row().Style(s.Gap(8), s.Justify(s.End), s.Align(s.Center)).Children(func() {
		ui.Show(func() bool { return ed.id.Get() != 0 }, func() {
			ui.Show(ed.confirming.Get, func() {
				question := ui.Text(func() string { return "Delete “" + ed.savedName() + "”?" }).Style(inkText)
				ui.Button("Keep").DescribedBy(question).FocusBind(&ed.focus, focusKeep).OnClick(ed.keep)
				ui.Button("Delete").OnClick(ed.remove).Style(s.Background(p.Danger), s.TextColor(p.DangerInk), s.Hover(s.Background(p.Danger)))
			}, func() {
				ui.Button("Delete").FocusBind(&ed.focus, focusDelete).OnClick(ed.askDelete)
			})
		})
		ui.PrimaryButton("Save " + ed.noun()).Disabled(ed.busy.Get).OnClick(ed.save)
	})
}
