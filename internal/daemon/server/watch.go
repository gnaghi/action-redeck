// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

// Watching what writes a value: which instructions did while the user plays,
// and how the value changed. This writes nothing to the game and stops no
// thread.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"math"
	"net/http"
	"os"
	"slices"
	"strconv"
	"sync"
	"time"

	"redeck/internal/cheats/ct"
	"redeck/internal/daemon/api"
	"redeck/internal/daemon/guard"
	"redeck/internal/memory/patch"
	"redeck/internal/memory/proc"
	"redeck/internal/memory/scanner"
	"redeck/internal/memory/watch"
)

const (
	watchTime    = 5 * time.Minute
	watchTick    = 10 * time.Millisecond
	watchRefresh = 200 * time.Millisecond // new threads
	watchEvent   = 250 * time.Millisecond
	// maxWatchHits stops the watch of a value that is written all the time:
	// every write costs the game a few microseconds.
	maxWatchHits = 200000
	maxWriters   = 20
	// sharedHits is how many runs of an instruction are enough to know
	// whether it writes to other addresses.
	sharedHits = 1000
	maxShared  = 1000
)

// Reasons of the end of a watch.
const (
	watchStopped = "stopped"
	watchTimeout = "timeout"
	watchTooMany = "too_frequent"
	watchLost    = "process_lost"
	watchFailed  = "failed"
)

// Reasons why no cheat can be made of an instruction.
const (
	writerUnknown  = "unknown_instruction"
	writerOwn      = "own_code"
	writerNoEffect = "not_supported"
)

type valueChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// writerView is an instruction that wrote the value.
type writerView struct {
	ID     string  `json:"id"`
	Hits   int     `json:"hits"`
	Module *string `json:"module"`
	Offset *string `json:"offset"`
	// Ups and Downs count the changes seen of the value.
	Ups   int          `json:"ups"`
	Downs int          `json:"downs"`
	Last  *valueChange `json:"last"`
	// Shared is the number of other addresses it writes to, null when it has
	// not run enough to tell.
	Shared  *int        `json:"shared"`
	Effects []ct.Effect `json:"effects"`
	Reason  string      `json:"reason,omitempty"`
}

type watchView struct {
	ID      string       `json:"id"`
	Running bool         `json:"running"`
	Reason  string       `json:"reason,omitempty"`
	Addr    string       `json:"addr"`
	Type    string       `json:"type"`
	Value   *string      `json:"value"`
	Writers []writerView `json:"writers"`
}

type writer struct {
	view    writerView
	pc      uint64 // of the instruction, 0 when it is not known
	site    ct.WriteSite
	target  uint64 // where it wrote, for our value
	point   int    // watchpoint of its runs, -1 for none
	runs    int
	from    int // hits when point started
	learned bool
	others  map[uint64]bool
}

type cheatWatch struct {
	id, key string
	proc    procIdentity
	addr    uint64
	typ     scanner.Type
	size    int
	cancel  context.CancelFunc
	done    chan struct{}

	mu      sync.Mutex
	running bool
	reason  string
	value   []byte
	writers []*writer
}

func (w *cheatWatch) view() watchView {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.viewLocked()
}

func (w *cheatWatch) viewLocked() watchView {
	v := watchView{
		ID:      w.id,
		Running: w.running,
		Reason:  w.reason,
		Addr:    api.FormatAddr(w.addr),
		Type:    api.TypeName(w.typ),
		Writers: make([]writerView, len(w.writers)),
	}
	if w.value != nil {
		s := api.FormatRaw(w.typ, w.value)
		v.Value = &s
	}
	for i, x := range w.writers {
		v.Writers[i] = x.view
	}
	return v
}

func errWatch(err error) *api.Error {
	if errors.Is(err, watch.ErrBusy) {
		return api.NewError(http.StatusConflict, "watch_busy",
			"Un autre outil surveille déjà ce jeu",
			"Another tool is already watching this game")
	}
	return api.NewError(http.StatusConflict, "watch_unavailable",
		"Ce système ne permet pas de surveiller les écritures du jeu",
		"This system does not allow watching what the game writes")
}

// startWatch begins to watch the value at addr; the previous watch ends.
func (s *session) startWatch(key string, addr uint64, typ scanner.Type) (*watchView, *api.Error) {
	size := typ.ByteSize()
	s.mu.Lock()
	id := s.id
	s.mu.Unlock()
	if id.pid == 0 {
		return nil, api.ErrNoProcess()
	}
	regions, e := s.writeGuard(id)
	if e != nil {
		return nil, e
	}
	if r := guard.Check(regions, addr, size); r == guard.ReasonOutside || r == guard.ReasonGuard {
		return nil, api.ErrField("addr",
			"Cette adresse n'est plus celle d'une valeur du jeu",
			"This address is no longer a value of the game").With("reason", r)
	}
	s.endWatch("")
	points := watch.New(id.pid)
	n := size
	for addr%uint64(n) != 0 {
		n /= 2
	}
	point, err := points.Add(watch.Write, addr, n)
	if err != nil {
		points.Close()
		if !id.alive() {
			s.lose(id)
			return nil, api.ErrProcessLost(id.pid)
		}
		s.srv.logf("watch in pid %d: %v", id.pid, err)
		return nil, errWatch(err)
	}
	w := &cheatWatch{
		id:      api.NewID(),
		key:     key,
		proc:    id,
		addr:    addr,
		typ:     typ,
		size:    size,
		running: true,
		done:    make(chan struct{}),
	}
	w.value = w.read()
	var ctx context.Context
	s.locked(func() {
		if s.closed || s.id != id {
			e = api.ErrProcessLost(id.pid)
			return
		}
		if s.watch != nil && s.watch.view().Running { // another client was faster
			e = errWatch(watch.ErrBusy)
			return
		}
		ctx, w.cancel = s.procContextLocked(context.Background(), id, watchTime)
		s.watch = w
	})
	if e != nil {
		points.Close()
		return nil, e
	}
	v := w.view()
	go s.runWatch(ctx, w, points, point)
	return &v, nil
}

// endWatch stops the watch and waits for its end. An empty id means any.
func (s *session) endWatch(id string) bool {
	s.mu.Lock()
	w := s.watch
	s.mu.Unlock()
	if w == nil || id != "" && w.id != id {
		return false
	}
	w.cancel()
	<-w.done
	return true
}

// currentWatch returns the last watch of the attached process.
func (s *session) currentWatch(key string) *cheatWatch {
	s.mu.Lock()
	defer s.mu.Unlock()
	if w := s.watch; w != nil && w.proc == s.id && w.key == key {
		return w
	}
	return nil
}

func (w *cheatWatch) read() []byte {
	buf, ok, err := proc.ReadValues(w.proc.pid, []uint64{w.addr}, w.size)
	if err != nil || !ok[0] {
		return nil
	}
	return buf
}

// runWatch follows the value until ctx ends, then sends the last event.
func (s *session) runWatch(ctx context.Context, w *cheatWatch, points *watch.Watcher, point int) {
	reason := watchFailed
	defer func() {
		points.Close()
		w.cancel()
		w.mu.Lock()
		w.running, w.reason = false, reason
		v := w.viewLocked()
		w.mu.Unlock()
		s.srv.hub.broadcast(event{"type": "cheat_watch", "key": w.key, "watch": v})
		close(w.done)
	}()
	defer s.srv.recoverGoroutine("cheat watch")

	mem, err := openMem(w.proc.pid)
	if err != nil {
		reason = watchLost
		return
	}
	defer mem.Close()
	if !w.proc.alive() {
		reason = watchLost
		return
	}

	r := &watchRun{
		s:         s,
		w:         w,
		points:    points,
		point:     point,
		mem:       mem,
		byNext:    map[uint64]*writer{},
		pending:   map[*writer]bool{},
		refreshed: time.Now(),
		sent:      time.Now(),
	}
	tick := time.NewTicker(watchTick)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			reason = w.endReason(ctx)
			return
		case <-tick.C:
		}
		// reason stays watchFailed in a step, in case it panics.
		if end := r.step(); end != "" {
			reason = end
			return
		}
	}
}

// endReason tells why ctx ended.
func (w *cheatWatch) endReason(ctx context.Context) string {
	switch {
	case !w.proc.alive():
		return watchLost
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return watchTimeout
	}
	return watchStopped
}

// watchRun is what the goroutine of a watch remembers between two steps.
type watchRun struct {
	s      *session
	w      *cheatWatch
	points *watch.Watcher
	point  int // watchpoint of the value
	mem    *os.File

	byNext    map[uint64]*writer // by the address after the instruction
	pending   map[*writer]bool   // that wrote since the last change
	age       int                // steps since pending is not empty
	total     int                // writes seen
	refreshed time.Time
	sent      time.Time
	changed   bool // since the last event
}

// step takes what the watchpoints noted since the last one. It returns the
// reason when the watch must end, else "".
func (r *watchRun) step() string {
	if time.Since(r.refreshed) >= watchRefresh {
		if end := r.refresh(); end != "" {
			return end
		}
	}
	fresh, wrote := r.poll()
	for _, h := range fresh {
		x := r.s.newWriter(r.w, r.mem, h) // reads the game: without the lock
		r.w.mu.Lock()
		x.view.ID = strconv.Itoa(len(r.w.writers) + 1)
		r.w.writers = append(r.w.writers, x)
		r.w.mu.Unlock()
		r.byNext[h.PC] = x
		r.pending[x] = true
	}
	if v := r.update(wrote || len(fresh) > 0); v != nil {
		r.s.srv.hub.broadcast(event{"type": "cheat_watch", "key": r.w.key, "watch": *v})
	}
	if r.total >= maxWatchHits {
		return watchTooMany
	}
	return ""
}

// refresh covers the threads started since the last time.
func (r *watchRun) refresh() string {
	r.refreshed = time.Now()
	if !r.w.proc.alive() {
		return watchLost
	}
	err := r.points.Refresh()
	switch {
	case err == nil:
		return ""
	case errors.Is(err, proc.ErrProcessNotFound):
		return watchLost
	}
	r.s.srv.logf("watch in pid %d: %v", r.w.proc.pid, err)
	return watchFailed
}

// poll counts the hits. fresh has one hit of each instruction not known yet;
// wrote tells whether the value was written.
func (r *watchRun) poll() (fresh []watch.Hit, wrote bool) {
	w := r.w
	w.mu.Lock()
	defer w.mu.Unlock()
	lost := r.points.Poll(func(n int, h watch.Hit) {
		if n != r.point {
			for _, x := range w.writers {
				if x.point == n {
					x.ran(h)
				}
			}
			return
		}
		r.total++
		wrote = true
		if x := r.byNext[h.PC]; x != nil {
			x.view.Hits++
			r.pending[x] = true
			return
		}
		seen := func(f watch.Hit) bool { return f.PC == h.PC }
		if len(w.writers)+len(fresh) < maxWriters && !slices.ContainsFunc(fresh, seen) {
			fresh = append(fresh, h)
		}
	})
	r.total += int(lost[r.point])
	return fresh, wrote
}

// update reads the value again and returns the view to send, if any.
func (r *watchRun) update(wrote bool) *watchView {
	w := r.w
	w.mu.Lock()
	defer w.mu.Unlock()
	if now := w.read(); now != nil {
		if w.value != nil && !bytes.Equal(now, w.value) {
			w.attribute(r.pending, w.value, now)
			clear(r.pending)
			r.age, r.changed = 0, true
		} else if len(r.pending) > 0 {
			if r.age++; r.age > 2 { // written with the same value
				clear(r.pending)
				r.age = 0
			}
		}
		w.value = now
	}
	for _, x := range w.writers {
		r.changed = r.followWriter(x) || r.changed
	}
	r.changed = r.changed || wrote
	if !r.changed || time.Since(r.sent) < watchEvent {
		return nil
	}
	v := w.viewLocked()
	r.sent, r.changed = time.Now(), false
	return &v
}

// followWriter puts a watchpoint on the instruction of x until it ran enough
// to know where it writes. It tells whether the view of x changed.
func (r *watchRun) followWriter(x *writer) (changed bool) {
	if x.point >= 0 && x.runs == 0 && x.view.Hits-x.from >= 5 {
		// It writes but never runs: this is not where it starts.
		x.pc = 0
		x.view.Effects, x.view.Reason = []ct.Effect{}, writerUnknown
		r.points.Remove(x.point)
		x.point = -1
		changed = true
	}
	if x.point >= 0 && x.runs >= sharedHits {
		r.points.Remove(x.point)
		x.point = -1
		changed = true
	}
	if x.point < 0 && !x.learned && x.pc != 0 {
		if n, err := r.points.Add(watch.Exec, x.pc, 0); err == nil {
			x.point, x.learned, x.from = n, true, x.view.Hits
		}
	}
	return changed
}

// ran notes one run of the instruction.
func (x *writer) ran(h watch.Hit) {
	x.runs++
	if to, ok := x.site.Address(&h.Regs, x.pc); ok && to != x.target &&
		len(x.others) < maxShared {
		x.others[to] = true
	}
	if n := len(x.others); n > 0 || x.runs >= 3 {
		x.view.Shared = &n
	}
}

// attribute tells which instruction changed the value, when only one ran.
func (w *cheatWatch) attribute(pending map[*writer]bool, from, to []byte) {
	if len(pending) != 1 {
		return
	}
	for x := range pending {
		if less(w.typ, from, to) {
			x.view.Ups++
		} else {
			x.view.Downs++
		}
		x.view.Last = &valueChange{api.FormatRaw(w.typ, from), api.FormatRaw(w.typ, to)}
	}
}

// less compares two values of a number type.
func less(typ scanner.Type, a, b []byte) bool {
	pad := func(b []byte) uint64 {
		return binary.LittleEndian.Uint64(
			append(slices.Clone(b), make([]byte, 8-len(b))...),
		)
	}
	x, y := pad(a), pad(b)
	switch api.TypeName(typ) {
	case "float32", "float64":
		if len(a) == 4 {
			return math.Float32frombits(uint32(x)) < math.Float32frombits(uint32(y))
		}
		return math.Float64frombits(x) < math.Float64frombits(y)
	case "uint8", "uint16", "uint32", "uint64":
		return x < y
	}
	shift := 64 - 8*len(a)
	return int64(x<<shift) < int64(y<<shift)
}

// readAround reads up to n bytes on each side of addr, less at the edge of
// what is mapped.
func readAround(mem *os.File, addr uint64, before, after int) (b, a []byte) {
	const page = 4096
	a = make([]byte, after)
	n, _ := mem.ReadAt(a, int64(addr))
	a = a[:n]
	for before > 0 {
		if uint64(before) <= addr {
			b = make([]byte, before)
			if n, _ := mem.ReadAt(b, int64(addr)-int64(before)); n == before {
				return b, a
			}
		}
		if in := int(addr % page); before > in {
			before = (before - in - 1) / page * page // one page less
			before += in
			if before == in && in == 0 {
				break
			}
			continue
		}
		break
	}
	return nil, a
}

// newWriter describes the instruction behind the first hit of a new address.
func (s *session) newWriter(w *cheatWatch, mem *os.File, h watch.Hit) *writer {
	x := &writer{
		point:  -1,
		others: map[uint64]bool{},
		view:   writerView{Hits: 1, Effects: []ct.Effect{}, Reason: writerUnknown},
	}
	before, after := readAround(mem, h.PC, ct.CodeAround, ct.CodeAround)
	active := s.activeCode(w.proc) // the script must hold without them
	mods, _ := proc.ReadModules(w.proc.pid)
	var mod *proc.Module
	for i := range mods {
		if h.PC > mods[i].Base && h.PC <= mods[i].End() {
			mod = &mods[i]
			name, off := mods[i].Name, api.FormatAddr(h.PC-mods[i].Base)
			x.view.Module, x.view.Offset = &name, &off
		}
	}
	n, ok := ct.Written(before, h.Bits, &h.Regs, w.addr, w.size, h.PC)
	if !ok {
		return x
	}
	x.pc = h.PC - uint64(n)
	split := len(before) - n
	x.site = ct.WriteSite{
		Bits:   h.Bits,
		Before: before[:split],
		Code:   append(slices.Clone(before[split:]), after...),
		Type:   api.TypeName(w.typ),
	}
	x.target, _ = x.site.Address(&h.Regs, x.pc)
	x.site.Exact = x.target == w.addr
	if s.ownCode(w.proc, x.pc, n) {
		x.view.Reason = writerOwn
		x.pc = 0
		return x
	}
	unpatch(x.site.Before, x.pc-uint64(split), active)
	unpatch(x.site.Code, x.pc, active)
	if mod != nil {
		off := api.FormatAddr(x.pc - mod.Base)
		x.view.Offset = &off
		x.site.Module, x.site.Start, x.site.End = mod.Name, mod.Base, mod.End()
		b, a := readAround(mem, x.pc, int(min(jumpWindow, x.pc-mod.Base)),
			int(min(jumpWindow, mod.End()-x.pc)))
		unpatch(b, x.pc-uint64(len(b)), active)
		unpatch(a, x.pc, active)
		x.site.FindJumps(append(b, a...), len(b))
	}
	x.view.Effects = append(x.view.Effects, x.site.Effects()...)
	if x.view.Reason = ""; len(x.view.Effects) == 0 {
		x.view.Reason = writerNoEffect
	}
	return x
}

// ownCode tells whether the instruction is one this daemon put there: the
// original one comes back when its cheat is disabled.
func (s *session) ownCode(id procIdentity, pc uint64, n int) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	in := func(p patch.Patch) bool {
		return p.Addr < pc+uint64(n) && pc < p.Addr+uint64(len(p.Original))
	}
	if s.roomsOf == id {
		for _, r := range s.rooms {
			if in(r.text) {
				return true
			}
		}
	}
	for _, p := range s.patches {
		if s.id == id && slices.ContainsFunc(p.patches, in) {
			return true
		}
	}
	return false
}

func (s *Server) handleWatchStart(w http.ResponseWriter, r *http.Request, key string) {
	var req struct {
		Addr string `json:"addr"`
		Type string `json:"type"`
	}
	if !decodeBody(w, r, &req, false) {
		return
	}
	addr, ok := api.ParseAddr(req.Addr)
	if !ok {
		api.WriteError(w, api.ErrField("addr", "Adresse invalide", "Invalid address"))
		return
	}
	typ, e := api.ParseType(req.Type)
	if e == nil && typ.VariableSize() {
		e = api.ErrField("type", "Seul un nombre peut être surveillé",
			"Only a number can be watched")
	}
	if e != nil {
		api.WriteError(w, e)
		return
	}
	v, e := s.session.startWatch(key, addr, typ)
	respond(w, v, e)
}

func (s *Server) handleWatchGet(w http.ResponseWriter, r *http.Request, key string) {
	out := map[string]any{"watch": nil}
	if x := s.session.currentWatch(key); x != nil {
		out["watch"] = x.view()
	}
	api.WriteJSON(w, http.StatusOK, out)
}

func (s *Server) handleWatchStop(w http.ResponseWriter, r *http.Request, key string) {
	stopped := false
	if x := s.session.currentWatch(key); x != nil {
		stopped = x.view().Running && s.session.endWatch(x.id)
	}
	api.WriteJSON(w, http.StatusOK, map[string]any{"stopped": stopped})
}
