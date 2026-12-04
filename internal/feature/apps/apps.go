// Package apps indexes and ranks installed applications. The platform finds
// them; this package only orders and searches the list it is given.
package apps

import (
	"cmp"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/jewei/tinydash/internal/core"
	"github.com/jewei/tinydash/internal/match"
)

// MaxApps is the most apps the index holds; more are cut off.
const MaxApps = 5_000

const (
	nonASCIIBit  uint64 = 1 << 63
	aliasPenalty uint32 = 100
)

// App is one installed application.
type App struct {
	Name string
	// Path is the bundle, shortcut, or desktop entry. Launching goes
	// through the platform.
	Path string
	// Aliases are other names that should find the app, such as its
	// executable.
	Aliases []string
	// Description says what the app is for, such as "Web browser", when the
	// OS can say; it is empty otherwise.
	Description string
}

// Context is how one search ranks and shows its results.
type Context struct {
	Personal core.Personal
	// Home is the user's home folder, shown as "~"; empty shows full paths.
	Home string
}

func (c Context) boost(id core.ID) uint32 {
	if c.Personal == nil {
		return 0
	}
	return c.Personal.Boost(id)
}

func (c Context) pinned(id core.ID) bool { return c.Personal != nil && c.Personal.Pinned(id) }

// Index is the apps found, sorted by name.
type Index struct {
	apps []App
	// ids holds the precomputed result ID of each app.
	ids []core.ID
	// parents holds parent(app.Path) for apps without a Description.
	parents []string
	// byPath maps App.Path to its index in apps for O(1) Get and Contains.
	byPath map[string]int
	// nameMask and aliasMask are 64-bit CharMasks per app.
	nameMask  []uint64
	aliasMask []uint64
	// byName holds pure-ASCII app indices sorted by (lowerASCII(Name), idx).
	byName []int32
	// nonASCII holds app indices whose Name contains a byte >= 0x80.
	nonASCII []int32
	// withAlias holds app indices that have at least one alias.
	withAlias []int32
	// Truncated: the platform found more than MaxApps.
	Truncated bool
}

// NewIndex keeps one app per path, up to MaxApps in the order found, and
// sorts them by name. Names and aliases go into NFC, the form the matcher
// gives the query.
func NewIndex(apps []App) *Index {
	seen := make(map[string]struct{}, min(len(apps), MaxApps))
	kept := make([]App, 0, min(len(apps), MaxApps))
	truncated := false
	for _, app := range apps {
		if _, dup := seen[app.Path]; dup {
			continue
		}
		seen[app.Path] = struct{}{}
		if len(kept) == MaxApps {
			truncated = true
			continue
		}
		if !match.IsASCII(app.Name) {
			app.Name = norm.NFC.String(app.Name)
		}
		if len(app.Aliases) > 0 {
			aliases := make([]string, len(app.Aliases))
			for i, alias := range app.Aliases {
				if !match.IsASCII(alias) {
					alias = norm.NFC.String(alias)
				}
				aliases[i] = alias
			}
			app.Aliases = aliases
		} else {
			app.Aliases = nil
		}
		kept = append(kept, app)
	}
	slices.SortStableFunc(kept, func(a, b App) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Path, b.Path))
	})

	n := len(kept)
	x := &Index{
		apps:      kept,
		ids:       make([]core.ID, n),
		parents:   make([]string, n),
		byPath:    make(map[string]int, n),
		nameMask:  make([]uint64, n),
		aliasMask: make([]uint64, n),
		Truncated: truncated,
	}
	x.byName = make([]int32, 0, n)
	for i := range kept {
		a := &kept[i]
		x.ids[i] = core.SourceApp.ID(a.Path)
		if a.Description == "" {
			x.parents[i] = parent(a.Path)
		}
		x.byPath[a.Path] = i
		nm := match.CharMask(a.Name)
		x.nameMask[i] = nm
		if nm&nonASCIIBit != 0 {
			x.nonASCII = append(x.nonASCII, int32(i))
		} else {
			x.byName = append(x.byName, int32(i))
		}
		if len(a.Aliases) > 0 {
			var am uint64
			for _, alias := range a.Aliases {
				am |= match.CharMask(alias)
			}
			x.aliasMask[i] = am
			x.withAlias = append(x.withAlias, int32(i))
		}
	}
	// kept is already sorted by strings.ToLower(Name), so pure-ASCII apps are
	// already in (lowerASCII(Name), idx) order; sort only if needed (never for ASCII).
	return x
}

// Len is the number of apps.
func (x *Index) Len() int { return len(x.apps) }

// Contains reports whether an app has this path.
func (x *Index) Contains(path string) bool {
	_, ok := x.byPath[path]
	return ok
}

// Search ranks the apps whose name or alias matches; the best limit come
// first.
func (x *Index) Search(m *match.Matcher, ctx Context, limit int) []core.Scored {
	if limit <= 0 || len(x.apps) == 0 {
		return nil
	}
	var top []match.Hit[int]
	if fast, ok := x.searchUniformPrefix(m, ctx, limit); ok {
		top = fast
	} else {
		top = x.searchFull(m, ctx, limit)
	}
	out := make([]core.Scored, len(top))
	for i, hit := range top {
		out[i] = core.Scored{Score: hit.Score, Result: resultWithID(&x.apps[hit.Item], x.ids[hit.Item], x.parents[hit.Item], ctx)}
	}
	return out
}

// searchUniformPrefix uses the sorted byName slice when at least limit
// pure-ASCII apps start with the query. Every name prefix match scores >=
// 3,000, while any non-prefix match (even with the maximum usage boost of
// 1,000) scores at most 1,999, so only prefix matches, alias matches, and
// non-ASCII apps can enter the top limit.
func (x *Index) searchUniformPrefix(m *match.Matcher, ctx Context, limit int) ([]match.Hit[int], bool) {
	exactScore, prefixScore, ok := m.UniformASCIIPrefixScore()
	if !ok || len(x.byName) == 0 {
		return nil, false
	}
	q := m.Query()
	lo, exactEnd, hi := x.prefixRange(q)
	if hi-lo < limit {
		return nil, false
	}

	// Fast path when there are no aliases and no non-ASCII apps (common case).
	if len(x.withAlias) == 0 && len(x.nonASCII) == 0 {
		tk := match.NewTopK[int](limit)
		// x.byName[lo:hi] is already in ascending app index order (since x.apps is sorted by lowercase name).
		for _, idx := range x.byName[lo:exactEnd] {
			tk.Push(exactScore+ctx.boost(x.ids[idx]), int(idx))
		}
		for _, idx := range x.byName[exactEnd:hi] {
			tk.Push(prefixScore+ctx.boost(x.ids[idx]), int(idx))
		}
		return tk.Finish(), true
	}

	qMask := m.CharMask()
	inRange := make(map[int32]struct{}, hi-lo)
	hits := make([]match.Hit[int], 0, (hi-lo)+len(x.withAlias)+len(x.nonASCII))
	for k := lo; k < hi; k++ {
		idx := x.byName[k]
		inRange[idx] = struct{}{}
		score := prefixScore
		if k < exactEnd {
			score = exactScore
		}
		if x.aliasMask[idx]&qMask == qMask {
			if bestAlias, ok := bestAliasScore(m, x.apps[idx].Aliases); ok && bestAlias > score {
				score = bestAlias
			}
		}
		hits = append(hits, match.Hit[int]{Score: score + ctx.boost(x.ids[idx]), Item: int(idx)})
	}
	for _, idx := range x.withAlias {
		if _, done := inRange[idx]; done || x.aliasMask[idx]&qMask != qMask {
			continue
		}
		if score, ok := m.Best(x.apps[idx].Name, x.apps[idx].Aliases...); ok {
			total := score + ctx.boost(x.ids[idx])
			if total >= prefixScore {
				hits = append(hits, match.Hit[int]{Score: total, Item: int(idx)})
			}
		}
	}
	for _, idx := range x.nonASCII {
		if _, done := inRange[idx]; done {
			continue
		}
		if score, ok := m.Best(x.apps[idx].Name, x.apps[idx].Aliases...); ok {
			total := score + ctx.boost(x.ids[idx])
			if total >= prefixScore {
				hits = append(hits, match.Hit[int]{Score: total, Item: int(idx)})
			}
		}
	}
	// Preserve ascending app index order for tie breaking.
	slices.SortFunc(hits, func(a, b match.Hit[int]) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Item, b.Item))
	})
	return hits[:min(len(hits), limit)], true
}

func (x *Index) prefixRange(q string) (lo, exactEnd, hi int) {
	byName := x.byName
	apps := x.apps
	n := len(byName)
	lo, _ = slices.BinarySearchFunc(byName, q, func(idx int32, target string) int {
		return compareLowerASCII(apps[idx].Name, target)
	})
	if lo == n || !hasPrefixLowerASCII(apps[byName[lo]].Name, q) {
		return lo, lo, lo
	}
	exactEnd = lo
	if len(apps[byName[lo]].Name) == len(q) {
		rel, _ := slices.BinarySearchFunc(byName[lo:], len(q), func(idx int32, qlen int) int {
			name := apps[idx].Name
			if len(name) == qlen && hasPrefixLowerASCII(name, q) {
				return -1
			}
			return 1
		})
		exactEnd = lo + rel
	}
	relHi, _ := slices.BinarySearchFunc(byName[exactEnd:], q, func(idx int32, target string) int {
		if hasPrefixLowerASCII(apps[idx].Name, target) {
			return -1
		}
		return 1
	})
	hi = exactEnd + relHi
	return lo, exactEnd, hi
}

func (x *Index) searchFull(m *match.Matcher, ctx Context, limit int) []match.Hit[int] {
	qMask := m.CharMask()
	tk := match.NewTopK[int](limit)
	apps := x.apps
	nameMasks := x.nameMask
	aliasMasks := x.aliasMask
	ids := x.ids

	for i, nm := range nameMasks {
		am := aliasMasks[i]
		nameMay := nm&qMask == qMask
		aliasMay := am != 0 && am&qMask == qMask
		if !nameMay && !aliasMay {
			continue
		}
		var best uint32
		var found bool
		if nameMay {
			if nm&nonASCIIBit == 0 {
				best, found = m.NameASCII(apps[i].Name)
			} else {
				best, found = m.Name(apps[i].Name)
			}
		}
		if aliasMay {
			if score, ok := bestAliasScore(m, apps[i].Aliases); ok && (!found || score > best) {
				best, found = score, true
			}
		}
		if found {
			tk.Push(best+ctx.boost(ids[i]), i)
		}
	}
	return tk.Finish()
}

func bestAliasScore(m *match.Matcher, aliases []string) (uint32, bool) {
	var best uint32
	var found bool
	for _, alias := range aliases {
		score, ok := m.Name(alias)
		if !ok {
			continue
		}
		score = max(score, aliasPenalty) - aliasPenalty
		if !found || score > best {
			best, found = score, true
		}
	}
	return best, found
}

// Browse lists every app, most used first, then by name.
func (x *Index) Browse(ctx Context) []core.Result {
	n := len(x.apps)
	if n == 0 {
		return nil
	}
	type ranked struct {
		idx   int
		boost uint32
	}
	order := make([]ranked, n)
	for i := range n {
		order[i] = ranked{i, ctx.boost(x.ids[i])}
	}
	slices.SortStableFunc(order, func(a, b ranked) int { return cmp.Compare(b.boost, a.boost) })
	out := make([]core.Result, n)
	for i, r := range order {
		out[i] = resultWithID(&x.apps[r.idx], x.ids[r.idx], x.parents[r.idx], ctx)
	}
	return out
}

// Get is the result of the app at path.
func (x *Index) Get(path string, ctx Context) (core.Result, bool) {
	i, ok := x.byPath[path]
	if !ok {
		return core.Result{}, false
	}
	return resultWithID(&x.apps[i], x.ids[i], x.parents[i], ctx), true
}

func id(app *App) core.ID { return core.SourceApp.ID(app.Path) }

func result(app *App, ctx Context) core.Result {
	var dir string
	if app.Description == "" {
		dir = parent(app.Path)
	}
	return resultWithID(app, id(app), dir, ctx)
}

func resultWithID(app *App, resultID core.ID, parentDir string, ctx Context) core.Result {
	// Its folder when the OS does not say; the details show the path.
	subtitle := app.Description
	if subtitle == "" {
		subtitle = displayPath(parentDir, ctx.Home)
	}
	icon := core.SymbolIcon(core.SymbolApp)
	if nativeIcons {
		icon = core.FileIcon(app.Path)
	}
	pin := core.Do("Pin", core.Pin{ID: resultID})
	pinned := ctx.pinned(resultID)
	if pinned {
		pin = core.Do("Unpin", core.Unpin{ID: resultID})
	}
	// Reserve 3 extra slots for search.decorate (alias, hotkey, hide).
	actions := make([]core.ResultAction, 4, 7)
	actions[0] = core.Do("Open", core.Launch{Path: app.Path})
	actions[1] = core.Do("Show in "+fileManager, core.Reveal{Path: app.Path})
	actions[2] = core.Do("Copy Path", core.Copy{Text: app.Path})
	actions[3] = pin
	return core.Result{
		ID:       resultID,
		Kind:     core.KindApp,
		Title:    app.Name,
		Subtitle: subtitle,
		Icon:     icon,
		Actions:  actions,
		Pinned:   pinned,
	}
}

func asciiLower(b byte) byte {
	if 'A' <= b && b <= 'Z' {
		return b + ('a' - 'A')
	}
	return b
}

func compareLowerASCII(a, b string) int {
	n := min(len(a), len(b))
	for i := 0; i < n; i++ {
		la, lb := asciiLower(a[i]), asciiLower(b[i])
		if la != lb {
			if la < lb {
				return -1
			}
			return 1
		}
	}
	return cmp.Compare(len(a), len(b))
}

func hasPrefixLowerASCII(s, lowerPrefix string) bool {
	if len(s) < len(lowerPrefix) {
		return false
	}
	for i := 0; i < len(lowerPrefix); i++ {
		if asciiLower(s[i]) != lowerPrefix[i] {
			return false
		}
	}
	return true
}

// parent is the folder that holds path, or "" for a root or a bare name.
func parent(path string) string {
	dir := filepath.Dir(path)
	if dir == path || dir == "." {
		return ""
	}
	return dir
}

// displayPath shows a path in NFC, with the home folder as "~". The files
// package has the same rule; features may not import each other.
func displayPath(path, home string) string {
	if home != "" {
		if path == home {
			return "~"
		}
		prefix := home
		if !strings.HasSuffix(prefix, string(filepath.Separator)) {
			prefix += string(filepath.Separator)
		}
		if rest, ok := strings.CutPrefix(path, prefix); ok {
			if rest == "" {
				return "~"
			}
			path = "~" + string(filepath.Separator) + rest
		}
	}
	if match.IsASCII(path) {
		return path
	}
	return norm.NFC.String(path)
}
