package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/apptest"

	"github.com/jewei/tinydash/internal/core"
	"github.com/jewei/tinydash/internal/settings"
)

// TestMain runs the tests inside mygo's event loop on a fake desktop, so
// that they can start TinyDash itself: no window shows, and mygo's
// clipboard, shortcuts, tray, and login item are not the user's.
func TestMain(m *testing.M) { os.Exit(apptest.Run(m)) }

// waitFor waits until done, which runs on the main thread, is true.
func waitFor(t *testing.T, what string, done func() bool) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		var ok bool
		mygo.RunOnMain(func() { ok = done() })
		if ok {
			return
		}
	}
	t.Fatalf("%s: not after 20 s", what)
}

// start starts TinyDash on a scratch folder with one file to find.
func start(t *testing.T, launch Launch) *App {
	t.Helper()
	files := t.TempDir()
	// Not a TempDir: TinyDash holds its database open until the process
	// ends, and Windows deletes no open file.
	data, err := os.MkdirTemp("", "tinydash-start")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(data) })
	if err := os.WriteFile(filepath.Join(files, "Quarterly Report.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s := settings.Default()
	s.FileSearchFolders = []string{files}
	file, err := s.MarshalJSON()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(data, settings.FileName), file, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	var a *App
	mygo.RunOnMain(func() { a, err = Start(ctx, Options{DataDir: data, Launch: launch}) })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		mygo.RunOnMain(func() {
			if a.settings != nil {
				a.settings.window.Close()
			}
			a.keys.release(a.keys.launcher)
			a.panel.Destroy()
		})
		cancel()
	})
	return a
}

func TestStartShowsTheLauncherAndCloseOnlyHidesIt(t *testing.T) {
	a := start(t, Launch{})
	waitFor(t, "the launcher shows", a.panel.IsVisible)
	mygo.RunOnMain(func() { a.model.TypeQuery("quarterly") })
	waitFor(t, "the file is found", func() bool {
		results := (*backend)(a).Search("quarterly", core.CategoryFiles)
		return len(results) == 1 && results[0].Title == "Quarterly Report.txt"
	})
	a.panel.Close()
	waitFor(t, "the launcher hides", func() bool { return !a.panel.IsVisible() })
	if a.panel.IsDestroyed() {
		t.Fatal("closing the launcher destroyed it")
	}
	mygo.RunOnMain(func() { a.Show(core.CategoryFiles) })
	waitFor(t, "the launcher shows again", a.panel.IsVisible)
}

func TestSettingsOpensOnceAndSaves(t *testing.T) {
	a := start(t, Launch{Settings: true})
	waitFor(t, "Settings opens", func() bool { return a.settings != nil && a.settings.window.IsVisible() })
	var first *settingsWindow
	mygo.RunOnMain(func() { first = a.settings })
	if err := a.openSettings(); err != nil {
		t.Fatal(err)
	}
	mygo.RunOnMain(func() {
		if a.settings != first {
			t.Error("a second Settings window opened")
		}
	})
	saved := make(chan settings.Settings, 1)
	mygo.RunOnMain(func() {
		(*settingsBackend)(a).UpdateSettings(func(s *settings.Settings) { s.ShowClocks = !s.ShowClocks }, func(s settings.Settings, err error) {
			if err != nil {
				t.Error(err)
			}
			saved <- s
		})
	})
	select {
	case s := <-saved:
		if s.ShowClocks == settings.Default().ShowClocks {
			t.Error("the change was not saved")
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the reply did not come")
	}
	mygo.RunOnMain(first.window.Close)
	waitFor(t, "Settings closes", func() bool { return a.settings == nil })
}

// A reply that comes after Settings closed still runs: the end of a
// recording turns the shortcuts on again.
func TestAReplyToAClosedSettingsWindowRuns(t *testing.T) {
	a := &App{}
	ran := make(chan struct{})
	a.toSettings(func() { close(ran) })
	select {
	case <-ran:
	case <-time.After(20 * time.Second):
		t.Fatal("the reply did not run")
	}
}
