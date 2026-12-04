// Package emoji finds emoji by English name, GitHub shortcode, and CLDR
// keywords in the languages the user chose.
package emoji

import (
	"cmp"
	"embed"
	"slices"
	"strings"

	"github.com/jewei/tinydash/internal/core"
	"github.com/jewei/tinydash/internal/match"
)

// Language is an extra keyword language. English names and shortcodes are
// always on.
type Language string

const (
	Chinese Language = "zh" // Simplified
	Malay   Language = "ms"
	Spanish Language = "es"
)

const (
	nonASCIIBit  uint64 = 1 << 63
	aliasPenalty uint32 = 100
)

// The CLDR tables that scripts/emoji-data.ts writes: per row, the emoji, its
// short name, then related keywords, tab-separated.
//
//go:embed data/*.tsv
var tables embed.FS

// emoji is one row of the catalog (catalog.go).
type emoji struct {
	glyph      string
	name       string
	shortcodes []string
	tones      tones
}

// tones places an emoji among its skin-tone variants: the catalog index of
// the default-tone one, how many there are, and its offset from that one.
// A zero count means skin tones do not apply.
type tones struct {
	base, count, offset int
}

// SkinTone is the tone results show: 0 is the default (yellow), 1 to 5 go
// from light to dark.
type SkinTone uint8

// Context is how one search ranks and shows its results.
type Context struct {
	Personal core.Personal
	SkinTone SkinTone
}

func (c Context) boost(id core.ID) uint32 {
	if c.Personal == nil {
		return 0
	}
	return c.Personal.Boost(id)
}

func (c Context) pinned(id core.ID) bool { return c.Personal != nil && c.Personal.Pinned(id) }

type entry struct {
	emoji      int // catalog index
	names      []string
	nameMasks  []uint64
	keywords   []string
	kwMasks    []uint64
	aliasesOr  uint64
	keywordsOr uint64
}

// Index is the searchable catalog: default-tone emoji only, in catalog order.
type Index struct {
	entries []entry
	// anyMask[i] is the OR of CharMask across the emoji's English name,
	// shortcodes/localized names, and keywords.
	anyMask []uint64
	// baseNameMask[i] is CharMask(catalog[entries[i].emoji].name).
	baseNameMask []uint64
	// byFirst[b] holds entry indices that have a name, shortcode, or keyword
	// starting with ASCII alphanumeric bucket b (a-z, 0-9), in catalog order.
	byFirst [36][]int32
	// nonASCII holds entry indices that have any non-ASCII name, shortcode,
	// or keyword, in catalog order.
	nonASCII []int32
}

// Precomputed per-catalog metadata so Search and NewIndex avoid repeated work.
var (
	catalogIDs = func() []core.ID {
		out := make([]core.ID, len(catalog))
		for i, e := range catalog {
			out[i] = core.SourceEmoji.ID(e.glyph)
		}
		return out
	}()
	catalogTitles = func() []string {
		out := make([]string, len(catalog))
		for i, e := range catalog {
			title := e.name
			if title != "" && title[0] < 0x80 {
				title = strings.ToUpper(title[:1]) + title[1:]
			}
			out[i] = title
		}
		return out
	}()
	catalogSubtitles = func() []string {
		out := make([]string, len(catalog))
		for i, e := range catalog {
			if len(e.shortcodes) > 0 {
				out[i] = ":" + e.shortcodes[0] + ":"
			}
		}
		return out
	}()
	catalogNameMasks = func() []uint64 {
		out := make([]uint64, len(catalog))
		for i, e := range catalog {
			out[i] = match.CharMask(e.name)
		}
		return out
	}()
)

// NewIndex builds the index with keywords in the given languages; a
// language without a table adds nothing.
func NewIndex(languages ...Language) *Index {
	entries := make([]entry, 0, len(catalog))
	position := make(map[int]int, len(catalog))
	for i, e := range catalog {
		if e.tones.count == 0 || e.tones.offset == 0 {
			position[i] = len(entries)
			entries = append(entries, entry{emoji: i, names: slices.Clone(e.shortcodes)})
		}
	}
	for _, language := range languages {
		table, err := tables.ReadFile("data/" + string(language) + ".tsv")
		if err != nil {
			continue
		}
		for row := range strings.Lines(string(table)) {
			fields := strings.Split(strings.TrimSuffix(row, "\n"), "\t")
			found, ok := lookup(fields[0])
			if !ok {
				continue
			}
			i, ok := position[found]
			if !ok {
				continue
			}
			e := &entries[i]
			if len(fields) > 1 && fields[1] != "" {
				e.names = append(e.names, fields[1])
			}
			if len(fields) > 2 {
				e.keywords = append(e.keywords, fields[2:]...)
			}
		}
	}
	anyMask := make([]uint64, len(entries))
	baseNameMask := make([]uint64, len(entries))
	var byFirst [36][]int32
	var nonASCII []int32
	addFirst := func(seen *uint64, s string) {
		if s == "" {
			return
		}
		if b := firstBucket(s[0]); b >= 0 {
			*seen |= uint64(1) << b
		}
	}
	for i := range entries {
		e := &entries[i]
		bm := catalogNameMasks[e.emoji]
		baseNameMask[i] = bm
		var firstBits uint64
		addFirst(&firstBits, catalog[e.emoji].name)
		if len(e.names) > 0 {
			e.nameMasks = make([]uint64, len(e.names))
			for j, n := range e.names {
				nm := match.CharMask(n)
				e.nameMasks[j] = nm
				e.aliasesOr |= nm
				addFirst(&firstBits, n)
			}
		}
		if len(e.keywords) > 0 {
			e.kwMasks = make([]uint64, len(e.keywords))
			for j, k := range e.keywords {
				km := match.CharMask(k)
				e.kwMasks[j] = km
				e.keywordsOr |= km
				addFirst(&firstBits, k)
			}
		}
		am := bm | e.aliasesOr | e.keywordsOr
		anyMask[i] = am
		if am&nonASCIIBit != 0 {
			nonASCII = append(nonASCII, int32(i))
		}
		for b := range 36 {
			if firstBits&(uint64(1)<<b) != 0 {
				byFirst[b] = append(byFirst[b], int32(i))
			}
		}
	}
	return &Index{entries: entries, anyMask: anyMask, baseNameMask: baseNameMask, byFirst: byFirst, nonASCII: nonASCII}
}

func firstBucket(b byte) int {
	switch {
	case 'a' <= b && b <= 'z':
		return int(b - 'a')
	case 'A' <= b && b <= 'Z':
		return int(b - 'A')
	case '0' <= b && b <= '9':
		return 26 + int(b-'0')
	}
	return -1
}

// lookup finds an emoji by its glyph, in any form emojis::get accepts.
func lookup(glyph string) (int, bool) {
	if i, ok := glyphs[glyph]; ok {
		return i, true
	}
	i, ok := variants[glyph]
	return i, ok
}

var glyphs = func() map[string]int {
	m := make(map[string]int, len(catalog))
	for i, e := range catalog {
		m[e.glyph] = i
	}
	return m
}()

// Search ranks the emoji that match the query; the best limit come first.
func (x *Index) Search(m *match.Matcher, ctx Context, limit int) []core.Scored {
	if limit <= 0 || len(x.entries) == 0 {
		return nil
	}
	// Results show shortcodes as `:rocket:`; typing that form, or just the
	// opening colon, matches like `rocket`.
	if code, ok := strings.CutPrefix(m.Query(), ":"); ok {
		code = strings.TrimSuffix(code, ":")
		if code != "" {
			m = match.New(code)
		}
	}
	qMask := m.CharMask()
	tk := match.NewTopK[int](limit)
	anyMasks := x.anyMask
	entries := x.entries

	// Fast prefix path for single-char queries: any non-prefix match (even with
	// maximum usage boost of 1,000) scores at most 1,999. For a 1-char query
	// like "s", byFirst[b] holds every emoji that can reach >= 2,000 (except
	// non-ASCII entries), so scanning only byFirst[b] + nonASCII avoids scanning
	// the entire catalog when limit hits >= 2,000 are found.
	done := false
	if q := m.Query(); m.IsASCII() && len(q) == 1 {
		if b := firstBucket(q[0]); b >= 0 && len(x.byFirst[b]) >= limit {
			// Merge x.byFirst[b] and x.nonASCII in ascending entry index order so
			// ties keep exact catalog order.
			a, c := x.byFirst[b], x.nonASCII
			ia, ic := 0, 0
			for ia < len(a) || ic < len(c) {
				var idx int32
				switch {
				case ic >= len(c):
					idx = a[ia]
					ia++
				case ia >= len(a):
					idx = c[ic]
					ic++
				case a[ia] < c[ic]:
					idx = a[ia]
					ia++
				case c[ic] < a[ia]:
					idx = c[ic]
					ic++
				default:
					idx = a[ia]
					ia++
					ic++
				}
				if anyMasks[idx]&qMask != qMask {
					continue
				}
				if total, ok := x.scoreEntry(int(idx), m, ctx, qMask); ok {
					tk.Push(total, entries[idx].emoji)
				}
			}
			if tk.Full() && tk.MinScore() >= 2000 {
				done = true
			} else {
				tk = match.NewTopK[int](limit)
			}
		}
	}

	if !done {
		for i, am := range anyMasks {
			if am&qMask != qMask {
				continue
			}
			if total, ok := x.scoreEntry(i, m, ctx, qMask); ok {
				tk.Push(total, entries[i].emoji)
			}
		}
	}

	top := tk.Finish()
	out := make([]core.Scored, len(top))
	for i, hit := range top {
		out[i] = core.Scored{Score: hit.Score, Result: result(hit.Item, ctx)}
	}
	return out
}

func (x *Index) scoreEntry(i int, m *match.Matcher, ctx Context, qMask uint64) (uint32, bool) {
	e := &x.entries[i]
	var score uint32
	var ok bool
	if bm := x.baseNameMask[i]; bm&qMask == qMask {
		if bm&nonASCIIBit == 0 {
			score, ok = m.NameASCII(catalog[e.emoji].name)
		} else {
			score, ok = m.Name(catalog[e.emoji].name)
		}
	}
	if e.aliasesOr&qMask == qMask {
		for j, nm := range e.nameMasks {
			if nm&qMask != qMask {
				continue
			}
			var s uint32
			var matched bool
			if nm&nonASCIIBit == 0 {
				s, matched = m.NameASCII(e.names[j])
			} else {
				s, matched = m.Name(e.names[j])
			}
			if matched {
				s = max(s, aliasPenalty) - aliasPenalty
				if !ok || s > score {
					score, ok = s, true
				}
			}
		}
	}
	if e.keywordsOr&qMask == qMask {
		var keyword uint32
		found := false
		for j, km := range e.kwMasks {
			if km&qMask != qMask {
				continue
			}
			var s uint32
			var matched bool
			if km&nonASCIIBit == 0 {
				s, matched = m.NameASCII(e.keywords[j])
			} else {
				s, matched = m.Name(e.keywords[j])
			}
			if matched && (!found || s > keyword) {
				keyword, found = s, true
			}
		}
		if found {
			keyword = max(keyword, match.KeywordPenalty) - match.KeywordPenalty
			if !ok || keyword > score {
				score, ok = keyword, true
			}
		}
	}
	if !ok {
		return 0, false
	}
	return score + ctx.boost(catalogIDs[e.emoji]), true
}

// Browse lists the most used emoji first, then the catalog.
func (x *Index) Browse(ctx Context, limit int) []core.Result {
	var used, rest []int
	for _, e := range x.entries {
		if ctx.boost(catalogIDs[e.emoji]) > 0 {
			used = append(used, e.emoji)
		} else {
			rest = append(rest, e.emoji)
		}
	}
	slices.SortStableFunc(used, func(a, b int) int { return cmp.Compare(ctx.boost(catalogIDs[b]), ctx.boost(catalogIDs[a])) })
	out := make([]core.Result, 0, min(limit, len(used)+len(rest)))
	for _, e := range used {
		if len(out) == limit {
			return out
		}
		out = append(out, result(e, ctx))
	}
	for _, e := range rest {
		if len(out) == limit {
			break
		}
		out = append(out, result(e, ctx))
	}
	return out
}

// Get is the result of an emoji in any of its forms or skin tones.
func (x *Index) Get(glyph string, ctx Context) (core.Result, bool) {
	i, ok := lookup(glyph)
	if !ok {
		return core.Result{}, false
	}
	return result(base(i), ctx), true
}

// base is the default-tone emoji: pins and usage use it, so they survive a
// change of skin tone.
func base(i int) int {
	if catalog[i].tones.count == 0 {
		return i
	}
	return catalog[i].tones.base
}

func toned(i int, tone SkinTone) int {
	t := catalog[i].tones
	if tone < 1 || tone > 5 || int(tone) >= t.count {
		return i
	}
	return t.base + int(tone)
}

func result(i int, ctx Context) core.Result {
	resultID := catalogIDs[i]
	ti := toned(i, ctx.SkinTone)
	shown := catalog[ti]
	pin := core.Do("Pin", core.Pin{ID: resultID})
	pinned := ctx.pinned(resultID)
	if pinned {
		pin = core.Do("Unpin", core.Unpin{ID: resultID})
	}
	actions := make([]core.ResultAction, 2, 5)
	actions[0] = core.Do("Copy Emoji", core.Copy{Text: shown.glyph})
	actions[1] = pin
	return core.Result{
		ID:       resultID,
		Kind:     core.KindEmoji,
		Title:    catalogTitles[ti],
		Subtitle: catalogSubtitles[i],
		Icon:     core.EmojiIcon(shown.glyph),
		Actions:  actions,
		Pinned:   pinned,
	}
}
