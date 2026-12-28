package annot

import (
	"fmt"
	"slices"
	"strings"
)

// updateNotApplied is _update_not_applied: the warning for a name under update
// that no node has.
func updateNotApplied(name string, known []string) string {
	if strings.Contains(name, "*") {
		return fmt.Sprintf("The update for %s is not applied: it matches no node in the graph. "+
			"Check the pattern against the node names.", name)
	}
	message := fmt.Sprintf("The update for %s is not applied: %s is not in the graph.", name, name)
	if suggestion := closestNode(name, known); suggestion != "" {
		message += fmt.Sprintf(" Did you mean %s?", suggestion)
	}
	return message
}

// closestNode is _closest_node: the most similar node, first among those of the
// same type. If none is similar it is the first of the same type, or "".
func closestNode(name string, known []string) string {
	nodes := slices.Sorted(slices.Values(known))
	var sameType []string
	for _, n := range nodes {
		if typeOf(n) == typeOf(name) {
			sameType = append(sameType, n)
		}
	}
	for _, pool := range [][]string{sameType, nodes} {
		if match, ok := closeMatch(name, pool, 0.5); ok {
			return match
		}
	}
	if len(sameType) > 0 {
		return sameType[0]
	}
	return ""
}

// closeMatch is difflib.get_close_matches with n=1: the candidate with the
// highest ratio of at least cutoff; of several, the last in text order.
func closeMatch(word string, candidates []string, cutoff float64) (string, bool) {
	m := newMatcher(word)
	best, bestRatio, found := "", 0.0, false
	for _, c := range candidates {
		r := m.ratio(c)
		if r >= cutoff && (!found || r > bestRatio || r == bestRatio && c > best) {
			best, bestRatio, found = c, r, true
		}
	}
	return best, found
}

// matcher is difflib.SequenceMatcher with a fixed second sequence. The ratio is
// not symmetric, so it matters which is which.
type matcher struct {
	b []rune
	// positions lists where each character is in b, without the "popular" ones:
	// in a b of 200 characters or more, those that make up over 1% of it.
	positions map[rune][]int
}

func newMatcher(b string) *matcher {
	m := &matcher{b: []rune(b), positions: map[rune][]int{}}
	for i, r := range m.b {
		m.positions[r] = append(m.positions[r], i)
	}
	if n := len(m.b); n >= 200 {
		for r, at := range m.positions {
			if len(at) > n/100+1 {
				delete(m.positions, r)
			}
		}
	}
	return m
}

// ratio is SequenceMatcher(None, a, b).ratio().
func (m *matcher) ratio(a string) float64 {
	runes := []rune(a)
	total := len(runes) + len(m.b)
	if total == 0 {
		return 1
	}
	return 2 * float64(m.matches(runes, 0, len(runes), 0, len(m.b))) / float64(total)
}

// matches is the summed length of get_matching_blocks within a[alo:ahi] and
// b[blo:bhi].
func (m *matcher) matches(a []rune, alo, ahi, blo, bhi int) int {
	if alo >= ahi || blo >= bhi {
		return 0
	}
	i, j, k := m.longest(a, alo, ahi, blo, bhi)
	if k == 0 {
		return 0
	}
	return k + m.matches(a, alo, i, blo, j) + m.matches(a, i+k, ahi, j+k, bhi)
}

// longest is find_longest_match: a[i:i+k] == b[j:j+k], as long as possible, then
// as early as possible in a, then in b.
func (m *matcher) longest(a []rune, alo, ahi, blo, bhi int) (i, j, k int) {
	i, j = alo, blo
	lengths := map[int]int{} // of the match that ends at each position of b
	for x := alo; x < ahi; x++ {
		next := map[int]int{}
		for _, y := range m.positions[a[x]] {
			if y < blo {
				continue
			}
			if y >= bhi {
				break
			}
			n := lengths[y-1] + 1
			next[y] = n
			if n > k {
				i, j, k = x-n+1, y-n+1, n
			}
		}
		lengths = next
	}
	// Popular characters do not start a match but can extend one.
	for i > alo && j > blo && a[i-1] == m.b[j-1] {
		i, j, k = i-1, j-1, k+1
	}
	for i+k < ahi && j+k < bhi && a[i+k] == m.b[j+k] {
		k++
	}
	return i, j, k
}
