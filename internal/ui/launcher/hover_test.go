package launcher

import (
	"fmt"
	"testing"

	"github.com/egoist/mygo/ui"
	"github.com/jewei/tinydash/internal/core"
)

// center is the middle of the element with role and name.
func center(t *testing.T, tt *ui.Tester, role ui.AccessRole, name string) (float32, float32) {
	t.Helper()
	info, ok := tt.AccessByRole(role, name)
	if !ok {
		t.Fatalf("no %v %q; texts %q", role, name, tt.Texts())
	}
	return info.Bounds.X + info.Bounds.W/2, info.Bounds.Y + info.Bounds.H/2
}

func TestMovingThePointerSelectsTheRowUnderIt(t *testing.T) {
	f := newFake(always(safari, app("Notes")))
	_, tt := open(t, f)
	x, y := center(t, tt, ui.RoleListItem, "Notes")
	tt.MoveTo(ui.Point{X: x, Y: y})
	if got := selectedRow(tt, "Safari", "Notes"); got != "Notes" {
		t.Fatalf("selected %q after the pointer moved onto Notes", got)
	}
	tt.Key(0, ui.KeyEnter)
	wantRuns(t, f, ran{app("Notes").Actions[0].Action, app("Notes").ID})
}

// A still pointer over a row must not take the selection back from the
// keyboard, as when the list scrolls or new results come under it.
func TestAStillPointerNeverSelects(t *testing.T) {
	var rows []core.Result
	for i := range 30 {
		rows = append(rows, app(fmt.Sprintf("App %02d", i)))
	}
	f := newFake(always(rows...))
	m, tt := open(t, f)
	x, y := center(t, tt, ui.RoleListItem, "App 02")
	tt.MoveTo(ui.Point{X: x, Y: y})
	if m.selected.Peek() != 2 {
		t.Fatalf("selected %d after the pointer moved onto row 2", m.selected.Peek())
	}
	tt.Key(0, ui.KeyUp)
	tt.Scroll(ui.Point{X: x, Y: y}, 0, 52*5)
	tt.Frame()
	if m.selected.Peek() != 1 {
		t.Errorf("selected %d after scrolling under a still pointer, want 1", m.selected.Peek())
	}
	tt.Type("app")
	if m.selected.Peek() != 0 {
		t.Errorf("selected %d after new results came under a still pointer, want 0", m.selected.Peek())
	}
}

func TestMovingThePointerOverAMenuItemMakesItActive(t *testing.T) {
	f := newFake(always(safari))
	m, tt := open(t, f)
	tt.Key(ui.Cmd, ui.KeyK)
	x, y := center(t, tt, ui.RoleListItem, "Show in Finder")
	tt.MoveTo(ui.Point{X: x, Y: y})
	if m.menu.Peek() == nil || m.menu.Peek().active.Peek() != 1 {
		t.Fatalf("menu %+v after the pointer moved onto its second item", m.menu.Peek())
	}
	tt.Key(0, ui.KeyEnter)
	wantRuns(t, f, ran{safari.Actions[1].Action, ""})
}
