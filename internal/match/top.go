package match

import (
	"cmp"
	"slices"
)

// Hit is an item with its score: higher ranks first.
type Hit[T any] struct {
	Score uint32
	Item  T
}

// Top keeps the limit best hits, best first. Equal scores keep the order
// they came in, so ties rank the same way on every search. It is the
// first limit hits of a stable sort, without sorting them all: a short
// query matches most of 55,000 names, and only the best few are shown.
func Top[T any](hits []Hit[T], limit int) []Hit[T] {
	if limit <= 0 {
		return hits[:0]
	}
	if len(hits) <= limit {
		slices.SortStableFunc(hits, func(a, b Hit[T]) int { return cmp.Compare(b.Score, a.Score) })
		return hits
	}
	// at holds the positions of the best limit hits so far, as a min-heap
	// with the worst hit at index 0. Of two equal scores the later one is
	// worse, so a later tie never displaces an earlier hit.
	at := make([]int, limit)
	for i := range limit {
		at[i] = i
	}
	for i := limit/2 - 1; i >= 0; i-- {
		siftDownAt(hits, at, i)
	}
	minScore := hits[at[0]].Score
	for i := limit; i < len(hits); i++ {
		if hits[i].Score > minScore {
			at[0] = i
			siftDownAt(hits, at, 0)
			minScore = hits[at[0]].Score
		}
	}
	slices.SortFunc(at, func(a, b int) int {
		return cmp.Or(cmp.Compare(hits[b].Score, hits[a].Score), cmp.Compare(a, b))
	})
	out := make([]Hit[T], limit)
	for i, pos := range at {
		out[i] = hits[pos]
	}
	return out
}

func worseAt[T any](hits []Hit[T], a, b int) bool {
	sa, sb := hits[a].Score, hits[b].Score
	return sa < sb || (sa == sb && a > b)
}

func siftDownAt[T any](hits []Hit[T], at []int, i int) {
	n := len(at)
	for {
		left := 2*i + 1
		if left >= n {
			return
		}
		smallest := left
		if right := left + 1; right < n && worseAt(hits, at[right], at[left]) {
			smallest = right
		}
		if !worseAt(hits, at[smallest], at[i]) {
			return
		}
		at[i], at[smallest] = at[smallest], at[i]
		i = smallest
	}
}

// rankedHit pairs a Hit with its arrival order for streaming TopK selection.
type rankedHit[T any] struct {
	score uint32
	seq   int
	item  T
}

// TopK keeps the best limit hits pushed to it in order, without buffering
// every matching item. Equal scores keep their push order.
type TopK[T any] struct {
	limit     int
	seq       int
	minScore  uint32
	heapBuilt bool
	items     []rankedHit[T]
}

// NewTopK creates a streaming top-k selector for up to limit hits.
func NewTopK[T any](limit int) TopK[T] {
	return TopK[T]{limit: limit}
}

// Full reports whether limit hits have been accepted.
func (t *TopK[T]) Full() bool { return t.limit > 0 && len(t.items) >= t.limit }

// MinScore is the lowest score currently in a full TopK (0 when not full).
func (t *TopK[T]) MinScore() uint32 {
	if !t.Full() {
		return 0
	}
	if !t.heapBuilt {
		t.buildHeap()
	}
	return t.minScore
}

// Push records a hit. Once full, any hit with score <= MinScore is ignored
// in O(1) without touching the heap.
func (t *TopK[T]) Push(score uint32, item T) {
	if t.limit <= 0 {
		return
	}
	seq := t.seq
	t.seq++
	if len(t.items) < t.limit {
		if t.items == nil {
			t.items = make([]rankedHit[T], 0, min(t.limit, 64))
		}
		t.items = append(t.items, rankedHit[T]{score: score, seq: seq, item: item})
		return
	}
	if !t.heapBuilt {
		t.buildHeap()
	}
	if score <= t.minScore {
		return
	}
	t.items[0] = rankedHit[T]{score: score, seq: seq, item: item}
	t.siftDown(0)
	t.minScore = t.items[0].score
}

func (t *TopK[T]) buildHeap() {
	for i := len(t.items)/2 - 1; i >= 0; i-- {
		t.siftDown(i)
	}
	t.minScore = t.items[0].score
	t.heapBuilt = true
}

func (t *TopK[T]) siftDown(i int) {
	n := len(t.items)
	for {
		left := 2*i + 1
		if left >= n {
			return
		}
		smallest := left
		if right := left + 1; right < n && worseRanked(t.items[right], t.items[left]) {
			smallest = right
		}
		if !worseRanked(t.items[smallest], t.items[i]) {
			return
		}
		t.items[i], t.items[smallest] = t.items[smallest], t.items[i]
		i = smallest
	}
}

func worseRanked[T any](a, b rankedHit[T]) bool {
	return a.score < b.score || (a.score == b.score && a.seq > b.seq)
}

// Finish returns the best hits, highest score first, ties in push order.
func (t *TopK[T]) Finish() []Hit[T] {
	if len(t.items) == 0 {
		return nil
	}
	slices.SortFunc(t.items, func(a, b rankedHit[T]) int {
		return cmp.Or(cmp.Compare(b.score, a.score), cmp.Compare(a.seq, b.seq))
	})
	out := make([]Hit[T], len(t.items))
	for i, h := range t.items {
		out[i] = Hit[T]{Score: h.score, Item: h.item}
	}
	return out
}
