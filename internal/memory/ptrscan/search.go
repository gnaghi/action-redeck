// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package ptrscan

// Backward search of the paths to one target, and their ranking.
//
// A partial path (chainState) is a pointer from which the target is reached;
// the search extends the cheapest one first with the pointers to the memory
// just before it. A state remembers whether its path already has its large
// offset, so that the wide window is only opened once per path.
//
// Costs are in eighths and never negative, so a bucket queue gives the
// states in order. The pointers of a window are enumerated lazily, nearest
// object first, by a cursor that goes back in the queue at the cost of the
// next object: a wide window full of noise only costs what is looked at.

import (
	"cmp"
	"context"
	"math/bits"
	"slices"

	"redeck/internal/memory/work"
)

const (
	costLevel      = 24 // a dereference
	costLarge      = 16 // the large offset
	costGameModule = 32
	costOther      = 80

	// Budget of one target: each state takes 16 bytes, two visited keys
	// and its place in the queue. All targets share totalChainStates.
	maxChainStates   = 1 << 19
	minChainStates   = 1 << 18
	totalChainStates = 1 << 21
	stateSteps       = 8 // pointers looked at per state
	maxSuffixes      = 4 // states kept per (pointer, large offset used)

	minPathPool      = 50_000  // paths kept before the bonus is known
	maxSharedEntries = 2 << 20 // prefixes hashed by shareBonus, all targets
)

// log8 returns about 8*log2(1+n).
func log8(n uint32) uint32 {
	v := uint64(n) + 1
	l := bits.Len64(v) - 1
	return uint32(l)<<3 | uint32(v<<3>>l)&7
}

// chainState is a pointer that leads to the target.
type chainState struct {
	loc    uint32 // word holding the pointer; the target for state 0
	parent uint32 // state it leads to
	off    uint32 // words from the pointed address to the parent's loc
	cost   uint16
	depth  uint8 // dereferences to the target
	large  bool  // the large offset is used
}

// chainLeaf is a static pointer that leads to the target: a full path. A
// static target has the parent noParent.
type chainLeaf struct {
	loc, parent, off uint32
	cost             uint32
}

const noParent = ^uint32(0)

// chainCursor is a pending part of the search of the pointers to a state:
// the objects still to look at in its window, or one object (group).
type chainCursor struct {
	state   uint32
	refs    uint32 // pointers left in pointerIndex.refs
	static  uint32 // and in pointerIndex.static, or cursorNew, cursorGroup
	crossed uint32 // objects already passed
}

const (
	cursorNew   = ^uint32(0)     // not started
	cursorGroup = ^uint32(0) - 1 // pointers to the object of list[refs-1]
)

// pathSearch searches the paths to one target after the other.
type pathSearch struct {
	*pointerIndex
	small, large uint32 // windows in words
	depth        int
	pool         int
	budget       int // states

	target  uint64
	states  []chainState
	visited []uint64        // open addressing: (loc, large)+1 << 8 | count
	queue   [][]chainCursor // by cost
	cost    uint32          // of the cursor being looked at
	leaves  []chainLeaf
	limit   uint32 // cost over which a leaf is not kept
}

func newPathSearch(x *pointerIndex, o Options, targets int) *pathSearch {
	return &pathSearch{
		pointerIndex: x,
		small:        o.SmallOffset / 4,
		large:        o.LargeOffset / 4,
		depth:        o.MaxDepth,
		pool:         max(o.MaxPaths, minPathPool),
		budget:       min(max(totalChainStates/targets, minChainStates), maxChainStates),
	}
}

// pathSet is the result of a search.
type pathSet struct {
	target uint64
	states []chainState // those the leaves need
	leaves []chainLeaf  // sorted by cost
}

// run searches the paths to target. It adds share to p.
func (s *pathSearch) run(
	ctx context.Context, target uint64, p *work.Progress, share uint64,
) (*pathSet, error) {
	told := uint64(0)
	defer func() { p.Add(share - told) }()
	word, ok := s.word(target)
	if !ok {
		return &pathSet{target: target}, nil
	}
	s.reset(target, word)

	steps := 0
	for c, ok := s.pop(); ok; c, ok = s.pop() {
		n := s.step(c)
		if steps += n; steps > stateSteps*s.budget {
			return s.result(), nil
		}
		if steps&^4095 == (steps-n)&^4095 {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		d := uint64(float64(share) * float64(len(s.states)) / float64(s.budget+1))
		p.Add(d - told)
		told = d
	}
	return s.result(), ctx.Err()
}

// reset starts the search of the paths to target, held by word.
func (s *pathSearch) reset(target uint64, word uint32) {
	if s.visited == nil {
		s.visited = make([]uint64, 1<<bits.Len(uint(2*s.budget-1)))
	} else {
		clear(s.visited)
	}
	s.target, s.limit, s.cost = target, noParent, 0
	s.states, s.leaves = s.states[:0], s.leaves[:0]
	for i := range s.queue {
		s.queue[i] = s.queue[i][:0]
	}
	if s.root(word) != nil {
		s.leaves = append(s.leaves, chainLeaf{loc: word, parent: noParent})
	}
	s.states = append(s.states, chainState{loc: word, parent: noParent})
	s.push(costLevel, chainCursor{state: 0, static: cursorNew})
}

// pop takes the cheapest cursor of the queue. It returns false when nothing
// better than the leaves is left.
func (s *pathSearch) pop() (chainCursor, bool) {
	for len(s.queue[s.cost]) == 0 {
		s.cost++
		if int(s.cost) == len(s.queue) || s.cost > s.limit {
			return chainCursor{}, false
		}
	}
	q := s.queue[s.cost]
	s.queue[s.cost] = q[:len(q)-1]
	return q[len(q)-1], true
}

// step looks at c. It returns about the number of pointers seen.
func (s *pathSearch) step(c chainCursor) int {
	switch c.static {
	case cursorNew:
		loc := s.states[c.state].loc
		s.advance(chainCursor{c.state, s.refs.upTo(loc), s.static.upTo(loc), 0})
		return 1
	case cursorGroup:
		lo := s.refs.group(c.refs)
		s.extend(c.state, lo, c.refs)
		return 1 + int(c.refs-lo)
	}
	return 1 + s.visit(c)
}

// push queues c, not below the cost being looked at.
func (s *pathSearch) push(cost uint32, c chainCursor) {
	for int(cost) >= len(s.queue) {
		s.queue = append(s.queue, nil)
	}
	s.queue[cost] = append(s.queue[cost], c)
}

// nearest returns the pointed word nearest to the state of c among those
// left to c.
func (s *pathSearch) nearest(c chainCursor) (w uint32, ok bool) {
	if c.refs > 0 {
		w, ok = uint32(s.refs.list[c.refs-1]>>32), true
	}
	if c.static > 0 {
		w, ok = max(w, uint32(s.static.list[c.static-1]>>32)), true
	}
	return w, ok
}

// advance queues c at the cost of its next object, if it has one.
func (s *pathSearch) advance(c chainCursor) {
	w, ok := s.nearest(c)
	st := &s.states[c.state]
	if !ok || w < s.ranges[s.rangeN[st.loc/pageWords]].word {
		return
	}
	off := st.loc - w
	cost := uint32(st.cost) + costLevel + log8(off)/3 + log8(c.crossed)*5/4
	if off > s.small {
		if off > s.large || st.large {
			return
		}
		cost += costLarge
	}
	s.push(cost, c)
}

// visit looks at the next object of c: the static pointers to it end a path,
// the others extend one. It returns the number of pointers seen.
func (s *pathSearch) visit(c chainCursor) int {
	w, _ := s.nearest(c)
	n := 0
	off := s.states[c.state].loc - w
	if c.static > 0 && uint32(s.static.list[c.static-1]>>32) == w {
		lo := s.static.group(c.static)
		n += int(c.static - lo)
		cost := s.cost + log8(c.static-lo-1)/2
		for _, ref := range s.static.list[lo:c.static] {
			s.leaf(chainLeaf{loc: uint32(ref), parent: c.state, off: off, cost: cost})
		}
		c.static = lo
	}
	if c.refs > 0 && uint32(s.refs.list[c.refs-1]>>32) == w {
		lo := s.refs.group(c.refs)
		// One of many pointers to a shared object is rarely the one the
		// game uses.
		extra := log8(c.refs-lo-1) / 2
		switch {
		case !s.extendable(c.state):
		case extra > 0:
			s.push(s.cost+extra,
				chainCursor{state: c.state, refs: c.refs, static: cursorGroup})
		default:
			n += int(c.refs - lo)
			s.extend(c.state, lo, c.refs)
		}
		c.refs = lo
	}
	c.crossed++
	s.advance(c)
	return n
}

// extendable reports whether a pointer to the state can itself be reached
// by a pointer.
func (s *pathSearch) extendable(state uint32) bool {
	return int(s.states[state].depth)+2 <= s.depth && len(s.states) <= s.budget
}

// extend adds the pointers refs.list[lo:hi], all to the same object, to the
// path of state.
func (s *pathSearch) extend(state, lo, hi uint32) {
	if !s.extendable(state) {
		return
	}
	st := s.states[state]
	off := st.loc - uint32(s.refs.list[lo]>>32)
	next := chainState{
		parent: state,
		off:    off,
		cost:   uint16(s.cost),
		depth:  st.depth + 1,
		large:  st.large || off > s.small,
	}
	for _, ref := range s.refs.list[lo:hi] {
		next.loc = uint32(ref)
		if len(s.states) > s.budget {
			return
		}
		if s.inPath(state, next.loc) || !s.admit(next.loc, next.large) {
			continue
		}
		s.push(s.cost+costLevel,
			chainCursor{state: uint32(len(s.states)), static: cursorNew})
		s.states = append(s.states, next)
	}
}

// inPath reports whether the path of state goes through the word loc.
func (s *pathSearch) inPath(state, loc uint32) bool {
	for ; state != noParent; state = s.states[state].parent {
		if s.states[state].loc == loc {
			return true
		}
	}
	return false
}

// admit counts a new suffix of (loc, large). It returns false when it has
// enough of them: they came cheapest first.
func (s *pathSearch) admit(loc uint32, large bool) bool {
	key := uint64(loc) << 1
	if large {
		key |= 1
	}
	key++
	mask := uint64(len(s.visited) - 1)
	for i := mix64(key) & mask; ; i = (i + 1) & mask {
		switch e := s.visited[i]; {
		case e == 0:
			s.visited[i] = key<<8 | 1
			return true
		case e>>8 == key:
			if e&0xFF >= maxSuffixes {
				return false
			}
			s.visited[i]++
			return true
		}
	}
}

func mix64(v uint64) uint64 {
	v = (v ^ v>>32) * 0x9E3779B97F4A7C15
	v = (v ^ v>>29) * 0xBF58476D1CE4E5B9
	return v ^ v>>32
}

// leaf adds l to the leaves, at the cost of its module.
func (s *pathSearch) leaf(l chainLeaf) {
	switch s.tiers[s.root(l.loc).module] {
	case tierGame:
		l.cost += costGameModule
	case tierOther:
		l.cost += costOther
	}
	if l.cost > s.limit {
		return
	}
	s.leaves = append(s.leaves, l)
	if len(s.leaves) >= 4*s.pool {
		s.trim()
	}
}

// trim keeps the best leaves, in order.
func (s *pathSearch) trim() {
	slices.SortFunc(s.leaves, func(a, b chainLeaf) int {
		return cmp.Or(cmp.Compare(a.cost, b.cost), cmp.Compare(a.loc, b.loc),
			cmp.Compare(a.parent, b.parent))
	})
	if len(s.leaves) >= s.pool {
		s.leaves = s.leaves[:s.pool]
		s.limit = s.leaves[s.pool-1].cost
	}
}

// result returns the leaves with a copy of the states they need.
func (s *pathSearch) result() *pathSet {
	s.trim()
	set := &pathSet{target: s.target, leaves: slices.Clone(s.leaves)}
	moved := map[uint32]uint32{noParent: noParent}
	var move func(uint32) uint32
	move = func(i uint32) uint32 {
		to, ok := moved[i]
		if !ok {
			st := s.states[i]
			st.parent = move(st.parent)
			to = uint32(len(set.states))
			set.states = append(set.states, st)
			moved[i] = to
		}
		return to
	}
	for i := range set.leaves {
		set.leaves[i].parent = move(set.leaves[i].parent)
	}
	return set
}

// offsets appends to buf the offsets of l in words, in the order of
// ResolvePointer.
func (p *pathSet) offsets(l chainLeaf, buf []uint32) []uint32 {
	if l.parent == noParent {
		return buf
	}
	buf = append(buf, l.off)
	for i := l.parent; p.states[i].parent != noParent; i = p.states[i].parent {
		buf = append(buf, p.states[i].off)
	}
	return buf
}

// paths returns the first n paths.
func (p *pathSet) paths(x *pointerIndex, n int) []Path {
	n = min(n, len(p.leaves))
	out := make([]Path, 0, n)
	var words []uint32
	for _, l := range p.leaves[:n] {
		r := x.root(l.loc)
		m := &x.src.mods[r.module]
		path := Path{Module: m.Name, Offset: x.addr(l.loc) - m.Base}
		tail := p.target & 3 // words are 4-aligned, the target may not be
		if words = p.offsets(l, words[:0]); len(words) == 0 {
			path.Offset += tail
		} else {
			path.Offsets = make([]int64, len(words))
			for i, w := range words {
				path.Offsets[i] = int64(w) * 4
			}
			path.Offsets[len(words)-1] += int64(tail)
		}
		out = append(out, path)
	}
	return out
}

// shareBonus lowers the cost of the paths whose static variable and first
// offsets also lead to other targets, and sorts them again. The values of
// one table are reached through the same objects; a coincidence rarely
// reaches several of them. The gain of a longer prefix is about the cost of
// the dereferences it takes, so sharing does not favor needless detours.
func shareBonus(sets []*pathSet) {
	if len(sets) < 2 {
		return
	}
	total := 0
	for _, set := range sets {
		total += len(set.leaves) * MaxDepth
	}
	total = min(total, maxSharedEntries)
	if total == 0 {
		return
	}
	table := make(prefixTable, 1<<bits.Len(uint(2*total)))
	for i, set := range sets {
		table.add(set, 1<<i, total/len(sets))
	}
	for _, set := range sets {
		table.lowerCosts(set)
	}
}

// prefixTable gives the targets, one bit each, that the prefixes of paths
// lead to. It is a hash table with open addressing, where a key of 0 is a
// free entry.
type prefixTable []struct{ key, targets uint64 }

func (t prefixTable) find(key uint64) int {
	mask := uint64(len(t) - 1)
	i := key & mask
	for t[i].key != key && t[i].key != 0 {
		i = (i + 1) & mask
	}
	return int(i)
}

// add records the target of set for the prefixes of its best paths, quota
// at most.
func (t prefixTable) add(set *pathSet, target uint64, quota int) {
	var words []uint32
	for _, l := range set.leaves[:min(quota/MaxDepth, len(set.leaves))] {
		words = set.offsets(l, words[:0])
		eachPrefix(l, words, func(_ int, key uint64) {
			e := &t[t.find(key)]
			e.key = key
			e.targets |= target
		})
	}
}

// lowerCosts applies the bonus to the paths of set.
func (t prefixTable) lowerCosts(set *pathSet) {
	var words []uint32
	for i := range set.leaves {
		l := &set.leaves[i]
		best := uint32(0)
		words = set.offsets(*l, words[:0])
		eachPrefix(*l, words, func(n int, key uint64) {
			if c := bits.OnesCount64(t[t.find(key)].targets); c > 1 {
				weight := [...]uint32{2, 8, 12}[min(n, 2)] // in quarters
				best = max(best, log8(uint32(c-1))*weight/4)
			}
		})
		l.cost -= min(best, l.cost)
	}
	slices.SortStableFunc(set.leaves,
		func(a, b chainLeaf) int { return cmp.Compare(a.cost, b.cost) })
}

// eachPrefix calls fn with the hash of the static variable of l, then of it
// and the first n offsets, but not of the whole path. words are the offsets.
func eachPrefix(l chainLeaf, words []uint32, fn func(n int, key uint64)) {
	key := mix64(uint64(l.loc)+1) | 1
	for n, w := range words {
		fn(n, key)
		key = mix64(key+uint64(w)) | 1
	}
}
