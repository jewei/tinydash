package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/jewei/tinydash/internal/settings"
)

// Palette is the warm Canvas palette.
type Palette struct {
	Paper, Raised, Field, Hover   s.Color
	Selected, SelectedInk, Edge   s.Color
	Ink, Muted, Rule, Border      s.Color
	Accent, AccentHover, AccentIn s.Color
	Danger, DangerInk, Notice     s.Color
	Shadow, Backdrop              s.Color
	// CodeString, CodeNumber, and CodeLiteral color JSON's strings,
	// numbers, and true, false, and null.
	CodeString, CodeNumber, CodeLiteral s.Color
	// Calm marks a rest, as a focus timer break, and CalmInk is text on it.
	Calm, CalmInk s.Color
}

var Light = Palette{
	Paper: s.Hex("#fcf8f2"), Raised: s.Hex("#f5efe6"), Field: s.Hex("#ebe5da"), Hover: s.Hex("#efe8dd"),
	Selected: s.Hex("#fbe4d4"), SelectedInk: s.Hex("#763f21"), Edge: s.Hex("#e8bda0"),
	Ink: s.Hex("#302a24"), Muted: s.Hex("#6f6458"), Rule: s.Hex("#e4dbce"), Border: s.Hex("#d7ccbc"),
	Accent: s.Hex("#9c4e28"), AccentHover: s.Hex("#824020"), AccentIn: s.Hex("#fff8f1"),
	Danger: s.Hex("#a33b2c"), DangerInk: s.Hex("#fff8f1"), Notice: s.Hex("#fff2eb"),
	Shadow: s.Hex("#302a2433"), Backdrop: s.Hex("#302a2459"),
	CodeString: s.Hex("#3f6b52"), CodeNumber: s.Hex("#3d5a99"), CodeLiteral: s.Hex("#8a3a6a"),
	Calm: s.Hex("#4f7a63"), CalmInk: s.Hex("#f4faf5"),
}

var Dark = Palette{
	Paper: s.Hex("#302d27"), Raised: s.Hex("#37332c"), Field: s.Hex("#403b32"), Hover: s.Hex("#3d3830"),
	Selected: s.Hex("#563b29"), SelectedInk: s.Hex("#ffdabc"), Edge: s.Hex("#8d6444"),
	Ink: s.Hex("#f4eddf"), Muted: s.Hex("#c3b8a8"), Rule: s.Hex("#494236"), Border: s.Hex("#5f5545"),
	Accent: s.Hex("#efb181"), AccentHover: s.Hex("#ffd0aa"), AccentIn: s.Hex("#382819"),
	Danger: s.Hex("#ffb4a1"), DangerInk: s.Hex("#3a1610"), Notice: s.Hex("#402310"),
	Shadow: s.Hex("#0c0b0a80"), Backdrop: s.Hex("#0c0b0a99"),
	CodeString: s.Hex("#a7d3b4"), CodeNumber: s.Hex("#aec3f2"), CodeLiteral: s.Hex("#e9b0d0"),
	Calm: s.Hex("#9fcfb0"), CalmInk: s.Hex("#1f3326"),
}

// Colors is Light and Dark in one: each color is the pair, which the
// window's theme picks from as it paints. The views use it for their own
// elements.
var Colors = Palette{
	Paper: pair(Light.Paper, Dark.Paper), Raised: pair(Light.Raised, Dark.Raised),
	Field: pair(Light.Field, Dark.Field), Hover: pair(Light.Hover, Dark.Hover),
	Selected: pair(Light.Selected, Dark.Selected), SelectedInk: pair(Light.SelectedInk, Dark.SelectedInk), Edge: pair(Light.Edge, Dark.Edge),
	Ink: pair(Light.Ink, Dark.Ink), Muted: pair(Light.Muted, Dark.Muted),
	Rule: pair(Light.Rule, Dark.Rule), Border: pair(Light.Border, Dark.Border),
	Accent: pair(Light.Accent, Dark.Accent), AccentHover: pair(Light.AccentHover, Dark.AccentHover), AccentIn: pair(Light.AccentIn, Dark.AccentIn),
	Danger: pair(Light.Danger, Dark.Danger), DangerInk: pair(Light.DangerInk, Dark.DangerInk), Notice: pair(Light.Notice, Dark.Notice),
	Shadow: pair(Light.Shadow, Dark.Shadow), Backdrop: pair(Light.Backdrop, Dark.Backdrop),
	CodeString: pair(Light.CodeString, Dark.CodeString), CodeNumber: pair(Light.CodeNumber, Dark.CodeNumber), CodeLiteral: pair(Light.CodeLiteral, Dark.CodeLiteral),
	Calm: pair(Light.Calm, Dark.Calm), CalmInk: pair(Light.CalmInk, Dark.CalmInk),
}

func pair(light, dark s.Color) s.Color { return s.LightDark(light, dark) }

// Themed gives the window of the view that calls it the palette of the
// Appearance setting, or of the desktop's appearance for Match System, and
// TextFont, for as long as the view lasts. It keeps the desktop's other
// settings (text size, contrast). theme is read as a binding reads it, so
// the window follows a change of the setting.
func Themed(theme func() settings.Theme) {
	c := ui.Current()
	ui.Effect(func() {
		desktop := c.Preferences()
		light := themeOf(Light, ui.LightTheme().WithPreferences(desktop))
		dark := themeOf(Dark, ui.DarkTheme().WithPreferences(desktop))
		switch theme() {
		case settings.ThemeLight:
			c.SetTheme(light)
		case settings.ThemeDark:
			c.SetTheme(dark)
		default:
			c.SetThemes(light, dark)
			c.SetTheme(nil)
		}
	})
}

func themeOf(p Palette, t *ui.Theme) *ui.Theme {
	t.Background, t.Surface, t.SurfaceHover = p.Paper, p.Field, p.Hover
	t.Border, t.Text, t.TextMuted = p.Border, p.Ink, p.Muted
	t.Accent, t.AccentHover, t.AccentPressed, t.AccentText = p.Accent, p.AccentHover, p.AccentHover, p.AccentIn
	t.InactiveAccent = p.Accent
	t.Danger, t.Focus, t.Selection = p.Danger, p.Accent, p.Selected
	t.Radius = 10
	t.Font = TextFont
	return t
}
