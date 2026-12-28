package validate

import (
	"cmp"
	"slices"
	"strings"
)

// suggestions returns up to limit candidates close to kind: first those that
// contain each of its words, shortest first, then those spelled alike.
// Candidates must be sorted; among equals the first wins.
func suggestions(kind string, candidates []string, limit int) []string {
	words := strings.Split(kind, "_")
	var near []string
	for _, t := range candidates {
		parts := strings.Split(t, "_")
		if !slices.ContainsFunc(words, func(w string) bool { return !slices.Contains(parts, w) }) {
			near = append(near, t)
		}
	}
	slices.SortStableFunc(near, func(a, b string) int { return cmp.Compare(len(a), len(b)) })
	for _, t := range closeMatches(kind, candidates, limit) {
		if !slices.Contains(near, t) {
			near = append(near, t)
		}
	}
	return near[:min(limit, len(near))]
}

// closeMatches is difflib.get_close_matches with its default cutoff. The
// upper bounds difflib tries first only save time.
func closeMatches(word string, candidates []string, n int) []string {
	const cutoff = 0.6
	type match struct {
		ratio float64
		text  string
	}
	var matches []match
	for _, t := range candidates {
		if r := similarity(t, word); r >= cutoff {
			matches = append(matches, match{r, t})
		}
	}
	slices.SortFunc(matches, func(a, b match) int {
		return -cmp.Or(cmp.Compare(a.ratio, b.ratio), strings.Compare(a.text, b.text))
	})
	var best []string
	for _, m := range matches[:min(n, len(matches))] {
		best = append(best, m.text)
	}
	return best
}

// similarity is difflib.SequenceMatcher(None, a, b).ratio(): twice the length
// of the matching blocks over the total length. Types are ASCII, so bytes are
// characters.
func similarity(a, b string) float64 {
	if len(a)+len(b) == 0 {
		return 1
	}
	positions := map[byte][]int{}
	for j := range len(b) {
		positions[b[j]] = append(positions[b[j]], j)
	}
	if len(b) >= 200 { // difflib ignores characters that are too common
		for c, at := range positions {
			if len(at) > len(b)/100+1 {
				delete(positions, c)
			}
		}
	}
	return 2 * float64(matching(a, b, positions, 0, len(a), 0, len(b))) / float64(len(a)+len(b))
}

// matching sums the lengths of the matching blocks of a[alo:ahi] and
// b[blo:bhi]: the longest, then those to its left and right.
func matching(a, b string, positions map[byte][]int, alo, ahi, blo, bhi int) int {
	i, j, size := longestMatch(a, b, positions, alo, ahi, blo, bhi)
	if size == 0 {
		return 0
	}
	return size + matching(a, b, positions, alo, i, blo, j) +
		matching(a, b, positions, i+size, ahi, j+size, bhi)
}

// longestMatch is find_longest_match: of the longest common substrings, the one
// that starts first in a, then in b.
func longestMatch(a, b string, positions map[byte][]int, alo, ahi, blo, bhi int) (besti, bestj, size int) {
	besti, bestj = alo, blo
	lengths := map[int]int{} // by end position in b, for the previous a
	for i := alo; i < ahi; i++ {
		next := map[int]int{}
		for _, j := range positions[a[i]] {
			if j < blo || j >= bhi {
				continue
			}
			k := lengths[j-1] + 1
			next[j] = k
			if k > size {
				besti, bestj, size = i-k+1, j-k+1, k
			}
		}
		lengths = next
	}
	// Characters left out as too common can still extend a match.
	for besti > alo && bestj > blo && a[besti-1] == b[bestj-1] {
		besti, bestj, size = besti-1, bestj-1, size+1
	}
	for besti+size < ahi && bestj+size < bhi && a[besti+size] == b[bestj+size] {
		size++
	}
	return besti, bestj, size
}
