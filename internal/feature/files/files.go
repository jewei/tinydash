// Package files indexes file and folder names under the configured folders.
// The index stores paths only; it never reads file contents. The scan reads
// folders through a Disk, so this package stays free of the OS.
package files

import (
	"cmp"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/jewei/tinydash/internal/core"
	"github.com/jewei/tinydash/internal/match"
)

const (
	// Limit is the most entries an index holds; larger trees are cut off.
	Limit = 50_000
	// FoundLimit is the most paths outside the index that Open and Reveal
	// accept: those that Spotlight returned most recently.
	FoundLimit = 500
	// nonASCIIBit matches match.CharMask's bit 63 for non-ASCII strings.
	nonASCIIBit uint64 = 1 << 63
)

// Disk is what a scan reads.
type Disk interface {
	// ReadDir lists a folder. It follows a link in dir itself, but an
	// entry that is a link reports fs.ModeSymlink in its Type.
	ReadDir(dir string) ([]fs.DirEntry, error)
	// RealDir resolves the links in dir; ok is false unless dir is a
	// folder (after links). When links cannot be resolved, real is dir.
	RealDir(dir string) (real string, ok bool)
}

// Options says what a scan lists.
type Options struct {
	// Roots are the folders to scan.
	Roots []string
	// Excluded are folder names to skip, such as node_modules.
	Excluded []string
	// Packages are extensions (without the dot) of folders that are listed
	// without their contents, such as "app".
	Packages []string
	// Hidden is the OS check for hidden items, or nil when it has none.
	// Names that start with a dot are always hidden.
	Hidden func(path string) bool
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

type entry struct {
	// path is in NFC, for matching: macOS can return decomposed accents.
	path string
	// original is the path as the OS spelled it, kept only when it differs
	// from path.
	original string
	// nameStart is the byte offset of the file name in path.
	nameStart int
	isDir     bool
}

func (e *entry) name() string { return e.path[e.nameStart:] }

func (e *entry) osPath() string {
	if e.original != "" {
		return e.original
	}
	return e.path
}

// Index is the files and folders a scan found.
type Index struct {
	entries []entry
	// Parallel bitmasks for cache-friendly scanning.
	nameMask       []uint64
	pathCharMask   []uint64
	pathBigramMask []uint64
	// byName holds all pure-ASCII entry indices sorted by (lowerASCII(name), idx).
	byName []int32
	// byFirst holds, for each ASCII alphanumeric first byte (a-z, 0-9),
	// pure-ASCII entry indices in ascending original entry order.
	byFirst [36][]int32
	// nonASCII holds indices of entries whose name has any byte >= 0x80.
	nonASCII []int32
	// byPath finds an entry by its OS path, for each Open and each used
	// file in an empty Files tab.
	byPath map[string]int
	// Truncated: the scan stopped at Limit.
	Truncated bool
}

// Scan walks the roots without following links, skipping hidden entries and
// excluded folder names. Unreadable folders are skipped. A root whose
// contents another root's scan lists is not scanned twice.
func Scan(disk Disk, o Options) *Index {
	s := scanner{disk: disk, o: o, x: &Index{}}
	if len(o.Excluded) > 0 {
		s.excluded = make(map[string]struct{}, len(o.Excluded))
		for _, name := range o.Excluded {
			s.excluded[name] = struct{}{}
		}
	}
	if len(o.Packages) > 0 {
		s.packages = make(map[string]struct{}, len(o.Packages))
		for _, ext := range o.Packages {
			s.packages[strings.ToLower(ext)] = struct{}{}
		}
	}
	for _, root := range distinctRoots(disk, o) {
		if !s.walk(root) {
			break
		}
	}
	s.x.build()
	return s.x
}

func (x *Index) build() {
	n := len(x.entries)
	x.byPath = make(map[string]int, n)
	if n == 0 {
		return
	}
	x.nameMask = make([]uint64, n)
	x.pathCharMask = make([]uint64, n)
	x.pathBigramMask = make([]uint64, n)

	var buckets [128][]int32
	asciiCount := 0
	for i := range x.entries {
		e := &x.entries[i]
		x.byPath[e.osPath()] = i
		name := e.name()
		nm := match.CharMask(name)
		x.nameMask[i] = nm
		x.pathCharMask[i] = match.CharMask(e.path)
		x.pathBigramMask[i] = match.BigramMask(e.path)
		if nm&nonASCIIBit != 0 {
			x.nonASCII = append(x.nonASCII, int32(i))
			continue
		}
		asciiCount++
		if len(name) > 0 {
			b := asciiLower(name[0])
			buckets[b] = append(buckets[b], int32(i))
		} else {
			buckets[0] = append(buckets[0], int32(i))
		}
	}
	// Copy index-ordered first-char lists for a-z and 0-9 before sorting buckets.
	for b := byte('a'); b <= 'z'; b++ {
		if len(buckets[b]) > 0 {
			x.byFirst[b-'a'] = slices.Clone(buckets[b])
		}
	}
	for b := byte('0'); b <= '9'; b++ {
		if len(buckets[b]) > 0 {
			x.byFirst[26+b-'0'] = slices.Clone(buckets[b])
		}
	}
	x.byName = make([]int32, 0, asciiCount)
	entries := x.entries
	for b := range 128 {
		bucket := buckets[b]
		if len(bucket) == 0 {
			continue
		}
		if len(bucket) > 1 {
			slices.SortFunc(bucket, func(a, b int32) int {
				na, nb := entries[a].name(), entries[b].name()
				if c := compareLowerASCIIFrom1(na, nb); c != 0 {
					return c
				}
				return cmp.Compare(a, b)
			})
		}
		x.byName = append(x.byName, bucket...)
	}
}

type scanner struct {
	disk     Disk
	o        Options
	excluded map[string]struct{}
	packages map[string]struct{}
	x        *Index
}

// walk lists dir depth first, each folder before its contents. It returns
// false once the index is full.
func (s *scanner) walk(dir string) bool {
	children, err := s.disk.ReadDir(dir)
	if err != nil {
		return true
	}
	for _, child := range children {
		name := child.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		isDir := child.IsDir()
		if isDir && len(s.excluded) > 0 {
			if _, skip := s.excluded[name]; skip {
				continue
			}
		}
		path := join(dir, name)
		if s.o.Hidden != nil && s.o.Hidden(path) {
			continue
		}
		if len(s.x.entries) == Limit {
			s.x.Truncated = true
			return false
		}
		if child.Type()&fs.ModeSymlink != 0 {
			continue
		}
		// Pure ASCII paths are already valid UTF-8 and in NFC.
		if match.IsASCII(path) {
			s.x.entries = append(s.x.entries, entry{
				path:      path,
				nameStart: len(path) - len(name),
				isDir:     isDir,
			})
		} else if utf8.ValidString(path) {
			nfc := norm.NFC.String(path)
			e := entry{path: nfc, nameStart: strings.LastIndexByte(nfc, filepath.Separator) + 1, isDir: isDir}
			if nfc != path {
				e.original = path
			}
			s.x.entries = append(s.x.entries, e)
		}
		if isDir && !s.isPackage(name) && !s.walk(path) {
			return false
		}
	}
	return true
}

func (s *scanner) isPackage(name string) bool {
	if len(s.packages) == 0 {
		return false
	}
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return false
	}
	ext := name[dot+1:]
	if _, ok := s.packages[ext]; ok {
		return true
	}
	_, ok := s.packages[strings.ToLower(ext)]
	return ok
}

// Len is the number of entries.
func (x *Index) Len() int { return len(x.entries) }

// Contains reports whether the index lists path, as the OS spells it.
func (x *Index) Contains(path string) bool {
	_, ok := x.byPath[path]
	return ok
}

// Get is the result of the entry at path, as the OS spells it.
func (x *Index) Get(path string, ctx Context) (core.Result, bool) {
	i, ok := x.byPath[path]
	if !ok {
		return core.Result{}, false
	}
	return entryResult(&x.entries[i], ctx), true
}

// Search matches names; with two or more words or a separator, it also
// matches whole paths, so `project readme` finds project/README.md. The best
// limit come first.
func (x *Index) Search(m *match.Matcher, ctx Context, limit int) []core.Scored {
	if limit <= 0 || len(x.entries) == 0 {
		return nil
	}
	query := m.Query()
	topK := limit * 4

	var hits []match.Hit[int]
	if fast, ok := x.searchUniformPrefix(m, query, topK); ok {
		hits = fast
	} else {
		hits = x.searchFull(m, query, topK)
	}

	// Rank by match first, then apply usage to the best candidates only.
	for i := range hits {
		hits[i].Score += ctx.boost(id(x.entries[hits[i].Item].osPath()))
	}
	top := match.Top(hits, limit)
	out := make([]core.Scored, len(top))
	for i, hit := range top {
		out[i] = core.Scored{Score: hit.Score, Result: entryResult(&x.entries[hit.Item], ctx)}
	}
	return out
}

// searchUniformPrefix handles queries where every pure-ASCII prefix match has
// the same theoretical maximum score. When at least topK pure-ASCII prefix
// matches exist, no lower-tier match (WordPrefix, Fuzzy, or Path) can enter
// the topK pool, so we only inspect the prefix range and any non-ASCII names.
func (x *Index) searchUniformPrefix(m *match.Matcher, query string, topK int) ([]match.Hit[int], bool) {
	exactScore, prefixScore, ok := m.UniformASCIIPrefixScore()
	if !ok || len(x.byName) == 0 {
		return nil, false
	}
	lo, exactEnd, hi := x.prefixRange(query)
	if hi-lo < topK {
		return nil, false
	}

	var nonASCIIHits []match.Hit[int]
	for _, idx := range x.nonASCII {
		if score, ok := m.Name(x.entries[idx].name()); ok && score >= prefixScore {
			nonASCIIHits = append(nonASCIIHits, match.Hit[int]{Score: score, Item: int(idx)})
		}
	}

	exactCount := exactEnd - lo
	if exactCount >= topK {
		hits := make([]match.Hit[int], 0, topK+len(nonASCIIHits))
		for _, idx := range x.byName[lo : lo+topK] {
			hits = append(hits, match.Hit[int]{Score: exactScore, Item: int(idx)})
		}
		if len(nonASCIIHits) == 0 {
			return hits, true
		}
		hits = append(hits, nonASCIIHits...)
		return finishMerged(hits, topK), true
	}

	need := topK - exactCount
	var prefixIDs []int32
	if len(query) == 1 {
		if bucket := firstBucket(query[0]); bucket >= 0 {
			// byFirst[bucket] is already in ascending entry index order.
			prefixIDs = make([]int32, 0, need)
			for _, idx := range x.byFirst[bucket] {
				if len(x.entries[idx].name()) > 1 {
					prefixIDs = append(prefixIDs, idx)
					if len(prefixIDs) == need {
						break
					}
				}
			}
		}
	}
	if prefixIDs == nil {
		prefixIDs = smallestK(x.byName[exactEnd:hi], need)
	}

	hits := make([]match.Hit[int], 0, exactCount+len(prefixIDs)+len(nonASCIIHits))
	for _, idx := range x.byName[lo:exactEnd] {
		hits = append(hits, match.Hit[int]{Score: exactScore, Item: int(idx)})
	}
	for _, idx := range prefixIDs {
		hits = append(hits, match.Hit[int]{Score: prefixScore, Item: int(idx)})
	}
	if len(nonASCIIHits) == 0 {
		return hits, true
	}
	hits = append(hits, nonASCIIHits...)
	return finishMerged(hits, topK), true
}

func finishMerged(hits []match.Hit[int], topK int) []match.Hit[int] {
	slices.SortFunc(hits, func(a, b match.Hit[int]) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(a.Item, b.Item))
	})
	return hits[:min(len(hits), topK)]
}

func (x *Index) prefixRange(q string) (lo, exactEnd, hi int) {
	byName := x.byName
	entries := x.entries
	n := len(byName)
	lo, _ = slices.BinarySearchFunc(byName, q, func(idx int32, target string) int {
		return compareLowerASCII(entries[idx].name(), target)
	})
	if lo == n || !hasPrefixLowerASCII(entries[byName[lo]].name(), q) {
		return lo, lo, lo
	}
	// Exact matches sit contiguously at [lo, exactEnd) because shorter strings
	// sort before longer strings with the same prefix.
	exactEnd = lo
	if len(entries[byName[lo]].name()) == len(q) {
		rel, _ := slices.BinarySearchFunc(byName[lo:], len(q), func(idx int32, qlen int) int {
			name := entries[idx].name()
			if len(name) == qlen && hasPrefixLowerASCII(name, q) {
				return -1
			}
			return 1
		})
		exactEnd = lo + rel
	}
	relHi, _ := slices.BinarySearchFunc(byName[exactEnd:], q, func(idx int32, target string) int {
		if hasPrefixLowerASCII(entries[idx].name(), target) {
			return -1
		}
		return 1
	})
	hi = exactEnd + relHi
	return lo, exactEnd, hi
}

func (x *Index) searchFull(m *match.Matcher, query string, topK int) []match.Hit[int] {
	var paths *match.Matcher
	var pathQMask, pathQBigram uint64
	if strings.ContainsAny(query, " /\\") {
		paths = pathMatcher(query, filepath.Separator)
		pathQMask = paths.CharMask()
		pathQBigram = paths.BigramMask()
	}
	qMask := m.CharMask()
	tk := match.NewTopK[int](topK)
	entries := x.entries
	nameMasks := x.nameMask

	if paths == nil {
		for i, nm := range nameMasks {
			if nm&qMask != qMask {
				continue
			}
			var score uint32
			var ok bool
			if nm&nonASCIIBit == 0 {
				score, ok = m.NameASCII(entries[i].name())
			} else {
				score, ok = m.Name(entries[i].name())
			}
			if ok {
				tk.Push(score, i)
			}
		}
		return tk.Finish()
	}

	pathMasks := x.pathCharMask
	pathBigrams := x.pathBigramMask
	sameMask := pathQMask == qMask
	for i := range nameMasks {
		if sameMask && pathMasks[i]&qMask != qMask {
			continue
		}
		var score uint32
		var ok bool
		if nm := nameMasks[i]; nm&qMask == qMask {
			if nm&nonASCIIBit == 0 {
				score, ok = m.NameASCII(entries[i].name())
			} else {
				score, ok = m.Name(entries[i].name())
			}
		}
		// paths.Words always scores below WordPrefix (500); check masks first
		// and skip once the topK pool is full of matches at or above that.
		if !ok {
			pm := pathMasks[i]
			if (sameMask || pm&pathQMask == pathQMask) && pathBigrams[i]&pathQBigram == pathQBigram && tk.MinScore() < match.WordPrefix-1 {
				if pm&nonASCIIBit == 0 {
					score, ok = paths.WordsASCII(entries[i].path)
				} else {
					score, ok = paths.Words(entries[i].path)
				}
			}
		}
		if ok {
			tk.Push(score, i)
		}
	}
	return tk.Finish()
}

// smallestK returns the k smallest values in slice, sorted ascending.
func smallestK(slice []int32, k int) []int32 {
	if k <= 0 {
		return nil
	}
	if len(slice) <= k {
		out := slices.Clone(slice)
		slices.Sort(out)
		return out
	}
	h := make([]int32, k)
	copy(h, slice[:k])
	for i := k/2 - 1; i >= 0; i-- {
		siftDownMax32(h, i)
	}
	maxVal := h[0]
	for _, v := range slice[k:] {
		if v < maxVal {
			h[0] = v
			siftDownMax32(h, 0)
			maxVal = h[0]
		}
	}
	slices.Sort(h)
	return h
}

func siftDownMax32(h []int32, i int) {
	n := len(h)
	for {
		left := 2*i + 1
		if left >= n {
			return
		}
		largest := left
		if right := left + 1; right < n && h[right] > h[left] {
			largest = right
		}
		if h[largest] <= h[i] {
			return
		}
		h[i], h[largest] = h[largest], h[i]
		i = largest
	}
}

func firstBucket(b byte) int {
	switch {
	case 'a' <= b && b <= 'z':
		return int(b - 'a')
	case '0' <= b && b <= '9':
		return 26 + int(b-'0')
	}
	return -1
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

func compareLowerASCIIFrom1(a, b string) int {
	n := min(len(a), len(b))
	for i := 1; i < n; i++ {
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

// pathMatcher matches whole paths. Users type `/` between folders on every
// OS, so it becomes the path separator (`\` on Windows).
func pathMatcher(query string, separator rune) *match.Matcher {
	return match.New(strings.ReplaceAll(query, "/", string(separator)))
}

// Lists reports whether a scan of roots lists path: nothing on the way is
// hidden (a name that starts with a dot, or hidden says so), and no folder
// on the way is excluded or a package. The last part may be a file with an
// excluded name (isDir is false), or a package itself. The caller reads the
// disk for isDir and hidden.
func Lists(path string, isDir bool, roots, excluded, packages []string, hidden func(path string) bool) bool {
	for _, root := range roots {
		rest, ok := under(path, root)
		if !ok {
			continue
		}
		walked := root
		listed := true
		for i, name := range rest {
			walked = join(walked, name)
			parent := i+1 < len(rest)
			folder := parent || isDir
			if strings.HasPrefix(name, ".") || folder && slices.Contains(excluded, name) ||
				parent && isPackage(name, packages) || hidden != nil && hidden(walked) {
				listed = false
				break
			}
		}
		if listed {
			return true
		}
	}
	return false
}

// distinctRoots drops roots whose contents a scan of another root already
// lists, so nothing is scanned twice and nothing is missed. Roots are
// compared by real path: the walk follows a root that is a link but no link
// inside it, so ~/Dropbox, a link to a folder under ~/Library, is covered by
// ~ while a link to another disk is not.
func distinctRoots(disk Disk, o Options) []string {
	type root struct{ real, folder string }
	var roots []root
	for _, folder := range o.Roots {
		if real, ok := disk.RealDir(folder); ok {
			roots = append(roots, root{real, folder})
		}
	}
	slices.SortFunc(roots, func(a, b root) int {
		if c := comparePaths(a.real, b.real); c != 0 {
			return c
		}
		return comparePaths(a.folder, b.folder)
	})
	roots = slices.CompactFunc(roots, func(a, b root) bool { return a.real == b.real })
	var kept, distinct []string
	for _, r := range roots {
		covered := !isPackage(base(r.real), o.Packages) && Lists(r.real, true, kept, o.Excluded, o.Packages, o.Hidden)
		if !covered {
			kept = append(kept, r.real)
			distinct = append(distinct, r.folder)
		}
	}
	return distinct
}

// isPackage reports whether a name has one of the package extensions. A
// name like ".app" has no extension.
func isPackage(name string, packages []string) bool {
	dot := strings.LastIndexByte(name, '.')
	if dot <= 0 {
		return false
	}
	return slices.ContainsFunc(packages, func(p string) bool { return strings.EqualFold(name[dot+1:], p) })
}

func isSeparator(c byte) bool { return c == '/' || c == filepath.Separator }

// join appends a name to a folder path with one separator.
func join(dir, name string) string {
	if dir == "" || isSeparator(dir[len(dir)-1]) {
		return dir + name
	}
	return dir + string(filepath.Separator) + name
}

// parts splits a path into its volume, its root, and its names, as Rust's
// Path::components does, so "/a/b/" and "/a//b" are the same path.
func parts(path string) []string {
	volume := filepath.VolumeName(path)
	rest := path[len(volume):]
	var out []string
	if volume != "" {
		out = append(out, volume)
	}
	if rest != "" && isSeparator(rest[0]) {
		out = append(out, string(filepath.Separator))
	}
	for i, name := range strings.FieldsFunc(rest, func(r rune) bool { return r < utf8.RuneSelf && isSeparator(byte(r)) }) {
		if name != "." || i == 0 && len(out) == 0 {
			out = append(out, name)
		}
	}
	return out
}

func comparePaths(a, b string) int { return slices.Compare(parts(a), parts(b)) }

// under returns the names that follow root in path.
func under(path, root string) ([]string, bool) {
	p, r := parts(path), parts(root)
	if len(p) < len(r) || !slices.Equal(p[:len(r)], r) {
		return nil, false
	}
	return p[len(r):], true
}

// base is the last name in a path, or "" when it has none.
func base(path string) string {
	p := parts(path)
	if len(p) == 0 {
		return ""
	}
	last := p[len(p)-1]
	if last == ".." || last == string(filepath.Separator) || last == filepath.VolumeName(path) {
		return ""
	}
	return last
}

// parent is the folder that holds path, or "" for a root or a bare name.
func parent(path string) string {
	dir := filepath.Dir(path)
	if dir == path || dir == "." {
		return ""
	}
	return dir
}

// DisplayPath shows a path in NFC, with the home folder as "~".
func DisplayPath(path, home string) string {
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

func id(path string) core.ID { return core.SourceFile.ID(path) }

func entryResult(e *entry, ctx Context) core.Result {
	path := e.osPath()
	title := e.name()
	if title == "" {
		title = path
	}
	kind, symbol := core.KindFile, core.SymbolFile
	if e.isDir {
		kind, symbol = core.KindFolder, core.SymbolFolder
	}
	icon := core.SymbolIcon(symbol)
	if nativeIcons {
		icon = core.FileIcon(path)
	}
	resultID := id(path)
	pinned := ctx.pinned(resultID)
	pin := core.Do("Pin", core.Pin{ID: resultID})
	if pinned {
		pin = core.Do("Unpin", core.Unpin{ID: resultID})
	}
	// Reserve 3 extra slots for search.decorate (alias, hotkey, hide).
	actions := make([]core.ResultAction, 4, 7)
	actions[0] = core.Do("Open", core.Open{Path: path})
	actions[1] = core.Do("Show in "+fileManager, core.Reveal{Path: path})
	actions[2] = core.Do("Copy Path", core.Copy{Text: path})
	actions[3] = pin
	var dir string
	if e.original == "" && e.nameStart > 1 && e.path[e.nameStart-1] == filepath.Separator && e.path[e.nameStart-2] != filepath.Separator && e.path[e.nameStart-2] != ':' {
		dir = e.path[:e.nameStart-1]
	} else {
		dir = parent(path)
	}
	return core.Result{
		ID:       resultID,
		Kind:     kind,
		Title:    title,
		Subtitle: DisplayPath(dir, ctx.Home),
		Icon:     icon,
		Actions:  actions,
		Pinned:   pinned,
	}
}

// FoundResult is a file or folder that Spotlight found outside the index.
// It has no Pin: a pin resolves only through the index.
func FoundResult(path string, isDir bool, home string) core.Result {
	title := base(path)
	if !match.IsASCII(title) {
		title = norm.NFC.String(title)
	}
	if title == "" {
		title = path
	}
	kind, symbol := core.KindFile, core.SymbolFile
	if isDir {
		kind, symbol = core.KindFolder, core.SymbolFolder
	}
	icon := core.SymbolIcon(symbol)
	if nativeIcons {
		icon = core.FileIcon(path)
	}
	return core.Result{
		ID:       id(path),
		Kind:     kind,
		Title:    title,
		Subtitle: DisplayPath(parent(path), home),
		Icon:     icon,
		Actions: []core.ResultAction{
			core.Do("Open", core.Open{Path: path}),
			core.Do("Show in "+fileManager, core.Reveal{Path: path}),
			core.Do("Copy Path", core.Copy{Text: path}),
		},
	}
}

// FoundPaths are the paths that Spotlight searches returned, newest last.
// TinyDash offered them, so Open and Reveal accept them like indexed ones.
type FoundPaths struct {
	paths []string
}

// Remember adds a path as the newest, dropping the oldest past FoundLimit.
func (f *FoundPaths) Remember(path string) {
	f.paths = slices.DeleteFunc(f.paths, func(known string) bool { return known == path })
	if len(f.paths) >= FoundLimit {
		f.paths = slices.Delete(f.paths, 0, 1)
	}
	f.paths = append(f.paths, path)
}

// Contains reports whether a search returned path.
func (f *FoundPaths) Contains(path string) bool { return slices.Contains(f.paths, path) }
