package launcher

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/jewei/tinydash/internal/core"
)

// menu is the open actions menu. It keeps the items it showed as it opened,
// so a refresh or a new tab cannot change what Enter runs in it.
type menu struct {
	items  []*menuItem
	filter *ui.Signal[string]
	active *ui.Signal[int]
	// visible are the items whose label holds every word of the filter.
	visible *ui.Memo[[]*menuItem]
}

type menuItem struct {
	label string
	keys  []string // the keys that run it without the menu, or nil
	run   func()
}

func newMenu(items []*menuItem) *menu {
	mn := &menu{items: items, filter: ui.NewSignal(""), active: ui.NewSignal(0)}
	mn.visible = ui.NewMemoFunc(func() []*menuItem { return matching(items, mn.filter.Get()) }, slices.Equal)
	return mn
}

func matching(items []*menuItem, filter string) []*menuItem {
	words := strings.Fields(strings.ToLower(filter))
	return slices.DeleteFunc(slices.Clone(items), func(item *menuItem) bool {
		label := strings.ToLower(item.label)
		return slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(label, w) })
	})
}

// activeItem is the item that Enter runs, or nil when none matches.
func (mn *menu) activeItem() *menuItem {
	if items, i := mn.visible.Get(), mn.active.Get(); i < len(items) {
		return items[i]
	}
	return nil
}

func (m *Model) openMenu() { m.menu.Set(newMenu(m.menuItems())) }

func (m *Model) closeMenu() {
	m.menu.Set(nil)
	m.focusInput()
}

func (mn *menu) move(by int) {
	mn.active.Set(max(0, min(mn.active.Peek()+by, len(mn.visible.Peek())-1)))
}

// chooseMenu closes the menu, then runs item, so a dialog the item opens
// takes the keyboard.
func (m *Model) chooseMenu(item *menuItem) {
	if item != nil {
		m.closeMenu()
		item.run()
	}
}

// clearHistory is the System command's action, with its words.
var clearHistory = core.ResultAction{
	Label:   "Clear Clipboard History",
	Action:  core.ClearClipboard{},
	Confirm: "Delete all clipboard history except pinned entries?",
}

// canClearHistory: on the Clipboard tab, clearing it is one key away, not a
// trip to System.
func (m *Model) canClearHistory() bool {
	return m.category.Get() == core.CategoryClipboard && !m.clipboardOff()
}

// menuItems are the selected result's actions, then the clipboard card's,
// the focus timer's, and Up Next's, as in 0.9.0, then the actions of no
// result.
func (m *Model) menuItems() []*menuItem {
	var items []*menuItem
	if r, ok := m.selectedRow(); ok {
		for i, ra := range r.Actions {
			items = append(items, &menuItem{label: ra.Label, keys: shortcutFor(ra.Action, i), run: func() { m.runResult(r, i) }})
		}
	}
	items = append(items, m.cardMenuItems()...)
	for i, a := range m.focusActions() {
		var keys []string
		if i == 0 {
			keys = []string{modKey, "P"}
		}
		items = append(items, &menuItem{label: a.Label, keys: keys, run: func() { m.controlFocus(a) }})
	}
	for _, ra := range m.upNextActions() {
		items = append(items, &menuItem{label: ra.Label, run: func() { m.start(ra, "", "") }})
	}
	var general []core.ResultAction
	if m.canClearHistory() {
		general = append(general, clearHistory)
	}
	general = append(general,
		core.Do(refreshLabel(m.settings.Peek()), core.Refresh{}),
		core.Do("Center Launcher", core.CenterLauncher{}),
		core.Do("Settings", core.OpenSettings{}),
		core.Do("Quit TinyDash", core.Quit{}),
	)
	for _, ra := range general {
		var keys []string
		if _, ok := ra.Action.(core.OpenSettings); ok {
			keys = []string{modKey, ","}
		}
		items = append(items, &menuItem{label: ra.Label, keys: keys, run: func() { m.start(ra, "", "") }})
	}
	return items
}

// refreshLabel names what Refresh downloads: rates and the weather only
// while they are on.
func refreshLabel(s ViewSettings) string {
	words := []string{"Apps", "Files"}
	if s.CurrencyRates {
		words = append(words, "Rates")
	}
	if s.Weather {
		words = append(words, "Weather")
	}
	if len(words) == 2 {
		return "Refresh Apps and Files"
	}
	return "Refresh " + strings.Join(words[:len(words)-1], ", ") + ", and " + words[len(words)-1]
}

// shortcutFor are the keys that run the action at position i of the
// selected result directly.
func shortcutFor(a core.Action, i int) []string {
	switch {
	case i == 0:
		return []string{"↩"}
	case i == 1:
		return []string{modKey, "↩"}
	case deletesEntry(a):
		return []string{modKey, "⌫"}
	}
	return nil
}
