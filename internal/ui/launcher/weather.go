package launcher

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jewei/tinydash/internal/ui/kit"
)

// weatherCard shows the weather of the city in Settings, or what keeps it
// from showing, ported from src/launcher/Weather.tsx.
func (m *Model) weatherCard(w Weather) {
	card("Weather", func() {
		// As tall in each state, so the cards below do not jump when the
		// weather comes; the last line sits at the bottom, and a lone row
		// in the middle.
		justify := s.SpaceBetween
		if w.State == WeatherNoCity || w.State == WeatherNotFound {
			justify = s.Center
		}
		ui.Column().Style(s.MinHeight(weatherHeight), s.Gap(6), s.Justify(justify)).Children(func() { m.weatherContent(w) })
	})
}

// weatherHeight is the height of the ready card's content.
const weatherHeight = 74

func (m *Model) weatherContent(w Weather) {
	centered := s.Of(s.Gap(10), s.Align(s.Center))
	// The keyboard stays in the search field, as with the pane's other
	// buttons, for when the launcher stays open.
	settingsButton := func() {
		ui.Button("Open Settings").OnClick(func() {
			m.openSettings()
			m.focusInput()
		})
	}
	city := func(name string) { ui.Text(name).Style(hintText, s.SingleLine(true)) }
	switch w.State {
	case WeatherReady:
		ui.Row().Style(s.Gap(12), s.Align(s.Center)).Children(func() {
			ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(2)).Children(func() {
				city(w.Place)
				ui.Row().Style(centered).Children(func() {
					temperature := p.Ink
					if w.Offline {
						temperature = p.Muted
					}
					ui.Text(strconv.Itoa(w.Temperature)+"°").Style(s.Font(kit.DisplayFont), s.FontSize(34), s.TextColor(temperature), s.FontFeatures("tnum"))
					ui.Column().Style(s.Shrink(1)).Children(func() {
						ui.Text(w.Condition).Style(s.FontWeight(600), s.TextColor(p.Ink))
						ui.Text(highLow(w)).Style(hintText)
					})
				})
			})
			ui.Image(weatherIcons[w.Icon]).Style(s.Width(36), s.Height(36))
		})
		if !w.Offline {
			ui.Text("Updated " + w.UpdatedAt.Format("15:04")).Style(hintText)
			return
		}
		now := m.clock(func(now time.Time) time.Duration { return time.Minute - now.Sub(w.UpdatedAt)%time.Minute })
		ui.Text(func() string { return "Offline · updated " + ago(w.UpdatedAt, now.Get()) }).Style(hintText)
	case WeatherLoading:
		city(w.City)
		ui.Text("Getting the weather…").Role(ui.RoleStatus).Style(hintText)
	case WeatherNoCity:
		ui.Row().Style(centered).Children(func() {
			ui.Image(weatherIcons["partlyDay"]).Style(s.Width(28), s.Height(28))
			ui.Text("Set a city in Settings.").Style(s.TextColor(p.Ink), s.Grow(1))
			settingsButton()
		})
	case WeatherNotFound:
		ui.Row().Style(centered).Children(func() {
			// A long city that is one word, as some towns are, ends in an
			// ellipsis on the second line, and leaves the button its room.
			ui.Text("No place is named “"+w.City+"”.").Style(s.TextColor(p.Ink), s.Grow(1), s.Shrink(1), s.MinWidth(0), s.MaxLines(2))
			settingsButton()
		})
	case WeatherFailed:
		city(w.City)
		ui.Text("Could not get the weather. " + w.Message).Style(hintText)
	}
}

// highLow is today's high and low, and the chance of rain when known.
func highLow(w Weather) string {
	text := fmt.Sprintf("H %d° · L %d°", w.High, w.Low)
	if w.RainChance != nil {
		text += fmt.Sprintf(" · Rain %d%%", *w.RainChance)
	}
	return text
}

// ago is how long before now t was, in words: "5 min ago", "3 h ago".
func ago(t, now time.Time) string {
	minutes := max(0, int(now.Sub(t)/time.Minute))
	switch hours, days := minutes/60, minutes/(60*24); {
	case minutes < 1:
		return "just now"
	case minutes < 60:
		return strconv.Itoa(minutes) + " min ago"
	case hours < 24:
		return strconv.Itoa(hours) + " h ago"
	case days == 1:
		return "1 day ago"
	default:
		return strconv.Itoa(days) + " days ago"
	}
}

// weatherIcons are the Solid app's weather pictures on a 24-unit grid: the
// sun and the moon in the accent color, clouds filled so a sun behind them
// stays hidden, and rain and snow in green. Each holds the colors of the
// light and the dark theme, and follows the window's.
var weatherIcons = func() map[string]*ui.SVG {
	const (
		rainCloud  = "M7 14h10.5a4 4 0 0 0 .4-7.98A6 6 0 0 0 6.3 7.2 3.5 3.5 0 0 0 7 14z"
		smallCloud = "M9 20.5h8.5a3.6 3.6 0 0 0 .3-7.18A5.2 5.2 0 0 0 8 14.3 3.1 3.1 0 0 0 9 20.5z"
	)
	cloud := func(d string) string { return `<path class="cloud" d="` + d + `"/>` }
	shapes := map[string]string{
		"clearDay": `<circle class="sun" cx="12" cy="12" r="4"/>` +
			`<path class="sun" d="M12 2.5v2M12 19.5v2M2.5 12h2M19.5 12h2M5.3 5.3l1.4 1.4M17.3 17.3l1.4 1.4M5.3 18.7l1.4-1.4M17.3 6.7l1.4-1.4"/>`,
		"clearNight": `<path class="sun" d="M19.5 14.6A8 8 0 1 1 9.4 4.5a6.3 6.3 0 0 0 10.1 10.1z"/>` +
			`<path class="sun thin" d="M17 4v2M16 5h2"/>`,
		"partlyDay": `<circle class="sun" cx="9" cy="8.5" r="3.4"/>` +
			`<path class="sun" d="M9 2.5v1.3M3 8.5h1.3M4.8 4.3l.9.9M13.2 4.3l-.9.9"/>` + cloud(smallCloud),
		"partlyNight": `<path class="sun" d="M12.6 8.6A4.4 4.4 0 1 1 7.2 3.2a3.5 3.5 0 0 0 5.4 5.4z"/>` + cloud(smallCloud),
		"cloudy": `<path class="cloud faint" d="M4.6 12.6A3.2 3.2 0 0 1 6 6.6a4.8 4.8 0 0 1 8.9-1"/>` +
			cloud("M7 19.5h10.5a4 4 0 0 0 .4-7.98A6 6 0 0 0 6.3 12.7 3.5 3.5 0 0 0 7 19.5z"),
		"fog": cloud("M7 13.5h10.5a4 4 0 0 0 .4-7.98A6 6 0 0 0 6.3 6.7 3.5 3.5 0 0 0 7 13.5z") +
			`<path class="cloud" d="M4 17.5h16M6.5 21h11"/>`,
		"rain":    cloud(rainCloud) + `<path class="drop" d="M9 17.2l-1 3M13 17.2l-1 3M17 17.2l-1 3"/>`,
		"thunder": cloud(rainCloud) + `<path class="sun" d="M13 15.2l-2.6 4h3.4l-2 3.6"/>`,
		"snow":    cloud(rainCloud) + `<path class="drop flake" d="M8.5 17.6v.01M12 18.6v.01M15.5 17.6v.01M10.2 21.2v.01M13.8 21.2v.01"/>`,
	}
	colors := func(p kit.Palette) string {
		return strings.NewReplacer("ACCENT", hex(p.Accent), "PAPER", hex(p.Paper), "MUTED", hex(p.Muted), "DROP", hex(p.Calm)).Replace(
			`.sun{stroke:ACCENT}.cloud{fill:PAPER;stroke:MUTED}.faint{fill:none}.drop{stroke:DROP}`)
	}
	look := `.thin{stroke-width:1.4}.faint{opacity:.65}.flake{stroke-width:2.4}` + colors(kit.Light) +
		`@media (prefers-color-scheme:dark){` + colors(kit.Dark) + `}`
	out := make(map[string]*ui.SVG, len(shapes))
	for name, shape := range shapes {
		out[name] = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" width="24" height="24" fill="none" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round"><style>` +
			look + `</style>` + shape + `</svg>`))
	}
	return out
}()

func hex(c s.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
