package adjust

// entry is a place the search has reached, at a cost; guess adds the least that
// is left to pay from there.
type entry struct {
	cost, guess float64
	state       int32
	next        int32 // the entry below it in its stack, plus 1, or 0
}

// slot is the range of guesses that share a stack.
const slot = 4.0

// queue returns entries by their guess, give or take a slot, and the last one
// first within that, which is as a rule the one closest to the end. The search
// spends most of its time here, and a stack for each range is several times as
// fast as a heap. That entries come a little early costs a few steps, but does
// not change what the cheapest way is: the search goes on until nothing cheaper
// can be left, and takes a place up again that it reaches at a lower cost.
//
// All stacks share one list of entries, which is as long as there were ever
// entries in the queue: with a list for each, half of the time of a large diagram
// went into making them longer.
type queue struct {
	entries []entry
	free    int32   // like entry.next: a stack of those not in use
	tops    []int32 // for each stack, like entry.next
	first   float64 // the least guess of the first stack
	at      int     // no entry is before this stack
	size    int
}

func (q *queue) reset(least float64) {
	clear(q.tops)
	q.entries = q.entries[:0]
	q.first, q.at, q.size, q.free = least, 0, 0, 0
}

func (q *queue) push(cost, guess float64, state int32) {
	i := max(q.at, int((guess-q.first)/slot))
	for i >= len(q.tops) {
		q.tops = append(q.tops, 0)
	}
	e := entry{cost, guess, state, q.tops[i]}
	if k := q.free; k > 0 {
		q.free = q.entries[k-1].next
		q.entries[k-1] = e
		q.tops[i] = k
	} else {
		q.entries = append(q.entries, e)
		q.tops[i] = int32(len(q.entries)) //nolint:gosec // no more than places on the grid, a few times
	}
	q.size++
}

// pop returns the next entry; there must be one.
func (q *queue) pop() entry {
	for q.tops[q.at] == 0 {
		q.at++
	}
	k := q.tops[q.at]
	e := q.entries[k-1]
	q.tops[q.at] = e.next
	q.entries[k-1].next, q.free = q.free, k
	q.size--
	return e
}

// least is the least guess that an entry can still have.
func (q *queue) least() float64 { return q.first + float64(float64(q.at)*slot) }
