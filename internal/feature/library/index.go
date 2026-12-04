package library

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"

	"github.com/jewei/tinydash/internal/core"
	"github.com/jewei/tinydash/internal/match"
)

// Context is how one search ranks and shows its results.
type Context struct {
	Personal core.Personal
}

func (c Context) boost(id core.ID) uint32 {
	if c.Personal == nil {
		return 0
	}
	return c.Personal.Boost(id)
}

func (c Context) pinned(id core.ID) bool { return c.Personal != nil && c.Personal.Pinned(id) }

// Index is the saved items: snippets first, then quicklinks, each by name.
type Index struct {
	items             []Item
	ids               []core.ID
	masks             []uint64
	byID              map[int64]int
	byQueryKeyword    map[string]int
	hasQueryFallbacks bool
}

// NewIndex puts names and keywords into NFC, also for items saved before
// Validated did that, and sorts the items.
func NewIndex(items []Item) *Index {
	sorted := make([]Item, len(items))
	for i, it := range items {
		if !match.IsASCII(it.Name) {
			it.Name = norm.NFC.String(it.Name)
		}
		if !match.IsASCII(it.Keyword) {
			it.Keyword = norm.NFC.String(it.Keyword)
		}
		sorted[i] = it
	}
	slices.SortStableFunc(sorted, func(a, b Item) int {
		return cmp.Or(cmp.Compare(rank(a.Kind), rank(b.Kind)), cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)))
	})
	n := len(sorted)
	x := &Index{
		items: sorted,
		ids:   make([]core.ID, n),
		masks: make([]uint64, n),
		byID:  make(map[int64]int, n),
	}
	for i := range sorted {
		it := &sorted[i]
		x.ids[i] = it.resultID()
		m := match.CharMask(it.Name)
		if it.Keyword != "" {
			m |= match.CharMask(it.Keyword)
		}
		x.masks[i] = m
		if _, exists := x.byID[it.ID]; !exists {
			x.byID[it.ID] = i
		}
		if it.TakesQuery() {
			if x.byQueryKeyword == nil {
				x.byQueryKeyword = map[string]int{}
			}
			if _, exists := x.byQueryKeyword[it.Keyword]; !exists {
				x.byQueryKeyword[it.Keyword] = i
			}
		}
		if it.Kind == KindQuicklink && strings.Contains(it.Text, "{query}") {
			x.hasQueryFallbacks = true
		}
	}
	return x
}

func rank(k Kind) int {
	if k == KindQuicklink {
		return 1
	}
	return 0
}

// Items lists the items in index order.
func (x *Index) Items() []Item { return x.items }

// Find is the saved item with this ID.
func (x *Index) Find(id int64) (Item, bool) {
	i, ok := x.byID[id]
	if !ok {
		return Item{}, false
	}
	return x.items[i], true
}

// CheckKind refuses to change a saved item between snippet and quicklink:
// its result ID would change, and its pins, aliases, hidden rows, and hotkey
// would stay with the old one.
func (x *Index) CheckKind(it Item) error {
	if saved, ok := x.Find(it.ID); ok && saved.Kind != it.Kind {
		return errors.New("A snippet cannot become a quicklink, or a quicklink a snippet. Add a new item instead.")
	}
	return nil
}

// CheckKeyword refuses a keyword that another item already has: only one
// of them could answer it.
func (x *Index) CheckKeyword(it Item) error {
	if it.Keyword == "" {
		return nil
	}
	for _, other := range x.items {
		if other.ID != it.ID && other.Keyword == it.Keyword {
			return fmt.Errorf("The keyword “%s” is used by %s. Choose another keyword.", it.Keyword, other.Name)
		}
	}
	return nil
}

// Search ranks the items whose name or keyword matches; the best limit
// come first.
func (x *Index) Search(m *match.Matcher, ctx Context, limit int) []core.Scored {
	if limit <= 0 || len(x.items) == 0 {
		return nil
	}
	qMask := m.CharMask()
	tk := match.NewTopK[*Item](limit)
	for i := range x.items {
		if x.masks[i]&qMask != qMask {
			continue
		}
		it := &x.items[i]
		var score uint32
		var ok bool
		if it.Keyword != "" {
			score, ok = m.Best(it.Name, it.Keyword)
		} else {
			score, ok = m.Name(it.Name)
		}
		if ok {
			tk.Push(score+ctx.boost(x.ids[i]), it)
		}
	}
	top := tk.Finish()
	out := make([]core.Scored, len(top))
	for i, hit := range top {
		out[i] = core.Scored{Score: hit.Score, Result: result(hit.Item, "", ctx)}
	}
	return out
}

// Browse lists every item.
func (x *Index) Browse(ctx Context) []core.Result {
	out := make([]core.Result, len(x.items))
	for i := range x.items {
		out[i] = result(&x.items[i], "", ctx)
	}
	return out
}

// Get is the result of the item with this ID.
func (x *Index) Get(id int64, ctx Context) (core.Result, bool) {
	it, ok := x.Find(id)
	if !ok {
		return core.Result{}, false
	}
	return result(&it, "", ctx), true
}

// Fallbacks are the quicklinks with {query} that can open the whole query,
// most used first, for the end of an All search.
func (x *Index) Fallbacks(query string, ctx Context, now time.Time, home string) []core.Result {
	if !x.hasQueryFallbacks {
		return nil
	}
	var links []*Item
	for i := range x.items {
		it := &x.items[i]
		if it.Kind != KindQuicklink || !strings.Contains(it.Text, "{query}") {
			continue
		}
		if _, err := QuicklinkTarget(it.Text, query, now, home, nil); err == nil {
			links = append(links, it)
		}
	}
	// Stable, so equally used links keep their name order.
	slices.SortStableFunc(links, func(a, b *Item) int { return cmp.Compare(ctx.boost(b.resultID()), ctx.boost(a.resultID())) })
	out := make([]core.Result, len(links))
	for i, it := range links {
		out[i] = answer(it, query)
	}
	return out
}

// KeywordAnswer runs `keyword text` for a quicklink, or a snippet with
// {query}, whose keyword is the first word.
func (x *Index) KeywordAnswer(query string) (core.Result, bool) {
	if len(x.byQueryKeyword) == 0 {
		return core.Result{}, false
	}
	at := strings.IndexFunc(query, unicode.IsSpace)
	if at < 0 {
		return core.Result{}, false
	}
	keyword, text := match.Normalize(query[:at]), strings.TrimSpace(query[at:])
	if i, ok := x.byQueryKeyword[keyword]; ok {
		return answer(&x.items[i], text), true
	}
	return core.Result{}, false
}

// answer runs an item with the typed text. It has no Pin: a pin keeps the
// item, not the text.
func answer(it *Item, query string) core.Result {
	r := result(it, query, Context{})
	r.Actions = r.Actions[:1]
	return r
}

func result(it *Item, query string, ctx Context) core.Result {
	id := it.resultID()
	var r core.Result
	switch it.Kind {
	case KindQuicklink:
		subtitle := it.Text
		if query != "" {
			subtitle = strings.ReplaceAll(it.Text, "{query}", query)
		}
		r = core.Result{
			Kind: core.KindQuicklink, Subtitle: subtitle, Icon: core.SymbolIcon(core.SymbolLink),
			Actions: []core.ResultAction{core.Do("Open Quicklink", core.OpenQuicklink{ID: it.ID, Query: query})},
		}
	default:
		line, _, _ := strings.Cut(it.Text, "\n")
		line = strings.TrimSuffix(line, "\r")
		if query != "" {
			line = strings.ReplaceAll(line, "{query}", query)
		}
		r = core.Result{
			Kind: core.KindSnippet, Subtitle: firstChars(line, 80), Icon: core.SymbolIcon(core.SymbolSnippet),
			Actions: []core.ResultAction{core.Do("Copy Snippet", core.CopySnippet{ID: it.ID, Query: query})},
		}
	}
	r.ID = id
	r.Title = it.Name
	if query != "" {
		r.Title = it.Name + ": " + query
	}
	r.Pinned = ctx.pinned(id)
	if r.Pinned {
		r.Actions = append(r.Actions, core.Do("Unpin", core.Unpin{ID: id}))
	} else {
		r.Actions = append(r.Actions, core.Do("Pin", core.Pin{ID: id}))
	}
	return r
}

func firstChars(s string, n int) string {
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}
