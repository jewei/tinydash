package launcher

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jewei/tinydash/internal/ui/kit"
)

// widgetPane shows the widgets that are on, ported from
// src/launcher/WidgetPane.tsx: the clipboard card, Clocks, Up Next,
// Weather, Focus timer, Disk space, and Notepad, in the Solid app's order.
func (m *Model) widgetPane() {
	m.followUpNext()
	// The pane scrolls when its cards do not fit, as the Solid app's did.
	// Its column is at least as tall as the pane, so the note grows into the
	// room that the other cards leave.
	pane := ui.ScrollView().Role(ui.RoleRegion).Label("Widgets").
		Style(s.Grow(9), s.Basis(0), s.Background(p.Raised), s.BorderWidth(0, 0, 0, 1), s.BorderColor(p.Rule))
	size := pane.Size()
	room := func() float32 { return size.Get().Height }
	pane.Children(func() {
		ui.Column().Style(s.NoShrink(true), s.MinHeight(s.Percent(100)), s.Padding(panePadding), s.Gap(8)).Children(func() {
			part(m.card, m.clipCard)
			part(func() *worldClock {
				w := m.widgets.Get()
				if !w.Clocks {
					return nil
				}
				return &worldClock{w.Zone, w.Cities}
			}, m.clocks)
			part(func() *UpNext { return m.widgets.Get().UpNext }, m.upNext)
			part(func() *Weather { return m.widgets.Get().Weather }, m.weatherCard)
			part(func() *FocusTimer { return m.widgets.Get().Focus }, m.focusTimer)
			part(func() *Disk { return m.widgets.Get().Disk }, diskSpace)
			ui.DynamicOn(m.noteProblem, func(problem string) {
				if problem != "" {
					card("Notepad", func() { ui.Text(problem).Style(hintText) })
				}
			})
			ui.Show(m.showsNote, func() { m.notepadCard(func() float32 { return room() - 2*panePadding }) })
			// Only clipboard cards are on, and the clipboard has none.
			ui.Show(func() bool { return m.card() == nil && !m.widgets.Get().anyCard() }, func() {
				ui.Text("Copy a color, a Unix time, or JSON to see it here.").Style(hintText, s.Padding(12))
			})
		})
	})
}

// panePadding is the room around the widget pane's cards.
const panePadding = 12

// focusTimer shows the phase, a ring of the time left, and the timer's
// controls. Breaks show in calm colors.
func (m *Model) focusTimer(t FocusTimer) {
	ring, ringInk := p.Accent, p.AccentIn
	if t.Break {
		ring, ringInk = p.Calm, p.CalmInk
	}
	label := t.Phase
	switch {
	case t.Done:
		label = "Session done"
	case t.Paused:
		label += " · Paused"
	}
	now := m.clock(func(now time.Time) time.Duration {
		left := t.left(now)
		if t.EndsAt.IsZero() || left <= 0 {
			return 0
		}
		return left - time.Duration(seconds(left)-1)*time.Second
	})
	shown := func() string {
		if t.Done {
			return "Done"
		}
		return minutesAndSeconds(t.left(now.Get()))
	}
	card("Focus timer", func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(6), s.Height(6), s.Radius(999), s.Background(ring))
			ui.Text(label).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(ring), s.SingleLine(true), s.Grow(1), s.Shrink(1))
			keyCaps(modKey, "P")
		})
		ui.Row().Style(s.Gap(10), s.Align(s.Center)).Children(func() {
			dial := ui.Box().Style(s.Width(64), s.Height(64), s.Align(s.Center), s.Justify(s.Center))
			dial.Draw(func(painter *ui.Painter, r ui.Rect) {
				cx, cy, radius := r.X+r.W/2, r.Y+r.H/2, float32(28)
				painter.StrokePath(circle(cx, cy, radius), 5, p.Field)
				if progress := t.progress(now.Peek()); progress > 0 {
					painter.StrokePath(circle(cx, cy, radius).Trim(0, progress), 5, ring)
				}
			}).Children(func() {
				ui.Text(shown).Role(ui.RoleTimer).Style(s.Font(kit.DisplayFont), s.TextColor(p.Ink), s.FontFeatures("tnum"), s.FontSize(func() float32 {
					// A session of 100 minutes or more has a third digit,
					// which must fit inside the ring.
					if len(shown()) > len("00:00") {
						return 13
					}
					return 16
				}))
			})
			ui.Watch(now.Get, func(_, _ time.Time) { dial.Repaint() })
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(4)).Children(func() {
				for i, a := range t.Actions {
					focusButton(a.Label, i == 0, ring, ringInk).OnClick(func() { m.controlFocus(a) })
				}
			})
		})
		ui.Text(fmt.Sprintf("Session %d of %d", t.Session, t.Sessions)).Style(hintText, s.SingleLine(true))
	})
}

// focusButton is a control of the focus timer. It keeps the keyboard in
// the search field, so typing goes on there after a click.
func focusButton(label string, main bool, ring, ringInk s.Color) ui.Element {
	look, ink := outlined, s.TextColor(p.Ink)
	if main {
		look, ink = s.Background(ring), s.Of(s.TextColor(ringInk), s.FontWeight(600))
	}
	return ui.ButtonBase().Label(label).KeepFocus().Style(s.Height(26), s.Padding(0, 6), s.Radius(6), look).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.SingleLine(true), ink)
	})
}

var outlined = s.Of(s.BorderWidth(1), s.BorderColor(p.Border), s.Hover(s.Background(p.Hover)))

// progress is the share of the phase that is left at now, all of it once
// the session is done.
func (t FocusTimer) progress(now time.Time) float32 {
	if t.Done || t.Total <= 0 {
		return 1
	}
	return float32(t.left(now)) / float32(t.Total)
}

// left is the time left in the phase at now, never more than the phase,
// as focus.Timer.Left has it.
func (t FocusTimer) left(now time.Time) time.Duration {
	if t.EndsAt.IsZero() {
		return t.Remaining
	}
	return min(max(t.EndsAt.Sub(now), 0), t.Total)
}

// seconds are the whole seconds a countdown shows for d: it reads 00:01
// until the last second is over.
func seconds(d time.Duration) int64 { return int64((d + time.Second - 1) / time.Second) }

// minutesAndSeconds writes d as mm:ss, as the Solid app did.
func minutesAndSeconds(d time.Duration) string {
	left := seconds(d)
	return fmt.Sprintf("%02d:%02d", left/60, left%60)
}

// circle is a circle that starts at its top and runs clockwise, so a
// trimmed one fills from twelve o'clock, as the Solid app's ring did.
func circle(cx, cy, r float32) *ui.Path {
	const k = 0.5522847498
	return (&ui.Path{}).MoveTo(cx, cy-r).
		CubeTo(cx+r*k, cy-r, cx+r, cy-r*k, cx+r, cy).
		CubeTo(cx+r, cy+r*k, cx+r*k, cy+r, cx, cy+r).
		CubeTo(cx-r*k, cy+r, cx-r, cy+r*k, cx-r, cy).
		CubeTo(cx-r, cy-r*k, cx-r*k, cy-r, cx, cy-r)
}

var cardStyle = s.Of(s.Padding(10, 12), s.Gap(6), s.Radius(10), s.BorderWidth(1), s.BorderColor(p.Rule), s.Background(p.Paper))

// card is one widget, named for assistive technology.
func card(name string, children func()) {
	ui.Column().Role(ui.RoleGroup).Label(name).Style(cardStyle).Children(children)
}

// worldClock is the zone of local time, as the last load read it, so the
// clock follows a change of it each time the launcher shows, and the
// cities beside it.
type worldClock struct {
	zone   *time.Location
	cities []City
}

// clocks shows local time large on its own, or beside up to three cities.
// A city's time is UTC shifted by its offset, so a fixed offset such as
// UTC+8 works too. Dates follow the user's regional formats, as the Rust
// app's Intl did; times are 24-hour everywhere, as there.
func (m *Model) clocks(w worldClock) {
	zone := w.zone
	if zone == nil {
		zone = time.Local
	}
	now := m.clock(func(now time.Time) time.Duration {
		return now.Truncate(time.Minute).Add(time.Minute).Sub(now)
	})
	local := func() string { return now.Get().In(zone).Format("15:04") }
	locale := userLocale()
	date := func(skeleton string) func() string {
		return func() string {
			return i18n.FormatDate(locale(), now.Get().In(zone), i18n.DateOptions{Skeleton: skeleton})
		}
	}
	digits := s.Of(s.TextColor(p.Ink), s.FontFeatures("tnum"))
	card("Clocks", func() {
		if len(w.cities) == 0 {
			ui.Row().Style(s.Align(s.End), s.Justify(s.SpaceBetween), s.Gap(12)).Children(func() {
				ui.Text(local).Style(digits, s.Font(kit.DisplayFont), s.FontSize(46))
				ui.Column().Style(s.Align(s.End)).Children(func() {
					ui.Text(date("EEEE")).Style(s.FontWeight(600), s.TextColor(p.Ink))
					ui.Text(date("yMMMMd")).Style(hintText)
				})
			})
			return
		}
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Gap(4), s.Padding(0, 12, 0, 0), s.BorderWidth(0, 1, 0, 0), s.BorderColor(p.Rule)).Children(func() {
				ui.Text(local).Style(digits, s.Font(kit.DisplayFont), s.FontSize(30))
				ui.Text(date("MMMEd")).Style(hintText)
			})
			ui.Row().Style(s.Grow(1), s.Gap(8)).Children(func() {
				for _, city := range w.cities {
					ui.Column().Style(s.Grow(1)).Children(func() {
						ui.Text(city.Name).Style(hintText, s.SingleLine(true))
						ui.Text(func() string {
							return now.Get().UTC().Add(time.Duration(city.OffsetSeconds) * time.Second).Format("15:04")
						}).Style(digits, s.FontWeight(600))
						ui.Text(city.Difference).Style(hintText)
					})
				}
			})
		})
	})
}

// diskSpace shows the free space of the home folder's disk and how full
// it is, in red below a tenth free.
func diskSpace(d Disk) {
	card("Disk space", func() {
		if d.Err != nil {
			ui.Text("Could not read the disk. " + d.Err.Error()).Style(hintText)
			return
		}
		low := d.low()
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(glyphs["disk"]).Style(s.FontSize(14), s.TextColor(p.Muted))
			// A long name ends in an ellipsis; the warning and the sizes
			// keep their one line.
			ui.Text(d.Name).Style(s.FontWeight(600), s.TextColor(p.Ink), s.SingleLine(true))
			if low {
				ui.Row().Style(s.Gap(4), s.NoShrink(true), s.Align(s.Center)).Children(func() {
					ui.Icon(glyphs["warning"]).Style(s.FontSize(12), s.TextColor(p.Danger))
					ui.Text("Low space").Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.Danger))
				})
			}
			ui.Spacer()
			ui.Text(formatBytes(d.FreeBytes)).Style(s.FontSize(12), s.FontWeight(600), s.TextColor(p.Ink), s.NoShrink(true))
			ui.Text("free of "+formatBytes(d.TotalBytes)).Style(hintText, s.NoShrink(true))
		})
		used := d.usedPercent()
		fill := p.Accent
		if low {
			fill = p.Danger
		}
		ui.Box().Role(ui.RoleMeter).Label("Disk used").Range(0, 100, float64(used)).
			Style(s.Height(6), s.Radius(999), s.Background(p.Field), s.Overflow(s.Clip)).Children(func() {
			ui.Box().Style(s.Height(6), s.Width(s.Percent(float32(used))), s.Radius(999), s.Background(fill))
		})
	})
}

// low reports whether less than a tenth of the disk is free.
func (d Disk) low() bool { return d.FreeBytes*10 < d.TotalBytes }

// usedPercent is how full the disk is, from 0 to 100.
func (d Disk) usedPercent() int {
	if d.TotalBytes == 0 {
		return 0
	}
	return int(math.Round((1 - float64(d.FreeBytes)/float64(d.TotalBytes)) * 100))
}

// formatBytes writes a size in decimal units, as Finder does: one decimal
// below 10, judged after rounding, so 9,960 bytes reads 10 KB.
func formatBytes(bytes uint64) string {
	if bytes < 1000 {
		if bytes == 1 {
			return "1 byte"
		}
		return strconv.FormatUint(bytes, 10) + " bytes"
	}
	units := []string{"KB", "MB", "GB", "TB"}
	value := float64(bytes) / 1000
	unit := 0
	// Compare the rounded value, so 999,999 bytes reads 1.0 MB, not 1000 KB.
	for shown(value) >= 1000 && unit < len(units)-1 {
		value /= 1000
		unit++
	}
	decimals := 0
	if shown(value) < 10 {
		decimals = 1
	}
	return strconv.FormatFloat(shown(value), 'f', decimals, 64) + " " + units[unit]
}

// shown is value as formatBytes writes it: to tenths below 10, else whole.
func shown(value float64) float64 {
	if tenths := math.Round(value*10) / 10; tenths < 10 {
		return tenths
	}
	return math.Round(value)
}
