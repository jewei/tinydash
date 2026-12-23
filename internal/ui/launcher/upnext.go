package launcher

import (
	"slices"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jewei/tinydash/internal/core"
)

// upNext shows the rest of today's events and the reminders due today,
// ported from src/launcher/UpNext.tsx. A click on an item opens Calendar or
// Reminders.
func (m *Model) upNext(u UpNext) {
	card("Up Next", func() {
		ui.Text("Up Next").Style(hintText, s.FontWeight(600))
		if len(u.Items) > 0 {
			ui.Column().Children(func() {
				for _, it := range u.Items {
					m.upNextItem(it)
				}
			})
		}
		for _, problem := range u.Problems {
			ui.Text(problem).Style(hintText)
		}
		if u.Ask != nil {
			ask := *u.Ask
			ui.Row().Children(func() {
				ui.Button(ask.Label).Disabled(m.running).OnClick(func() {
					m.start(ask, "", "")
					m.focusInput()
				})
			})
		}
		if len(u.Items) == 0 && len(u.Problems) == 0 {
			ui.Text("Nothing else today").Style(hintText)
		}
	})
}

// upNextPause is the least time between two loads for Up Next, so a list
// that stays past its change is not read all the time.
const upNextPause = time.Second

// followUpNext loads the widgets again once Up Next changes with the time,
// as an event starts or ends, while the launcher shows.
func (m *Model) followUpNext() {
	c := ui.Current()
	type change struct {
		at time.Time
		// load is the load that gave the time: each asks for the next one.
		load int
	}
	ui.Watch(func() change {
		if u := m.widgets.Get().UpNext; u != nil && m.shown.Get() {
			return change{u.ChangesAt, m.widgetsLoaded.Get()}
		}
		return change{}
	}, func(next, _ change) {
		if next.load > 0 {
			ui.OnCleanup(c.After(max(next.at.Sub(c.Now()), upNextPause), m.WidgetsChanged))
		}
	})
}

// upNextActions are the actions of Up Next for the actions menu while the
// pane shows, each once: every event opens Calendar.
func (m *Model) upNextActions() []core.ResultAction {
	u := m.widgets.Get().UpNext
	if u == nil || !m.showsWidgets() || m.showsJSON() {
		return nil
	}
	var out []core.ResultAction
	add := func(ra core.ResultAction) {
		if !slices.ContainsFunc(out, func(o core.ResultAction) bool { return o.Label == ra.Label }) {
			out = append(out, ra)
		}
	}
	for _, it := range u.Items {
		add(it.Action)
	}
	if u.Ask != nil {
		add(*u.Ask)
	}
	return out
}

var upNextRow = s.Of(s.Padding(3, 4), s.Radius(6), s.Justify(s.Start), s.Hover(s.Background(p.Hover)))

// upNextItem is one row: a time column that keeps the rows lined up, the
// title, and the calendar or list. A reminder gets the open circle of a
// task.
func (m *Model) upNextItem(it UpNextItem) {
	ui.ButtonBase().Label(it.Time + " " + it.Title + " " + it.Source).Description(it.Action.Label).Disabled(m.running).OnClick(func() {
		m.start(it.Action, it.Title, "")
		m.focusInput()
	}).Style(upNextRow).Children(func() {
		ui.Row().Style(s.Grow(1), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Text(it.Time).Style(hintText, s.Width(76), s.FontFeatures("tnum"), s.SingleLine(true))
			ui.Row().Style(s.Grow(1), s.Shrink(1), s.Gap(6), s.Align(s.Center)).Children(func() {
				if it.Kind == core.UpNextReminder {
					ui.Box().Style(s.Width(8), s.Height(8), s.Radius(999), s.BorderWidth(1.5), s.BorderColor(p.Muted))
				}
				ui.Text(it.Title).Style(s.TextColor(p.Ink), s.Grow(1), s.Shrink(1), s.SingleLine(true))
			})
			ui.Text(it.Source).Style(hintText, s.MaxWidth(120), s.SingleLine(true))
		})
	})
}
