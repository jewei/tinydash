package launcher

import (
	"reflect"
	"strings"

	"github.com/egoist/mygo/i18n"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jewei/tinydash/internal/core"
	"github.com/jewei/tinydash/internal/engine"
	"github.com/jewei/tinydash/internal/ui/kit"
)

// loadsDetails are the kinds whose details the backend loads, as LOADED in
// the Rust app's PreviewPane.tsx.
var loadsDetails = map[core.Kind]bool{
	core.KindApp: true, core.KindClipboard: true, core.KindFile: true, core.KindFolder: true, core.KindSnippet: true,
}

// answers are the kinds whose title is an answer to read and copy, shown
// in the body font rather than the display one.
var answers = map[core.Kind]bool{
	core.KindCalculation: true, core.KindDateTime: true, core.KindPassword: true, core.KindURL: true, core.KindColor: true,
}

// showsDetails reports whether the details pane shows: beside results,
// where the widget pane does not.
func (m *Model) showsDetails() bool { return !m.showsWidgets() && len(m.rows()) > 0 }

// loadedDetails are the details that a load gave of a result, if it has
// any.
type loadedDetails struct {
	of      core.ID
	details Details
	ok      bool
}

func sameDetails(a, b loadedDetails) bool {
	return a.of == b.of && a.ok == b.ok && a.details.Image == b.details.Image && reflect.DeepEqual(a.details.Details, b.details.Details)
}

// wantedDetails says which details the pane needs: another result, or a
// search since the last load, asks for a new one.
type wantedDetails struct {
	id     core.ID
	search int
}

func (m *Model) wantedDetails() wantedDetails {
	if r, ok := m.selectedRow(); ok && m.shown.Get() && m.showsDetails() && loadsDetails[r.Kind] {
		return wantedDetails{r.ID, m.searches.Get()}
	}
	return wantedDetails{}
}

// loadDetails asks for the wanted details. Only the latest load shows.
func (m *Model) loadDetails(want wantedDetails) {
	m.detailLoads++
	if want.id == "" {
		return
	}
	load := m.detailLoads
	m.backend.Details(want.id, func(d Details, ok bool) {
		if load == m.detailLoads {
			m.details.Set(loadedDetails{want.id, d, ok})
		}
	})
}

// detailsPane shows the selected result large: its icon, kind, title, and
// subtitle, what the backend loaded of it, and every action.
func (m *Model) detailsPane() {
	part(func() *core.Result {
		if r, ok := m.selectedRow(); ok {
			return &r
		}
		return nil
	}, m.resultDetails)
}

var (
	detailsStyle = s.Of(s.Grow(9), s.Padding(20), s.Gap(16), s.Background(p.Raised), s.BorderWidth(0, 0, 0, 1), s.BorderColor(p.Rule))
	detailsText  = s.Of(s.MaxHeight(220), s.Padding(12), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.Rule), s.Background(p.Paper))
	detailsRun   = s.Of(s.Padding(6, 8), s.Radius(6), s.Justify(s.Start), s.Hover(s.Background(p.Hover)))
)

func (m *Model) resultDetails(r core.Result) {
	loaded := ui.NewMemoFunc(func() loadedDetails {
		if d := m.details.Get(); d.ok && d.of == r.ID {
			return d
		}
		return loadedDetails{}
	}, sameDetails)
	ui.ScrollView().Role(ui.RoleRegion).Label("Details").Style(detailsStyle).Children(func() {
		ui.Column().Style(s.Gap(8), s.Align(s.Start)).Children(func() {
			m.icon(r, 56)
			ui.Text(strings.ToUpper(kinds[r.Kind].label)).Style(s.FontSize(11), s.FontWeight(600), s.TextColor(p.Muted))
			// A copied text's title is its first line, which the text below
			// shows; until the text loads, the title stays hidden too, so
			// it never flashes and goes.
			ui.Show(func() bool {
				return r.Kind != core.KindClipboard || loaded.Get().ok && loaded.Get().details.Kind != engine.DetailsText
			}, func() {
				look := s.Of(s.FontSize(26), s.Font(kit.DisplayFont))
				switch {
				case r.Kind == core.KindPassword:
					look = s.FontSize(20)
				case answers[r.Kind]:
					look = s.Of(s.FontSize(26), s.FontWeight(600))
				}
				ui.Text(r.Title).Style(s.TextColor(p.Ink), look)
			})
			if r.Subtitle != "" {
				ui.Text(r.Subtitle).Style(s.TextColor(p.Muted))
			}
		})
		ui.Dynamic(func() {
			if d := loaded.Get(); d.ok {
				showDetails(d.details)
			}
		})
		ui.Spacer()
		ui.Column().Style(s.Gap(2)).Children(func() {
			for i, ra := range r.Actions {
				ui.ButtonBase().Label(ra.Label).Disabled(m.running).OnClick(func() {
					m.runResult(r, i)
					m.focusInput()
				}).Style(detailsRun).Children(func() {
					ui.Row().Style(s.Grow(1), s.Gap(8), s.Align(s.Center)).Children(func() {
						ui.Text(ra.Label).Style(s.TextColor(p.Ink), s.Grow(1))
						if keys := shortcutFor(ra.Action, i); keys != nil {
							keyCaps(keys...)
						}
					})
				})
			}
		})
	})
}

// detailsImageHeight is the tallest a copied image shows, as in the Rust
// app; a wide one also fits detailsImageWidth.
const detailsImageHeight, detailsImageWidth = 220, 300

func showDetails(d Details) {
	switch d.Kind {
	case engine.DetailsText:
		ui.ScrollView().Style(detailsText).Children(func() {
			ui.Text(d.Text).Style(s.FontSize(12), s.TextColor(p.Ink))
		})
	case engine.DetailsImage:
		if d.Image == nil || d.Width == 0 || d.Height == 0 {
			return
		}
		scale := min(1, float32(detailsImageHeight)/float32(d.Height), float32(detailsImageWidth)/float32(d.Width))
		ui.Image(d.Image).Style(s.Width(float32(d.Width)*scale), s.Height(float32(d.Height)*scale), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.Rule))
	case engine.DetailsFiles:
		ui.Column().Role(ui.RoleList).Label("Copied files").Style(s.Gap(2)).Children(func() {
			for _, path := range d.Paths {
				ui.Text(path).Role(ui.RoleListItem).Style(s.FontSize(12), s.TextColor(p.Ink))
			}
		})
	case engine.DetailsFile:
		f := d.File
		ui.Column().Style(s.Gap(4)).Children(func() {
			fact("Where", f.Path)
			if !f.IsDir {
				fact("Size", formatBytes(uint64(max(f.Size, 0))))
			}
			if !f.Modified.IsZero() {
				locale := userLocale()
				fact("Modified", func() string {
					return i18n.FormatDate(locale(), f.Modified.Local(), i18n.DateOptions{Date: i18n.ShortStyle, Time: i18n.MediumStyle})
				})
			}
		})
	}
}

func fact[V ui.StringValue](name string, value V) {
	ui.Row().Style(s.Gap(12)).Children(func() {
		ui.Text(name).Style(s.FontSize(12), s.TextColor(p.Muted), s.Width(64))
		ui.Text(value).Style(s.FontSize(12), s.TextColor(p.Ink), s.Grow(1), s.Shrink(1))
	})
}

// userLocale reads the user's regional formats, as a binding follows them.
func userLocale() func() string {
	c := ui.Current()
	region := c.Region()
	return func() string { return region.Get().FormatLocale(c.Locale()) }
}
