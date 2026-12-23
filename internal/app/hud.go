package app

import (
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

const (
	hudWidth, hudHeight = 160, 44
	// hudShownFor is how long a message stays before it fades.
	hudShownFor = 1200 * time.Millisecond
	hudFade     = 200 * time.Millisecond
)

// hud shows a short message that confirms a copy after the launcher hides,
// such as "Copied". Its panel never takes focus, so the app the user went
// back to keeps the keyboard, and the pointer passes through it.
type hud struct {
	window hudWindow
	// after runs f on another goroutine after d (time.AfterFunc).
	after func(d time.Duration, f func())
	// area is the work area the message goes in: that of the launcher's
	// display, not of the display the message was on last.
	area func() mygo.Rectangle

	// message, fading, and shown belong to the main thread. shown counts
	// the messages, so only the newest one fades and hides the panel.
	message ui.Signal[string]
	fading  ui.Signal[bool]
	shown   uint64
}

// hudWindow is what hud needs of its *mygo.Window.
type hudWindow interface {
	Update(fn func())
	SetPosition(x, y int)
	ShowInactive()
	Hide()
}

// newHUD makes the hidden panel at startup, so the first message shows at
// once.
func newHUD(launcher *mygo.Window) *hud {
	h := &hud{after: afterFunc, area: func() mygo.Rectangle {
		return mygo.Screen.DisplayMatching(launcher.Bounds()).WorkArea
	}}
	h.window = mygo.NewWindow(mygo.WindowOptions{
		Title:             "TinyDash Message",
		Panel:             true,
		Hidden:            true,
		Frameless:         true,
		Transparent:       true,
		DisableShadow:     true,
		DisableResize:     true,
		IgnoreMouseEvents: true,
		Width:             hudWidth,
		Height:            hudHeight,
		Content:           ui.View(h.view),
	})
	return h
}

func afterFunc(d time.Duration, f func()) { time.AfterFunc(d, f) }

// show puts text near the bottom of the launcher's display, then fades
// and hides it. Call it from any goroutine.
func (h *hud) show(text string) {
	h.window.Update(func() {
		h.shown++
		shown := h.shown
		h.message.Set(text)
		h.fading.Set(false)
		h.window.SetPosition(hudSpot(h.area(), hudWidth, hudHeight))
		h.window.ShowInactive()
		h.after(hudShownFor, func() {
			h.window.Update(func() {
				if h.shown == shown {
					h.fading.Set(true)
				}
			})
		})
		h.after(hudShownFor+hudFade, func() {
			h.window.Update(func() {
				if h.shown == shown {
					h.window.Hide()
				}
			})
		})
	})
}

// hudSpot is the top-left corner of a message of w × h centered across
// area, with its middle four fifths down.
func hudSpot(area mygo.Rectangle, w, h int) (x, y int) {
	return area.X + (area.Width-w)/2, area.Y + area.Height*4/5 - h/2
}

// view draws the pill. It keeps one dark look in both themes, as system
// messages do. It fades out only: a new message shows at once.
func (h *hud) view() {
	ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Justify(s.Center), s.Align(s.Center)).Children(func() {
		ui.Row().Role(ui.RoleStatus).Style(
			s.Height(36), s.Padding(0, 16), s.Gap(8), s.Align(s.Center), s.Radius(18),
			s.Background(s.Hex("#24201ce6")), s.TextColor(s.Hex("#f4eddf")),
			s.When(h.fading.Get, s.Opacity(0), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: hudFade}, Opacity: true})),
		).Children(func() {
			ui.Icon(checkGlyph).Style(s.FontSize(16))
			ui.Text(&h.message).Style(s.FontWeight(s.Semibold))
		})
	})
}

var checkGlyph = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12l5 5L20 7"/></svg>`))
