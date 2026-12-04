package match

import (
	"strings"
)

// The scoring of nucleo-matcher 0.3.1 for the calls TinyDash makes: one atom
// per query word, case ignored, Smart normalization, the default
// configuration, and the fuzzy or substring kind. It keeps nucleo's quirks,
// such as a substring search that skips the last place a word could start,
// because the Rust app's ranking came from them.

// atom is one query word.
type atom struct {
	needle    text
	normalize bool // match Latin letters with marks as ASCII
	substring bool
	// firstLetter is the index of the first ASCII lowercase letter in
	// needle.bytes, or -1 if none (precomputed for substringASCII).
	firstLetter int
}

// scratch holds reusable DP buffers on Matcher so optimal scoring does not
// allocate on every candidate.
type scratch struct {
	hb    []byte
	hr    []rune
	bonus []uint8
	rows  []int
	cells []cell
}

func newAtom(word string, substring bool) atom {
	a := atom{substring: substring, normalize: true, firstLetter: -1}
	if isASCII(word) {
		b := make([]byte, len(word))
		runes := make([]rune, len(word))
		for i := range len(word) {
			low := asciiLowerTable[word[i]]
			b[i] = low
			runes[i] = rune(low)
			if a.firstLetter < 0 && 'a' <= low && low <= 'z' {
				a.firstLetter = i
			}
		}
		a.needle = text{bytes: string(b), runes: runes, ascii: true}
		return a
	}
	starts := graphemeStarts(word)
	for i, r := range starts {
		starts[i] = fold(r)
		// A word with a mark asks for that mark: match it as written.
		a.normalize = a.normalize && latin(starts[i]) == starts[i]
	}
	a.needle = text{runes: starts, ascii: false}
	return a
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}

func (a atom) score(hay text, sc *scratch) (uint16, bool) {
	if hay.ascii {
		if !a.needle.ascii {
			return 0, false
		}
		n, h := a.needle.bytes, hay.bytes
		switch {
		case len(n) > len(h):
			return 0, false
		case len(n) == 0:
			return 0, true
		case len(n) == len(h):
			return a.exactASCII(h, 0, len(h))
		case a.substring:
			if len(n) == 1 {
				return a.substringOneASCII(h)
			}
			return a.substringASCII(h)
		}
		return a.fuzzyASCII(h, sc)
	}
	n, h := a.needle.runes, hay.runes
	switch {
	case len(n) > len(h):
		return 0, false
	case len(n) == 0:
		return 0, true
	case len(n) == len(h):
		return a.exactUnicode(hay, 0, len(h))
	case a.substring:
		return a.findSubstringUnicode(hay)
	}
	return a.fuzzyUnicode(hay, sc)
}

func (a atom) fuzzyASCII(h string, sc *scratch) (uint16, bool) {
	n := a.needle.bytes
	if len(n) == 1 {
		return a.substringOneASCII(h)
	}
	start, greedyEnd, end, ok := a.prefilterASCII(h)
	if !ok {
		return 0, false
	}
	if len(n) == end-start {
		return a.calculateScoreASCII(h, start, greedyEnd), true
	}
	return a.optimalASCII(h, start, greedyEnd, end, sc)
}

func (a atom) fuzzyUnicode(hay text, sc *scratch) (uint16, bool) {
	n := a.needle.runes
	if len(n) == 1 {
		start, _, ok := a.prefilterUnicode(hay, true)
		if !ok {
			return 0, false
		}
		return a.substringOneUnicode(hay, start), true
	}
	start, end, ok := a.prefilterUnicode(hay, false)
	switch {
	case !ok:
		return 0, false
	case len(n) == end-start:
		return a.exactUnicode(hay, start, end)
	}
	return a.optimalUnicode(hay, start, start+1, end, sc)
}

func (a atom) findSubstringUnicode(hay text) (uint16, bool) {
	n := a.needle.runes
	if len(n) == 1 {
		start, _, ok := a.prefilterUnicode(hay, true)
		if !ok {
			return 0, false
		}
		return a.substringOneUnicode(hay, start), true
	}
	start, _, ok := a.prefilterUnicode(hay, false)
	if !ok {
		return 0, false
	}
	return a.substringUnicode(hay, start)
}

func (a atom) norm(r rune, ascii bool) rune { return normalizeRune(r, ascii, a.normalize) }

func (a atom) classAndNorm(r rune, ascii bool) (rune, charClass) {
	return classAndNormalize(r, ascii, a.normalize)
}

func prevClassASCII(h string, i int) charClass {
	if i == 0 {
		return initialClass
	}
	return asciiClassTable[h[i-1]]
}

func prevClassUnicode(hay text, i int) charClass {
	if i == 0 {
		return initialClass
	}
	return class(hay.runes[i-1], false)
}

func (a atom) exactASCII(h string, start, end int) (uint16, bool) {
	n := a.needle.bytes
	if len(n) != end-start {
		return 0, false
	}
	for i := 0; i < len(n); i++ {
		if asciiLowerTable[h[start+i]] != n[i] {
			return 0, false
		}
	}
	return a.calculateScoreASCII(h, start, end), true
}

func (a atom) exactUnicode(hay text, start, end int) (uint16, bool) {
	n := a.needle.runes
	if len(n) != end-start {
		return 0, false
	}
	for i, r := range hay.runes[start:end] {
		if a.norm(r, false) != a.norm(n[i], a.needle.ascii) {
			return 0, false
		}
	}
	return a.calculateScoreUnicode(hay, start, end), true
}

// calculateScoreASCII scores the match of the ASCII needle in h[start:end],
// taking each needle byte at its first place.
func (a atom) calculateScoreASCII(h string, start, end int) uint16 {
	n := a.needle.bytes
	prev := prevClassASCII(h, start)
	c := asciiClassTable[h[start]]
	firstBonus := bonusTable[prev][c]
	score := scoreMatch + firstBonus*bonusFirstCharFactor
	prev = c
	next, want := 1, n[0]
	if len(n) > 1 {
		want, next = n[1], 2
	}
	inGap, consecutive := false, 1
	for i := start + 1; i < end; i++ {
		b := h[i]
		c := asciiClassTable[b]
		if asciiLowerTable[b] == want {
			bonus := bonusTable[prev][c]
			if consecutive != 0 {
				if bonus >= bonusBoundary && bonus > firstBonus {
					firstBonus = bonus
				}
				bonus = max(bonus, firstBonus, bonusConsecutive)
			} else {
				firstBonus = bonus
			}
			score += scoreMatch + bonus
			inGap = false
			consecutive++
			if next < len(n) {
				want = n[next]
				next++
			}
		} else {
			penalty := uint16(penaltyGapStart)
			if inGap {
				penalty = penaltyGapExtension
			}
			score = max(score, penalty) - penalty
			inGap = true
			consecutive = 0
		}
		prev = c
	}
	return score
}

func (a atom) calculateScoreUnicode(hay text, start, end int) uint16 {
	n, h := a.needle.runes, hay.runes
	prev := prevClassUnicode(hay, start)
	c := class(h[start], false)
	firstBonus := bonusTable[prev][c]
	score := scoreMatch + firstBonus*bonusFirstCharFactor
	prev = c
	next, want := 1, n[0]
	if len(n) > 1 {
		want, next = n[1], 2
	}
	inGap, consecutive := false, 1
	for _, r := range h[start+1 : end] {
		r, c := a.classAndNorm(r, false)
		if r == want {
			bonus := bonusTable[prev][c]
			if consecutive != 0 {
				if bonus >= bonusBoundary && bonus > firstBonus {
					firstBonus = bonus
				}
				bonus = max(bonus, firstBonus, bonusConsecutive)
			} else {
				firstBonus = bonus
			}
			score += scoreMatch + bonus
			inGap = false
			consecutive++
			if next < len(n) {
				want = n[next]
				next++
			}
		} else {
			penalty := uint16(penaltyGapStart)
			if inGap {
				penalty = penaltyGapExtension
			}
			score = max(score, penalty) - penalty
			inGap = true
			consecutive = 0
		}
		prev = c
	}
	return score
}

// prefilterASCII finds where a match can start, where the greedy match
// ends, and where the last needle byte last appears.
func (a atom) prefilterASCII(h string) (start, greedyEnd, end int, ok bool) {
	n := a.needle.bytes
	start = indexFoldByte(h[:len(h)-len(n)+1], n[0])
	if start < 0 {
		return 0, 0, 0, false
	}
	greedyEnd = start + 1
	for k := 1; k < len(n); k++ {
		i := indexFoldByte(h[greedyEnd:], n[k])
		if i < 0 {
			return 0, 0, 0, false
		}
		greedyEnd += i + 1
	}
	end = greedyEnd + lastIndexFoldByte(h[greedyEnd:], n[len(n)-1]) + 1
	return start, greedyEnd, end, true
}

func equalFoldASCII(b, r rune) bool {
	return b == r || 'a' <= r && r <= 'z' && b == r-asciiLetterCaseOffset
}

func indexFoldByte(h string, want byte) int {
	if 'a' <= want && want <= 'z' {
		for i := 0; i < len(h); i++ {
			if (h[i] | 0x20) == want {
				return i
			}
		}
		return -1
	}
	return strings.IndexByte(h, want)
}

func lastIndexFoldByte(h string, want byte) int {
	if 'a' <= want && want <= 'z' {
		for i := len(h) - 1; i >= 0; i-- {
			if (h[i] | 0x20) == want {
				return i
			}
		}
		return -1
	}
	return strings.LastIndexByte(h, want)
}

func (a atom) prefilterUnicode(hay text, onlyGreedy bool) (start, end int, ok bool) {
	n, h := a.needle.runes, hay.runes
	start = -1
	for i, r := range h[:len(h)-len(n)+1] {
		if a.norm(r, false) == n[0] {
			start = i
			break
		}
	}
	if start < 0 {
		return 0, 0, false
	}
	if onlyGreedy {
		return start, start + 1, len(h)-start >= len(n)
	}
	for end = len(h); end > start+1; end-- {
		if a.norm(h[end-1], false) == n[len(n)-1] {
			return start, end, end-start >= len(n)
		}
	}
	return 0, 0, false
}

func (a atom) substringOneASCII(h string) (uint16, bool) {
	want := a.needle.bytes[0]
	isLetter := 'a' <= want && want <= 'z'
	var best uint16
	for i := 0; i < len(h); i++ {
		b := h[i]
		if isLetter {
			if (b | 0x20) != want {
				continue
			}
		} else if b != want {
			continue
		}
		bonus := bonusTable[prevClassASCII(h, i)][asciiClassTable[b]]
		if score := bonus*bonusFirstCharFactor + scoreMatch; score > best {
			best = score
			if bonus >= bonusBoundaryWhite {
				break
			}
		}
	}
	return best, best > 0
}

// substringOneUnicode keeps nucleo's quirk: the class before a rune is the
// class of the last match, not of the rune before it.
func (a atom) substringOneUnicode(hay text, start int) uint16 {
	want := a.needle.runes[0]
	prev := prevClassUnicode(hay, start)
	var best uint16
	for _, r := range hay.runes[start:] {
		r, c := a.classAndNorm(r, false)
		if r != want {
			continue
		}
		bonus := bonusTable[prev][c]
		prev = c
		if score := bonus*bonusFirstCharFactor + scoreMatch; score > best {
			best = score
			if bonus >= bonusBoundaryWhite {
				break
			}
		}
	}
	return best
}

func (a atom) substringASCII(h string) (uint16, bool) {
	n := a.needle.bytes
	var best uint16
	bestAt := 0
	letter := a.firstLetter
	switch {
	case letter == 0:
		want0 := n[0]
		limit := len(h) - len(n) + 1
		for i := 0; i < limit; i++ {
			b := h[i]
			if (b | 0x20) != want0 {
				continue
			}
			bonus := bonusTable[prevClassASCII(h, i)][asciiClassTable[b]]
			score := bonus*bonusFirstCharFactor + scoreMatch
			if score > best && restMatchesASCII(h, n, i) {
				best, bestAt = score, i
				if bonus >= bonusBoundaryWhite {
					break
				}
			}
		}
	case letter == 1:
		want0 := n[0]
		limit := len(h) - len(n) + 1
		for i := 0; i < limit; {
			off := strings.IndexByte(h[i:limit], want0)
			if off < 0 {
				break
			}
			i += off
			bonus := bonusTable[prevClassASCII(h, i)][asciiClassTable[want0]]
			score := bonus*bonusFirstCharFactor + scoreMatch
			if score > best && restMatchesASCII(h, n, i) {
				best, bestAt = score, i
				if bonus >= bonusBoundaryWhite {
					break
				}
			}
			i++
		}
	case letter > 1:
		// nucleo searches a haystack cut short by the needle's length less
		// the letter's place, so it misses a match near the end.
		sub := h[:len(h)-len(n)+letter]
		for off := 0; off+len(n) <= len(sub); {
			at := strings.Index(sub[off:], n)
			if at < 0 {
				break
			}
			i := off + at
			bonus := bonusTable[prevClassASCII(h, i)][asciiClassTable[h[i]]]
			score := bonus*bonusFirstCharFactor + scoreMatch
			if score > best {
				best, bestAt = score, i
				if bonus >= bonusBoundaryWhite {
					break
				}
			}
			off = i + len(n)
		}
	default:
		for off := 0; off+len(n) <= len(h); {
			at := strings.Index(h[off:], n)
			if at < 0 {
				break
			}
			i := off + at
			bonus := bonusTable[prevClassASCII(h, i)][asciiClassTable[h[i]]]
			score := bonus*bonusFirstCharFactor + scoreMatch
			if score > best {
				best, bestAt = score, i
				if bonus >= bonusBoundaryWhite {
					break
				}
			}
			off = i + len(n)
		}
	}
	if best == 0 {
		return 0, false
	}
	return a.calculateScoreASCII(h, bestAt, bestAt+len(n)), true
}

func restMatchesASCII(h, n string, i int) bool {
	for j := 1; j < len(n); j++ {
		if asciiLowerTable[h[i+j]] != n[j] {
			return false
		}
	}
	return true
}

func (a atom) restMatchesUnicode(hay text, i int) bool {
	n := a.needle.runes
	end := min(i+len(n), len(hay.runes))
	if end-(i+1) != len(n)-1 {
		return false
	}
	for j, r := range hay.runes[i+1 : end] {
		if a.norm(r, false) != n[j+1] {
			return false
		}
	}
	return true
}

// substringUnicode keeps nucleo's quirks: it never tries the last place the
// needle could start, and the class before a rune is the class of the last
// rune that matched the needle's first.
func (a atom) substringUnicode(hay text, start int) (uint16, bool) {
	n, h := a.needle.runes, hay.runes
	prev := prevClassUnicode(hay, start)
	var best uint16
	bestAt := 0
	for i := start; i < len(h)-len(n); i++ {
		r, c := a.classAndNorm(h[i], false)
		if r != n[0] {
			continue
		}
		bonus := bonusTable[prev][c]
		prev = c
		score := bonus*bonusFirstCharFactor + scoreMatch
		if score > best && a.restMatchesUnicode(hay, i) {
			best, bestAt = score, i
			if bonus >= bonusBoundaryWhite {
				break
			}
		}
	}
	if best == 0 {
		return 0, false
	}
	return a.calculateScoreUnicode(hay, bestAt, bestAt+len(n)), true
}

// cell is nucleo's ScoreCell.
type cell struct {
	score       uint16
	consecutive uint8 // bonus
	matched     bool
}

// unmatched cannot occur from a match: a matched cell's consecutive bonus is
// at least bonusConsecutive.
var unmatched = cell{matched: true}

func (sc *scratch) ensureASCII(length, needleLen int) (hb []byte, bonus []uint8, rows []int, cells []cell) {
	width := length + 1 - needleLen
	if sc == nil {
		return make([]byte, length), make([]uint8, length), make([]int, needleLen), make([]cell, width)
	}
	if cap(sc.hb) < length {
		sc.hb = make([]byte, length)
	}
	if cap(sc.bonus) < length {
		sc.bonus = make([]uint8, length)
	}
	if cap(sc.rows) < needleLen {
		sc.rows = make([]int, needleLen)
	}
	if cap(sc.cells) < width {
		sc.cells = make([]cell, width)
	}
	hb = sc.hb[:length]
	bonus = sc.bonus[:length]
	rows = sc.rows[:needleLen]
	cells = sc.cells[:width]
	clear(cells)
	return hb, bonus, rows, cells
}

func (sc *scratch) ensureUnicode(length, needleLen int) (hr []rune, bonus []uint8, rows []int, cells []cell) {
	width := length + 1 - needleLen
	if sc == nil {
		return make([]rune, length), make([]uint8, length), make([]int, needleLen), make([]cell, width)
	}
	if cap(sc.hr) < length {
		sc.hr = make([]rune, length)
	}
	if cap(sc.bonus) < length {
		sc.bonus = make([]uint8, length)
	}
	if cap(sc.rows) < needleLen {
		sc.rows = make([]int, needleLen)
	}
	if cap(sc.cells) < width {
		sc.cells = make([]cell, width)
	}
	hr = sc.hr[:length]
	bonus = sc.bonus[:length]
	rows = sc.rows[:needleLen]
	cells = sc.cells[:width]
	clear(cells)
	return hr, bonus, rows, cells
}

// optimalASCII is nucleo's fuzzy_match_optimal for ASCII byte haystacks.
func (a atom) optimalASCII(hay string, start, greedyEnd, end int, sc *scratch) (uint16, bool) {
	n := a.needle.bytes
	length := end - start
	if !matrixFits(length, len(n), true) {
		return a.greedyASCII(hay, start, greedyEnd)
	}
	h, bonus, rows, current := sc.ensureASCII(length, len(n))
	prev := prevClassASCII(hay, start)
	row, matched := 0, false
	wantRow := n[0]
	for i := 0; i < length; i++ {
		b := hay[start+i]
		c := asciiClassTable[b]
		low := asciiLowerTable[b]
		h[i] = low
		bonus[i] = uint8(bonusTable[prev][c])
		prev = c
		if low != wantRow {
			continue
		}
		if row < len(n)-1 {
			rows[row] = i
			row++
			wantRow = n[row]
		} else if !matched {
			rows[row] = i
			matched = true
		}
	}
	if !matched {
		return 0, false
	}
	scoreRowASCII(true, current, h, bonus, 0, rows[1], 0, n[0], n[1])
	for i := 1; i < len(n)-1; i++ {
		scoreRowASCII(false, current, h, bonus, rows[i], rows[i+1], i, n[i], n[i+1])
	}
	var best uint16
	for _, c := range current[rows[len(n)-1]+1-len(n):] {
		best = max(best, c.score)
	}
	return best, true
}

// optimalUnicode is nucleo's fuzzy_match_optimal for Unicode rune haystacks.
func (a atom) optimalUnicode(hay text, start, greedyEnd, end int, sc *scratch) (uint16, bool) {
	n := a.needle.runes
	length := end - start
	if !matrixFits(length, len(n), false) {
		return a.greedyUnicode(hay, start, greedyEnd)
	}
	h, bonus, rows, current := sc.ensureUnicode(length, len(n))
	prev := prevClassUnicode(hay, start)
	row, matched := 0, false
	for i, r := range hay.runes[start:end] {
		r, c := a.classAndNorm(r, false)
		h[i] = r
		bonus[i] = uint8(bonusTable[prev][c])
		prev = c
		if r != n[row] {
			continue
		}
		switch {
		case row < len(n)-1:
			rows[row] = i
			row++
		case !matched:
			rows[row] = i
			matched = true
		}
	}
	if !matched {
		return 0, false
	}
	scoreRowUnicode(true, current, h, bonus, 0, rows[1], 0, n[0], n[1])
	for i := 1; i < len(n)-1; i++ {
		scoreRowUnicode(false, current, h, bonus, rows[i], rows[i+1], i, n[i], n[i+1])
	}
	var best uint16
	for _, c := range current[rows[len(n)-1]+1-len(n):] {
		best = max(best, c.score)
	}
	return best, true
}

// matrixFits reports whether nucleo's preallocated matrix holds the
// problem; it falls back to the greedy match when it does not.
func matrixFits(length, needle int, ascii bool) bool {
	if length*needle > maxMatrixCells || length > maxMatrixHaystack || needle > maxMatrixNeedle {
		return false
	}
	runeSize := 4
	if ascii {
		runeSize = 1
	}
	width := length + 1 - needle
	size := length*runeSize + length
	size = alignUp(size, 2) + 2*needle
	size = alignUp(size, 8) + 8*width
	size += width * needle
	return size <= matcherDataSize
}

func alignUp(n, to int) int { return (n + to - 1) / to * to }

func scoreRowASCII(first bool, current []cell, h []byte, bonus []uint8, rowOff, nextRowOff, needleIdx int, want, nextWant byte) {
	nextRowOff--
	relRowOff := rowOff - needleIdx
	nextRelRowOff := nextRowOff - needleIdx
	var prevP, prevM uint16
	if first {
		for k := range nextRowOff - rowOff {
			p := pScore(prevP, prevM)
			j := rowOff + k
			var mScore uint16
			if h[j] == want {
				mScore = uint16(bonus[j])*bonusFirstCharFactor + scoreMatch
			}
			prevP, prevM = p, mScore
		}
		for k := 0; nextRowOff+k+1 < len(h) && nextRelRowOff+k < len(current); k++ {
			j := nextRowOff + k
			p := pScore(prevP, prevM)
			m := unmatched
			if h[j] == want {
				m = cell{score: uint16(bonus[j])*bonusFirstCharFactor + scoreMatch, consecutive: bonus[j]}
			}
			if h[j+1] == nextWant {
				current[nextRelRowOff+k] = nextCell(p, uint16(bonus[j+1]), m)
			} else {
				current[nextRelRowOff+k] = unmatched
			}
			prevP, prevM = p, m.score
		}
		return
	}
	for k := range nextRowOff - rowOff {
		p := pScore(prevP, prevM)
		m := current[relRowOff+k]
		prevP, prevM = p, m.score
	}
	for k := 0; nextRowOff+k+1 < len(h) && nextRelRowOff+k < len(current); k++ {
		j := nextRowOff + k
		p := pScore(prevP, prevM)
		m := current[nextRelRowOff+k]
		if h[j+1] == nextWant {
			current[nextRelRowOff+k] = nextCell(p, uint16(bonus[j+1]), m)
		} else {
			current[nextRelRowOff+k] = unmatched
		}
		prevP, prevM = p, m.score
	}
}

func scoreRowUnicode(first bool, current []cell, h []rune, bonus []uint8, rowOff, nextRowOff, needleIdx int, want, nextWant rune) {
	nextRowOff--
	relRowOff := rowOff - needleIdx
	nextRelRowOff := nextRowOff - needleIdx
	var prevP, prevM uint16
	firstCell := func(j int) cell {
		if h[j] != want {
			return unmatched
		}
		return cell{score: uint16(bonus[j])*bonusFirstCharFactor + scoreMatch, consecutive: bonus[j]}
	}
	for k := range nextRowOff - rowOff {
		p := pScore(prevP, prevM)
		m := current[relRowOff+k]
		if first {
			m = firstCell(rowOff + k)
		}
		prevP, prevM = p, m.score
	}
	for k := 0; nextRowOff+k+1 < len(h) && nextRelRowOff+k < len(current); k++ {
		j := nextRowOff + k
		p := pScore(prevP, prevM)
		m := current[nextRelRowOff+k]
		if first {
			m = firstCell(j)
		}
		if h[j+1] == nextWant {
			current[nextRelRowOff+k] = nextCell(p, uint16(bonus[j+1]), m)
		} else {
			current[nextRelRowOff+k] = unmatched
		}
		prevP, prevM = p, m.score
	}
}

func pScore(prevP, prevM uint16) uint16 {
	match := max(prevM, penaltyGapStart) - penaltyGapStart
	skip := max(prevP, penaltyGapExtension) - penaltyGapExtension
	return max(match, skip)
}

func nextCell(p, bonus uint16, m cell) cell {
	if m == unmatched {
		return cell{score: p + bonus + scoreMatch, consecutive: uint8(bonus)}
	}
	consecutive := max(uint16(m.consecutive), bonusConsecutive)
	if bonus >= bonusBoundary && bonus > consecutive {
		consecutive = bonus
	}
	match := m.score + max(consecutive, bonus)
	skip := p + bonus
	if match > skip {
		return cell{score: match + scoreMatch, consecutive: uint8(consecutive), matched: true}
	}
	return cell{score: skip + scoreMatch, consecutive: uint8(bonus)}
}

// greedyASCII is nucleo's fallback for an ASCII haystack too long for the matrix.
func (a atom) greedyASCII(h string, start, end int) (uint16, bool) {
	n := a.needle.bytes
	next := len(n) - 1
	for i := end - 1; i >= start; i-- {
		if asciiLowerTable[h[i]] != n[next] {
			continue
		}
		if next == 0 {
			start = i
			break
		}
		next--
	}
	return a.calculateScoreASCII(h, start, end), true
}

// greedyUnicode is nucleo's fallback for a Unicode haystack too long for the matrix.
func (a atom) greedyUnicode(hay text, start, end int) (uint16, bool) {
	n, h := a.needle.runes, hay.runes
	if len(n) > 1 {
		next, found := 1, false
		for i := end; i < len(h); i++ {
			if a.norm(h[i], false) != n[next] {
				continue
			}
			next++
			if next == len(n) {
				end, found = i+1, true
				break
			}
		}
		if !found {
			return 0, false
		}
	}
	next := len(n) - 1
	for i := end - 1; i >= start; i-- {
		if a.norm(h[i], false) != n[next] {
			continue
		}
		if next == 0 {
			start = i
			break
		}
		next--
	}
	return a.calculateScoreUnicode(hay, start, end), true
}
