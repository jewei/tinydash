package app

import (
	"testing"
	"time"
)

// Each press of the shortcut does something: it hides the launcher that the
// user is in, and else shows it. Hiding the launcher blurs it, so a hidden
// launcher that just lost focus must show again: a quick press is not lost.
func TestEveryShortcutPressShowsOrHidesTheLauncher(t *testing.T) {
	never := time.Since(time.Time{})
	for _, c := range []struct {
		name             string
		visible, focused bool
		sinceBlur        time.Duration
		hides            bool
	}{
		{"in use", true, true, never, true},
		{"its own press took the focus (X11)", true, false, 5 * time.Millisecond, true},
		{"behind another app for a while", true, false, blurWithin, false},
		{"hidden for a while", false, false, 2 * time.Second, false},
		{"hidden by the press just before", false, false, 100 * time.Millisecond, false},
		{"hidden, and never blurred", false, false, never, false},
	} {
		if got := pressHides(c.visible, c.focused, c.sinceBlur); got != c.hides {
			t.Errorf("%s: hides %v, want %v", c.name, got, c.hides)
		}
	}
}

// A held shortcut does not toggle at each auto-repeat, but the quickest
// presses by hand all count.
func TestAHeldShortcutIsNotManyPresses(t *testing.T) {
	for since, repeat := range map[time.Duration]bool{
		33 * time.Millisecond:   true,
		40 * time.Millisecond:   true,
		100 * time.Millisecond:  false,
		time.Since(time.Time{}): false, // the first press
	} {
		if isRepeat(since) != repeat {
			t.Errorf("%v after a press: repeat %v, want %v", since, !repeat, repeat)
		}
	}
}

// A blur from a drag must not hide the panel: it stays while it moves and
// when it has the focus back; only a blur with neither hides it.
func TestABlurFromADragDoesNotHideThePanel(t *testing.T) {
	never := time.Since(time.Time{})
	cases := []struct {
		name                 string
		focused              bool
		sinceMove, sinceDrag time.Duration
		movedSinceDrag       bool
		want                 blurStep
	}{
		{"focus came back", true, never, never, false, stayAfterBlur},
		{"moving", false, 10 * time.Millisecond, never, false, waitForDrag},
		{"drag pressed, no move yet", false, never, 300 * time.Millisecond, false, waitForDrag},
		{"drag ended, focus back", true, time.Second, 2 * time.Second, true, stayAfterBlur},
		{"drag ended, focus elsewhere", false, time.Second, 2 * time.Second, true, hideAfterBlur},
		{"a drag that never moved", false, never, dragLimit, false, hideAfterBlur},
		{"plain blur", false, never, never, false, hideAfterBlur},
	}
	for _, c := range cases {
		if got := blurOutcome(c.focused, c.sinceMove, c.sinceDrag, c.movedSinceDrag); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
