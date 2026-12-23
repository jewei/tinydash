package launcher

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/go-text/typesetting/segmenter"
	"github.com/jewei/tinydash/internal/core"
)

// The clipboard card and the full JSON view, ported from
// src/launcher/ClipCard.tsx.

// cardKeys run the card's main action.
var cardKeys = []string{modKey, "⇧", "↩"}

var cardGlyphs = map[string]*ui.SVG{
	"clipboard": glyph(`<rect x="7" y="3" width="10" height="4" rx="1"/><path d="M8 5H6a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7a2 2 0 0 0-2-2h-2"/>`),
	"copy":      glyph(`<rect x="9" y="9" width="12" height="12" rx="2"/><path d="M5 15V5a2 2 0 0 1 2-2h10"/>`),
	"close":     glyph(`<path d="M6 6l12 12M18 6L6 18"/>`),
	"back":      glyph(`<path d="M15 6l-6 6 6 6"/>`),
}

// monoFont is the system's monospace family, for values and JSON.
const monoFont = "monospace"

// card is the clipboard card that shows, or nil: none while the pane is
// hidden, the clipboard holds none, or the user dismissed it.
func (m *Model) card() *ClipCard {
	c := m.widgets.Get().Card
	if c == nil || c.ID == m.dismissedCard.Get() || !m.showsWidgets() {
		return nil
	}
	return c
}

// showsJSON reports whether the full JSON view covers the pane.
func (m *Model) showsJSON() bool {
	c := m.card()
	return c != nil && c.JSON != nil && m.jsonFor.Get() == c.ID
}

// runCard runs the card's main action: it opens the full JSON view, or
// copies a color or a time in its first form.
func (m *Model) runCard() {
	c := m.card()
	switch {
	case c == nil:
	case c.JSON != nil:
		m.openJSON(c)
	case len(c.Actions) > 0:
		m.start(c.Actions[0], "", "")
	}
}

func (m *Model) dismissCard() {
	if c := m.card(); c != nil {
		m.dismissedCard.Set(c.ID)
	}
	m.jsonFor.Set("")
}

// openJSON opens the full view of c.
func (m *Model) openJSON(c *ClipCard) { m.jsonFor.Set(c.ID) }

// mainLabel names what the card's keys do.
func mainLabel(c *ClipCard) string {
	if c.JSON != nil {
		return "View Full JSON"
	}
	if len(c.Actions) > 0 {
		return c.Actions[0].Label
	}
	return ""
}

// cardMenuItems are the card's actions in the actions menu, the main one
// with its keys.
func (m *Model) cardMenuItems() []*menuItem {
	c := m.card()
	if c == nil {
		return nil
	}
	var items []*menuItem
	if c.JSON != nil {
		// The card the menu showed: a newer one has items of its own.
		items = append(items, &menuItem{label: mainLabel(c), keys: cardKeys, run: func() {
			if now := m.card(); now != nil && now.ID == c.ID {
				m.openJSON(now)
			}
		}})
	}
	for i, ra := range c.Actions {
		var keys []string
		if i == 0 && c.JSON == nil {
			keys = cardKeys
		}
		items = append(items, &menuItem{label: ra.Label, keys: keys, run: func() { m.start(ra, "", "") }})
	}
	return items
}

// cardKind names what the clipboard holds.
func cardKind(c *ClipCard) string {
	switch {
	case c.Color != nil:
		return "Color"
	case c.Time != nil:
		return "Unix time"
	}
	return "JSON"
}

// jsonSummary is "Object · 8 keys · depth 3 · 312 bytes".
func jsonSummary(j *ClipJSON) string {
	kind, noun := "Object", "key"
	if j.Array {
		kind, noun = "Array", "item"
	}
	if j.Count != 1 {
		noun += "s"
	}
	return kind + " · " + strconv.Itoa(j.Count) + " " + noun + " · depth " + strconv.Itoa(j.Depth) + " · " + formatBytes(uint64(j.Bytes))
}

// clipCard shows the card, with its main keys and a Dismiss button.
func (m *Model) clipCard(cc ClipCard) {
	kind := cardKind(&cc)
	ui.Column().Role(ui.RoleGroup).Label(kind+" on the clipboard").
		Style(s.Padding(8, 12, 12), s.Gap(6), s.Radius(10), s.BorderWidth(1), s.BorderColor(p.Edge), s.Background(p.Notice), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(s.Gap(6), s.Align(s.Center)).Children(func() {
			ui.Icon(cardGlyphs["clipboard"]).Style(s.FontSize(13), s.TextColor(p.Accent))
			ui.Text(strings.ToUpper(kind)).Style(s.FontSize(12), s.FontWeight(700), s.TextColor(p.Accent), s.SingleLine(true))
			if cc.Color != nil && cc.Color.CopiedAs != "" {
				badge("from " + cc.Color.CopiedAs)
			}
			ui.Spacer()
			keyCaps(cardKeys...)
			ui.Text(mainLabel(&cc)).Style(hintText, s.SingleLine(true), s.Shrink(1))
			m.iconButton("close", "Dismiss", false, m.dismissCard)
		})
		switch {
		case cc.Color != nil:
			m.colorCard(cc)
		case cc.Time != nil:
			m.timeCard(cc)
		case cc.JSON != nil:
			m.jsonCard(cc)
		}
	})
}

func badge(text string) {
	ui.Text(text).Style(s.FontSize(12), s.FontWeight(600), s.Padding(0, 6), s.Radius(6), s.Background(p.Selected), s.TextColor(p.SelectedInk), s.SingleLine(true))
}

// iconButton is a small button that shows a glyph and is named for
// assistive technology. The search field keeps the keyboard after a click.
func (m *Model) iconButton(glyphName, label string, bordered bool, run func()) {
	ui.ButtonBase().Label(label).OnClick(func() {
		run()
		m.focusInput()
	}).Style(s.Padding(4), s.Radius(6), s.Hover(s.Background(p.Hover)), s.When(bordered, s.BorderWidth(1), s.BorderColor(p.Border))).Children(func() {
		ui.Icon(cardGlyphs[glyphName]).Style(s.FontSize(12), s.TextColor(p.Muted))
	})
}

// cardButton is one of the JSON card's buttons; the main one is filled.
func (m *Model) cardButton(label string, main bool, run func()) {
	look, ink := s.Of(s.Background(p.Paper), outlined), s.TextColor(p.Ink)
	if main {
		look, ink = s.Background(p.Accent), s.Of(s.TextColor(p.AccentIn), s.FontWeight(600))
	}
	ui.ButtonBase().Label(label).OnClick(func() {
		run()
		m.focusInput()
	}).Style(s.Height(28), s.Padding(0, 10), s.Radius(6), look).Children(func() {
		ui.Text(label).Style(s.FontSize(12), s.SingleLine(true), ink)
	})
}

// cardRows shows labeled values, each with a button that copies it by the
// action of its index.
func (m *Model) cardRows(cc ClipCard) {
	ui.Column().Style(s.Grow(1), s.Shrink(1), s.Gap(2), s.Justify(s.SpaceBetween)).Children(func() {
		for i, row := range cc.Rows {
			ui.Row().Style(s.Height(24), s.Gap(6), s.Align(s.Center)).Children(func() {
				ui.Text(row.Label).Style(hintText, s.Width(40), s.FontWeight(600), s.SingleLine(true))
				ui.Text(row.Value).Style(code, s.SingleLine(true), s.Grow(1), s.Shrink(1))
				if i < len(cc.Actions) {
					m.iconButton("copy", "Copy "+row.Label, true, func() { m.start(cc.Actions[i], "", "") })
				}
			})
		}
	})
}

var code = s.Of(s.Font(monoFont), s.FontSize(12), s.TextColor(p.Ink))

func (m *Model) colorCard(cc ClipCard) {
	col := cc.Color
	ui.Row().Style(s.Gap(12), s.Align(s.Stretch)).Children(func() {
		ui.Box().Style(s.Width(56), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.Border), s.Background(s.Hex(col.Hex)))
		m.cardRows(cc)
	})
	ui.Row().Style(s.Gap(8)).Children(func() {
		// Fixed white and black: they show the color on each, in either
		// theme.
		contrastBox("white", s.Hex("#ffffff"), s.Hex("#302a24"), col.Hex, col.OnWhite)
		contrastBox("black", s.Hex("#1c1915"), s.Hex("#f4eddf"), col.Hex, col.OnBlack)
	})
}

func contrastBox(on string, background, ink s.Color, hex string, k Contrast) {
	small := s.Of(s.FontSize(12), s.TextColor(ink), s.SingleLine(true))
	ui.Row().Role(ui.RoleGroup).Label("Contrast on "+on).
		Style(s.Grow(1), s.Shrink(1), s.Basis(0), s.Gap(6), s.Align(s.Center), s.Padding(4, 6), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.Rule), s.Background(background), s.Overflow(s.Clip)).Children(func() {
		ui.Text("Aa").Style(s.FontWeight(700), s.TextColor(s.Hex(hex)), s.NoShrink(true))
		ui.Text(k.Ratio+" on "+on).Style(small, s.Grow(1), s.Shrink(1))
		ui.Text(k.Grade).Style(small, s.FontWeight(700), s.NoShrink(true))
	})
}

func (m *Model) timeCard(cc ClipCard) {
	t := cc.Time
	unit := "seconds"
	if t.Milliseconds {
		unit = "milliseconds"
	}
	ui.Row().Style(s.Gap(8), s.Align(s.Center)).Children(func() {
		ui.Text(t.Raw).Style(s.Font(monoFont), s.FontWeight(500), s.TextColor(p.Ink), s.SingleLine(true))
		badge(unit)
		ui.Spacer()
		ui.Text(t.Relative).Style(s.FontWeight(600), s.TextColor(p.Accent), s.SingleLine(true))
	})
	m.cardRows(cc)
}

func (m *Model) jsonCard(cc ClipCard) {
	j := cc.JSON
	boxed := s.Of(code, s.SingleLine(true), s.Radius(6), s.BorderWidth(1), s.BorderColor(p.Edge), s.Background(p.Paper))
	ui.Text(jsonSummary(j)).Style(hintText, s.SingleLine(true))
	if len(j.Keys) > 0 {
		ui.Row().Role(ui.RoleList).Label("Keys").Style(s.Gap(4), s.Overflow(s.Clip)).Children(func() {
			for _, k := range j.Keys {
				ui.Spans([]ui.Span{{Text: k.Name}, {Text: k.Hint, Style: s.TextColor(p.Muted)}}).
					Role(ui.RoleListItem).Style(boxed, s.NoShrink(true), s.Padding(1, 6))
			}
		})
	}
	ui.Text(j.Minified).Style(boxed, s.Padding(5, 8))
	ui.Row().Style(s.Gap(6)).Children(func() {
		m.cardButton("View Full", true, func() { m.openJSON(&cc) })
		for _, ra := range cc.Actions {
			m.cardButton(strings.Replace(ra.Label, " JSON", "", 1), false, func() { m.start(ra, "", "") })
		}
	})
}

// jsonView shows the whole JSON in place of the pane, with line numbers.
// Escape or Back closes it.
func (m *Model) jsonView(cc ClipCard) {
	j := cc.JSON
	ui.Column().Role(ui.RoleDialog).Label("Clipboard JSON").
		Style(s.Grow(9), s.Basis(0), s.Background(p.Paper), s.BorderWidth(0, 0, 0, 1), s.BorderColor(p.Rule), s.Overflow(s.Clip)).Children(func() {
		ui.Row().Style(s.Padding(10, 12), s.Gap(8), s.Align(s.Center), s.BorderWidth(0, 0, 1, 0), s.BorderColor(p.Rule)).Children(func() {
			m.iconButton("back", "Back to widgets", true, func() { m.jsonFor.Set("") })
			ui.Column().Style(s.Grow(1), s.Shrink(1)).Children(func() {
				ui.Text("Clipboard JSON").Style(s.FontWeight(700), s.TextColor(p.Ink), s.SingleLine(true))
				ui.Text(jsonSummary(j)).Style(hintText, s.SingleLine(true))
			})
			if pretty, ok := prettyAction(&cc); ok {
				m.cardButton("Copy Pretty", false, func() { m.start(pretty, "", "") })
			}
			keyCaps("esc")
		})
		// The rows are the numbers of the lines, and one more for the note
		// about the lines left out.
		rows := make([]int, len(j.Lines), len(j.Lines)+1)
		for i := range rows {
			rows[i] = i
		}
		if j.MoreLines > 0 {
			rows = append(rows, len(j.Lines))
		}
		// A click leaves the keyboard with the search field.
		ui.List(rows, func(i int) int { return i }, func(i int, _ ui.ListRow) {
			if i < len(j.Lines) {
				jsonLine(i+1, j.Lines[i])
				return
			}
			note := formatCount(j.MoreLines) + " more lines."
			if _, ok := prettyAction(&cc); ok {
				note += " Copy Pretty has all of them."
			}
			ui.Text(note).Style(hintText, s.Padding(8, 12, 8, 48))
		}).Label("Lines").RowStyle(bareRow).KeepFocus().Style(s.Grow(1), s.Padding(8, 12, 8, 0))
	})
}

func jsonLine(number int, line JSONLine) {
	ui.Row().Style(s.Gap(12), s.Align(s.Start)).Children(func() {
		ui.Text(strconv.Itoa(number)).Style(code, s.TextColor(p.Muted), s.Opacity(0.7), s.Width(36), s.TextAlign(s.End), s.SingleLine(true))
		spans := make([]ui.Span, 0, len(line.Tokens)+1)
		if line.Indent > 0 {
			spans = append(spans, ui.Span{Text: strings.Repeat("  ", line.Indent)})
		}
		for _, t := range line.Tokens {
			spans = append(spans, ui.Span{Text: breakable(t.Text), Style: s.TextColor(tokenColor(t.Kind))})
		}
		ui.Spans(spans).PreserveSpaces().Style(code, s.Grow(1), s.Shrink(1))
	})
}

// breakable lets a long run without spaces, such as a long string or
// number, wrap inside the view: it puts a zero-width space after every
// breakEvery characters of the run. It counts graphemes, not runes, so it
// never splits a character such as a flag, an emoji with a skin tone, or
// a Hangul syllable. Only the view shows it; the copies come from the
// card's actions.
func breakable(text string) string {
	if utf8.RuneCountInString(text) <= breakEvery {
		return text
	}
	var seg segmenter.Segmenter
	if seg.InitWithString(text) != nil {
		return text
	}
	var b strings.Builder
	run := 0
	for it := seg.GraphemeIterator(); it.Next(); {
		g := it.Grapheme()
		if run == breakEvery {
			b.WriteRune('\u200b')
			run = 0
		}
		b.WriteString(string(g.Text))
		run++
		if slices.Contains(g.Text, ' ') {
			run = 0
		}
	}
	return b.String()
}

// breakEvery is how many characters without a space breakable leaves
// whole.
const breakEvery = 16

func tokenColor(kind JSONTokenKind) s.Color {
	switch kind {
	case JSONKeyToken:
		return p.Accent
	case JSONString:
		return p.CodeString
	case JSONNumber:
		return p.CodeNumber
	case JSONLiteral:
		return p.CodeLiteral
	}
	return p.Muted
}

// prettyAction is the card's Copy Pretty JSON, which JSON too deep to
// copy pretty lacks.
func prettyAction(cc *ClipCard) (core.ResultAction, bool) {
	for _, ra := range cc.Actions {
		if ra.Label == "Copy Pretty JSON" {
			return ra, true
		}
	}
	return core.ResultAction{}, false
}

// formatCount writes n with thousands separators, as 1,002.
func formatCount(n int) string {
	digits := strconv.Itoa(n)
	for i := len(digits) - 3; i > 0; i -= 3 {
		digits = digits[:i] + "," + digits[i:]
	}
	return digits
}
