package files

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/jewei/tinydash/internal/core"
	"github.com/jewei/tinydash/internal/golden"
	"github.com/jewei/tinydash/internal/match"
)

// disk serves a MapFS at "/", with links: a link path to its target.
type disk struct {
	fsys  fstest.MapFS
	links map[string]string
}

func (d disk) resolve(path string) string {
	for link, target := range d.links {
		if path == link || strings.HasPrefix(path, link+"/") {
			return target + path[len(link):]
		}
	}
	return path
}

func (d disk) ReadDir(dir string) ([]fs.DirEntry, error) {
	return fs.ReadDir(d.fsys, strings.TrimPrefix(d.resolve(golden.Slash(dir)), "/"))
}

func (d disk) RealDir(dir string) (string, bool) {
	real := d.resolve(golden.Slash(dir))
	info, err := fs.Stat(d.fsys, strings.TrimPrefix(real, "/"))
	return golden.Abs(real), err == nil && info.IsDir()
}

// tree makes a disk with these files and folders (a trailing "/") under
// /root, and the links as fs.ModeSymlink entries.
func tree(paths []string, links map[string]string) disk {
	fsys := fstest.MapFS{}
	for _, p := range paths {
		if dir, ok := strings.CutSuffix(p, "/"); ok {
			fsys["root/"+dir] = &fstest.MapFile{Mode: fs.ModeDir}
		} else {
			fsys["root/"+p] = &fstest.MapFile{}
		}
	}
	for link, target := range links {
		fsys[strings.TrimPrefix(link, "/")] = &fstest.MapFile{Mode: fs.ModeSymlink, Data: []byte(target)}
	}
	return disk{fsys, links}
}

func hiddenSet(paths ...string) func(string) bool {
	return func(path string) bool { return slices.Contains(paths, golden.Slash(path)) }
}

func TestScansNamesSkipsHiddenAndExcludedAndMatchesPaths(t *testing.T) {
	d := tree([]string{
		"docs/project/README.md", "node_modules/pkg/index.js", ".hidden/secret.txt",
		"notes/todo.txt", "notes/hidden.txt", "Tool.APP/Contents/Info.plist",
	}, map[string]string{"/root/notes/link": "/root/docs"})
	x := Scan(d, Options{
		Roots:    []string{golden.Abs("/root"), golden.Abs("/root/notes")},
		Excluded: []string{"node_modules"},
		Packages: []string{"app"},
		Hidden:   hiddenSet("/root/notes/hidden.txt"),
	})
	var names []string
	for i := range x.entries {
		names = append(names, x.entries[i].name())
	}
	slices.Sort(names)
	want := []string{"README.md", "Tool.APP", "docs", "notes", "project", "todo.txt"}
	if !slices.Equal(names, want) || x.Truncated {
		t.Fatalf("names %q, truncated %v", names, x.Truncated)
	}
	titles := func(query string) []string {
		var out []string
		for _, hit := range x.Search(match.New(query), Context{}, 10) {
			out = append(out, hit.Result.Title)
		}
		return out
	}
	if got := titles("readme"); !slices.Equal(got, []string{"README.md"}) {
		t.Errorf("readme: %q", got)
	}
	if got := titles("project readme"); len(got) == 0 || got[0] != "README.md" {
		t.Errorf("project readme: %q", got)
	}
	if got := titles("project/readme"); !slices.Equal(got, []string{"README.md"}) {
		t.Errorf("project/readme: %q", got)
	}
	for i := range x.entries {
		if !x.Contains(x.entries[i].osPath()) {
			t.Errorf("does not contain %s", x.entries[i].osPath())
		}
	}
	if !x.Contains(golden.Abs("/root/notes/todo.txt")) || x.Contains(golden.Abs("/root/notes/missing.txt")) {
		t.Error("contains is wrong")
	}
}

func TestStopsAtTheLimit(t *testing.T) {
	var paths []string
	for n := range Limit + 1 {
		paths = append(paths, fmt.Sprintf("f%d", n))
	}
	x := Scan(tree(paths, nil), Options{Roots: []string{golden.Abs("/root")}})
	if x.Len() != Limit || !x.Truncated {
		t.Errorf("len %d, truncated %v", x.Len(), x.Truncated)
	}
	x = Scan(tree(paths[:Limit], nil), Options{Roots: []string{golden.Abs("/root")}})
	if x.Len() != Limit || x.Truncated {
		t.Errorf("len %d, truncated %v", x.Len(), x.Truncated)
	}
}

func TestKeepsTheOSSpellingOfDecomposedNames(t *testing.T) {
	decomposed := "Cafe\u0301.txt"
	x := Scan(tree([]string{decomposed}, nil), Options{Roots: []string{golden.Abs("/root")}})
	hits := x.Search(match.New("caf\u00e9"), Context{}, 10)
	if len(hits) != 1 {
		t.Fatalf("%d hits", len(hits))
	}
	r := hits[0].Result
	if r.ID != core.ID("file:"+golden.Abs("/root/")+decomposed) || r.Title != "Caf\u00e9.txt" || r.Actions[0].Action != (core.Open{Path: golden.Abs("/root/") + decomposed}) {
		t.Errorf("%+v", r)
	}
	if _, ok := x.Get(golden.Abs("/root/")+decomposed, Context{}); !ok {
		t.Error("Get by the OS spelling failed")
	}
}

func TestPathQueriesTypedWithSlashesMatchBackslashPaths(t *testing.T) {
	path := `C:\Users\me\Documents\docs\readme.md`
	if _, ok := match.New("docs/readme").Words(path); ok {
		t.Error("a slash query matched a backslash path without the path matcher")
	}
	for _, query := range []string{"docs/readme", `docs\readme`, "docs/ readme"} {
		if _, ok := pathMatcher(query, '\\').Words(path); !ok {
			t.Errorf("%q", query)
		}
	}
	path = `C:\Users\café\文档\readme.md`
	for _, query := range []string{"café/文档", "文档/readme"} {
		if _, ok := pathMatcher(query, '\\').Words(path); !ok {
			t.Errorf("%q", query)
		}
	}
	if _, ok := pathMatcher("docs/readme", '/').Words("/Users/me/docs/readme.md"); !ok {
		t.Error("slash paths")
	}
}

func TestDisplayPathsShortenTheHomeFolder(t *testing.T) {
	for _, c := range []struct{ path, want string }{
		{golden.Abs("/Users/me"), "~"},
		{golden.Abs("/Users/me/Notes"), filepath.FromSlash("~/Notes")},
		{golden.Abs("/Users/me2/Notes"), golden.Abs("/Users/me2/Notes")},
		{golden.Abs("/Applications"), golden.Abs("/Applications")},
		{golden.Abs("/Users/me/Cafe\u0301"), filepath.FromSlash("~/Caf\u00e9")},
	} {
		if got := DisplayPath(c.path, golden.Abs("/Users/me")); got != c.want {
			t.Errorf("%q: %q, want %q", c.path, got, c.want)
		}
	}
}

func TestListsOnlyWhatTheScanWalksInto(t *testing.T) {
	roots := []string{golden.Abs("/nowhere/Documents")}
	listed := func(rest string) bool {
		return Lists(filepath.Join(roots[0], filepath.FromSlash(rest)), false, roots, []string{"target"}, []string{"app"},
			func(path string) bool { return strings.HasSuffix(golden.Slash(path), "/Library") })
	}
	for rest, want := range map[string]bool{
		"notes/todo.txt": true, "Tool.app": true, "notes/target": true,
		".git/HEAD": false, "target/debug/build": false, "Library/Caches/x": false,
		"Tool.app/Contents/Info.plist": false,
	} {
		if listed(rest) != want {
			t.Errorf("%s: listed %v", rest, !want)
		}
	}
	if Lists(golden.Abs("/elsewhere/a.txt"), false, roots, nil, nil, nil) {
		t.Error("lists a path outside the roots")
	}
}

func TestNestedRootsAreScannedOnceUnlessTheOuterScanSkipsThem(t *testing.T) {
	d := tree([]string{"docs/", ".config/", "target/", "Tool.app/"}, nil)
	var folders []string
	for _, name := range []string{"docs", ".config", "target", "Tool.app", ""} {
		folders = append(folders, golden.Abs(strings.TrimSuffix("/root/"+name, "/")))
	}
	kept := distinctRoots(d, Options{Roots: folders, Excluded: []string{"target"}, Packages: []string{"app"}})
	slices.Sort(kept)
	want := []string{golden.Abs("/root"), golden.Abs("/root/.config"), golden.Abs("/root/Tool.app"), golden.Abs("/root/target")}
	if !slices.Equal(kept, want) {
		t.Errorf("kept %q, want %q", kept, want)
	}
}

func TestANestedRootUnderAHiddenFolderIsScanned(t *testing.T) {
	d := tree([]string{"AppData/Roaming/Notes/"}, nil)
	folders := []string{golden.Abs("/root"), golden.Abs("/root/AppData/Roaming/Notes")}
	kept := distinctRoots(d, Options{Roots: folders, Hidden: hiddenSet("/root/AppData")})
	if !slices.Equal(kept, folders) {
		t.Errorf("kept %q", kept)
	}
	if kept := distinctRoots(d, Options{Roots: folders}); !slices.Equal(kept, folders[:1]) {
		t.Errorf("kept %q without the hidden check", kept)
	}
}

func TestANestedRootReachedThroughALinkIsComparedByRealPath(t *testing.T) {
	// A link to a folder the outer scan lists adds nothing; a link to a
	// folder outside it is scanned on its own.
	d := tree([]string{"Library/Dropbox/"}, map[string]string{
		"/root/Dropbox":  "/root/Library/Dropbox",
		"/root/External": "/elsewhere",
	})
	d.fsys["elsewhere/a.txt"] = &fstest.MapFile{}
	folders := []string{golden.Abs("/root"), golden.Abs("/root/Dropbox"), golden.Abs("/root/External")}
	kept := distinctRoots(d, Options{Roots: folders})
	slices.Sort(kept)
	if want := []string{golden.Abs("/root"), golden.Abs("/root/External")}; !slices.Equal(kept, want) {
		t.Errorf("kept %q, want %q", kept, want)
	}
	x := Scan(d, Options{Roots: folders})
	if !x.Contains(golden.Abs("/root/External/a.txt")) || x.Contains(golden.Abs("/root/Dropbox")) || x.Contains(golden.Abs("/root/External")) {
		t.Error("the scan followed a link inside a root, or not a link that is a root")
	}
}

func TestFoundPathsKeepTheNewestAndNoRepeats(t *testing.T) {
	var found FoundPaths
	for n := range FoundLimit + 2 {
		found.Remember(fmt.Sprintf("/f%d", n))
	}
	if found.Contains("/f0") || found.Contains("/f1") || !found.Contains("/f2") || !found.Contains(fmt.Sprintf("/f%d", FoundLimit+1)) {
		t.Error("kept the wrong paths")
	}
	found.Remember("/f2")
	if found.paths[len(found.paths)-1] != "/f2" || len(found.paths) != FoundLimit {
		t.Errorf("newest %q, %d paths", found.paths[len(found.paths)-1], len(found.paths))
	}
}

// The shape the Rust app gave, from testdata/golden/search.jsonl.
func TestResultShape(t *testing.T) {
	x := Scan(tree([]string{"Documents/report.pdf"}, nil), Options{Roots: []string{golden.Abs("/root")}})
	r, ok := x.Get(golden.Abs("/root/Documents/report.pdf"), Context{})
	if !ok {
		t.Fatal("not found")
	}
	if r.ID != core.ID("file:"+golden.Abs("/root/Documents/report.pdf")) || r.Kind != core.KindFile || r.Title != "report.pdf" || r.Subtitle != golden.Abs("/root/Documents") {
		t.Errorf("%+v", r)
	}
	var labels []string
	for _, a := range r.Actions {
		labels = append(labels, a.Label)
	}
	if want := []string{"Open", "Show in " + fileManager, "Copy Path", "Pin"}; !slices.Equal(labels, want) {
		t.Errorf("labels %q", labels)
	}
	folder, _ := x.Get(golden.Abs("/root/Documents"), Context{Home: golden.Abs("/root")})
	if folder.Kind != core.KindFolder || folder.Subtitle != "~" {
		t.Errorf("%+v", folder)
	}
	if found := FoundResult(golden.Abs("/root/a.txt"), false, ""); len(found.Actions) != 3 || found.Pinned {
		t.Errorf("found result %+v", found)
	}
}

func TestSearchMatchesReferenceScanOnMixedASCIIAndUnicode(t *testing.T) {
	paths := []string{
		"s", "S", "s.txt", "sa", "safari.txt", "Safari 2.txt", "Säfari.txt",
		"café.txt", "Cafe\u0301 2.txt", "cafe.txt", "notes/report.pdf",
		"notes/report 2.pdf", "notes/report 3.pdf", "budget/report.txt",
		"budget/alpha.txt", "zebra/notes.txt", "İstanbul.txt", "istanbul.txt",
		"docs/rep/bud.txt", "docs/readme.md",
	}
	for i := range 40 {
		paths = append(paths, fmt.Sprintf("dir%d/safari %d.txt", i%5, i))
		paths = append(paths, fmt.Sprintf("dir%d/report %d.txt", i%5, i))
	}
	x := Scan(tree(paths, nil), Options{Roots: []string{golden.Abs("/root")}})
	brute := func(query string, limit int) []core.Scored {
		m := match.New(query)
		var pm *match.Matcher
		if strings.ContainsAny(m.Query(), " /\\") {
			pm = pathMatcher(m.Query(), filepath.Separator)
		}
		var hits []match.Hit[int]
		for i := range x.entries {
			e := &x.entries[i]
			score, ok := m.Name(e.name())
			if !ok && pm != nil {
				score, ok = pm.Words(e.path)
			}
			if ok {
				hits = append(hits, match.Hit[int]{Score: score, Item: i})
			}
		}
		top := match.Top(match.Top(hits, limit*4), limit)
		out := make([]core.Scored, len(top))
		for i, h := range top {
			out[i] = core.Scored{Score: h.Score, Result: entryResult(&x.entries[h.Item], Context{})}
		}
		return out
	}
	for _, limit := range []int{1, 3, 5, 10, 30} {
		for _, q := range []string{"s", "sa", "safari", "report", "cafe", "café", "i", "istanbul", "rep bud", "docs/readme", "budget report", "zzzz", "12 * 8"} {
			got := x.Search(match.New(q), Context{}, limit)
			want := brute(q, limit)
			if len(got) != len(want) {
				t.Fatalf("q=%q limit=%d: got %d hits, want %d", q, limit, len(got), len(want))
			}
			for i := range got {
				if got[i].Score != want[i].Score || got[i].Result.ID != want[i].Result.ID {
					t.Fatalf("q=%q limit=%d hit[%d]: got (%d, %s), want (%d, %s)",
						q, limit, i, got[i].Score, got[i].Result.ID, want[i].Score, want[i].Result.ID)
				}
			}
		}
	}
}
