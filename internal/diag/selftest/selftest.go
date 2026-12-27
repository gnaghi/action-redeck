// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package selftest checks the engine against a small program of its own: open,
// scan, write, read back. No game is needed.
package selftest

import (
	"bufio"
	"crypto/rand"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"redeck/internal/diag/report"
	"redeck/internal/memory/memscan"
	"redeck/internal/memory/scanner"
)

// Report is the output of selftest. OK is true when every step is ok.
type Report struct {
	Version string         `json:"version"`
	OK      bool           `json:"ok"`
	Steps   []report.Check `json:"steps"`
}

// stepIDs are the step IDs, in order.
var stepIDs = []string{
	"child",
	"open",
	"exact_scan",
	"write",
	"unknown_scan",
	"changed_scan",
	"pause_resume",
	"cleanup",
}

// hooks holds the test hooks of selftest.
type hooks struct {
	// spawn starts the child with the hidden command and its arguments.
	spawn func(args ...string) (*exec.Cmd, error)
	// procRoot is the /proc used to check the child's parent and state.
	procRoot string
	// replyTimeout bounds every answer of the child.
	replyTimeout time.Duration
	// beforeAsk and filterReply are test hooks around every request to
	// the child (nil in production).
	beforeAsk   func(pid int, req string)
	filterReply func(req, reply string) string
}

func defaultHooks() hooks {
	return hooks{
		spawn: func(args ...string) (*exec.Cmd, error) {
			exe, err := os.Executable()
			if err != nil {
				return nil, err
			}
			return exec.Command(exe, append([]string{ChildCommand}, args...)...), nil
		},
		procRoot:     "/proc",
		replyTimeout: 5 * time.Second,
	}
}

// childConn talks to the child over its stdin/stdout.
type childConn struct {
	cmd     *exec.Cmd
	stdin   io.WriteCloser
	lines   chan string
	done    chan error
	timeout time.Duration
	env     hooks
}

func (c *childConn) readLine() (string, error) {
	select {
	case s, ok := <-c.lines:
		if !ok {
			return "", errors.New("child exited")
		}
		return s, nil
	case <-time.After(c.timeout):
		return "", errors.New("child did not answer in time")
	}
}

func (c *childConn) ask(req string) (string, error) {
	if c.env.beforeAsk != nil {
		c.env.beforeAsk(c.cmd.Process.Pid, req)
	}
	if _, err := io.WriteString(c.stdin, req+"\n"); err != nil {
		return "", err
	}
	reply, err := c.readLine()
	if err == nil && c.env.filterReply != nil {
		reply = c.env.filterReply(req, reply)
	}
	return reply, err
}

// stop closes the child's stdin (it then exits), resumes it first in case
// it was left stopped, and kills it after the reply timeout.
func (c *childConn) stop() error {
	_ = c.cmd.Process.Signal(syscall.SIGCONT)
	_ = c.stdin.Close()
	select {
	case err := <-c.done:
		return err
	case <-time.After(c.timeout):
		_ = c.cmd.Process.Kill()
		return <-c.done
	}
}

func startChild(env hooks, value int32) (*childConn, error) {
	cmd, err := env.spawn("-value", strconv.FormatInt(int64(value), 10))
	if err != nil {
		return nil, err
	}
	cmd.Stderr = nil
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	c := &childConn{
		cmd:     cmd,
		stdin:   stdin,
		lines:   make(chan string, 4),
		done:    make(chan error, 1),
		timeout: env.replyTimeout,
		env:     env,
	}
	go func() {
		sc := bufio.NewScanner(stdout)
		for sc.Scan() {
			c.lines <- sc.Text()
		}
		close(c.lines)
		c.done <- cmd.Wait()
	}()
	return c, nil
}

// procState returns the state letter of /proc/<pid>/stat and the parent PID.
func procState(procRoot string, pid int) (byte, int, error) {
	b, err := os.ReadFile(filepath.Join(procRoot, strconv.Itoa(pid), "stat"))
	if err != nil {
		return 0, 0, err
	}
	s := string(b)
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0, 0, errors.New("malformed stat")
	}
	f := strings.Fields(s[i+1:])
	if len(f) < 2 || len(f[0]) != 1 {
		return 0, 0, errors.New("malformed stat")
	}
	ppid, err := strconv.Atoi(f[1])
	if err != nil {
		return 0, 0, errors.New("malformed stat")
	}
	return f[0][0], ppid, nil
}

func randomInt32() int32 {
	var b [4]byte
	_, _ = rand.Read(b[:])
	// Large positive values: few accidental matches in the child.
	return int32(0x40000000 | binary.LittleEndian.Uint32(b[:])&0x3fffffff)
}

// runner runs the steps and keeps their results.
type runner struct {
	env    hooks
	steps  []report.Check
	failed bool

	child  *childConn
	hello  hello
	pid    int
	addr   uint64 // of the tested value
	stable uint64 // of the value that never changes
	engine *memscan.Memscan
	pause  pauseWatch
}

func (r *runner) ok(id string, d map[string]any, fr, en string) bool {
	r.steps = append(r.steps, report.NewCheck(id, report.StatusOK, d, fr, en))
	return true
}

func (r *runner) fail(id string, d map[string]any, err error, fr, en string) bool {
	if d == nil {
		d = map[string]any{}
	}
	if err != nil {
		d["error"] = err.Error()
	}
	r.failed = true
	r.steps = append(r.steps, report.NewCheck(id, report.StatusFail, d, fr, en))
	return false
}

// Run runs every step on a child that runs this program with
// ChildCommand.
func Run() Report { return runWith(defaultHooks()) }

// runWith runs every step on a child copy of redeck; a failed
// step skips the following ones except cleanup. Only the child is opened,
// paused and written.
func runWith(env hooks) Report {
	r := &runner{env: env}
	v1 := randomInt32()
	v2 := v1 ^ 0x00ff00ff
	v3 := v2 + 12345
	_ = r.startChild(v1) && r.open() && r.exactScan(v1) && r.write(v2) &&
		r.unknownScan() && r.changedScan(v3) && r.checkResumed()
	r.cleanup()

	rep := Report{OK: !r.failed, Steps: r.steps}
	for _, id := range stepIDs {
		if !slices.ContainsFunc(r.steps, func(s report.Check) bool { return s.ID == id }) {
			rep.Steps = append(rep.Steps, report.NewCheck(id, report.StatusInfo, nil,
				"non exécuté (étape précédente en échec)",
				"not run (an earlier step failed)"))
		}
	}
	return rep
}

func (r *runner) startChild(value int32) bool {
	child, err := startChild(r.env, value)
	if err != nil {
		return r.fail("child", nil, err,
			"impossible de lancer le processus enfant", "cannot start the child process")
	}
	pid := child.cmd.Process.Pid
	hello, err := r.greet(child)
	d := map[string]any{"pid": pid, "ptracer": hello.Ptracer}
	if err != nil {
		r.fail("child", d, err,
			"le processus enfant ne répond pas correctement",
			"the child process does not answer correctly")
		_ = child.stop()
		return false
	}
	r.child, r.hello, r.pid = child, hello, pid
	fr, en := "PR_SET_PTRACER limité au parent", "PR_SET_PTRACER limited to the parent"
	if hello.Ptracer != "parent" {
		fr = "PR_SET_PTRACER indisponible (sans Yama, inutile)"
		en = "PR_SET_PTRACER unavailable (without Yama, not needed)"
	}
	return r.ok("child", d,
		fmt.Sprintf("processus enfant lancé (PID %d), %s", pid, fr),
		fmt.Sprintf("child process started (PID %d), %s", pid, en))
}

// greet reads the first line of the child. The PID in it must designate our
// own child: never another process.
func (r *runner) greet(child *childConn) (hello, error) {
	var hello hello
	line, err := child.readLine()
	if err != nil {
		return hello, err
	}
	if err := json.Unmarshal([]byte(line), &hello); err != nil {
		return hello, err
	}
	if pid := child.cmd.Process.Pid; hello.PID != pid {
		return hello, fmt.Errorf("child reports pid %d, started %d", hello.PID, pid)
	}
	_, ppid, err := procState(r.env.procRoot, hello.PID)
	if err != nil {
		return hello, err
	}
	if self := os.Getpid(); ppid != self || hello.PPID != self {
		return hello, fmt.Errorf("pid %d has parent %d, not %d", hello.PID, ppid, self)
	}
	return hello, nil
}

func (r *runner) open() bool {
	var err1, err2 error
	r.addr, err1 = parseHexAddr(r.hello.Addr)
	r.stable, err2 = parseHexAddr(r.hello.StableAddr)
	if err := errors.Join(err1, err2); err != nil {
		return r.fail("open", nil, err,
			"adresses de l'enfant illisibles", "unreadable child addresses")
	}
	r.engine = memscan.New()
	if err := r.engine.Open(r.pid); err != nil || r.engine.PID() != r.pid {
		return r.fail("open", nil, err,
			"le moteur ne peut pas ouvrir le processus enfant (ptrace_scope ? voir redeck doctor)",
			"the engine cannot open the child process (ptrace_scope? see redeck doctor)")
	}
	return r.ok("open", map[string]any{"pid": r.pid},
		"processus enfant ouvert par le moteur", "child process opened by the engine")
}

func (r *runner) found(addr uint64) bool { return r.engine.SearchInResults(addr) >= 0 }

// exactScan looks for the value, without a pause.
func (r *runner) exactScan(value int32) bool {
	t0 := time.Now()
	_, err := r.engine.FirstScan(scanner.NewInt32(value), memscan.ScanOptions{})
	n := r.engine.Count()
	d := map[string]any{"value": value, "results": n, "ms": time.Since(t0).Milliseconds()}
	if err == nil && !r.found(r.addr) {
		err = errors.New("known address not in the results")
	}
	if err != nil {
		return r.fail("exact_scan", d, err,
			"le scan exact ne trouve pas la valeur connue",
			"the exact scan does not find the known value")
	}
	return r.ok("exact_scan", d,
		fmt.Sprintf("valeur %d trouvée (%d résultat(s))", value, n),
		fmt.Sprintf("value %d found (%d result(s))", value, n))
}

// write changes the value at the known address only, then asks the child.
func (r *runner) write(value int32) bool {
	res, err := r.engine.ChangeValues([]uint64{r.addr}, scanner.NewInt32(value))
	got := ""
	if err == nil {
		got, err = r.child.ask("get")
	}
	d := map[string]any{"value": value, "written": res.Written, "child_sees": got}
	if err == nil && got != strconv.FormatInt(int64(value), 10) {
		err = fmt.Errorf("child sees %s, want %d", got, value)
	}
	if err != nil {
		return r.fail("write", d, err,
			"l'écriture n'est pas vue par l'enfant", "the child does not see the write")
	}
	return r.ok("write", d,
		fmt.Sprintf("%d écrit, relu par l'enfant", value),
		fmt.Sprintf("%d written, read back by the child", value))
}

// pauseWatch observes the pause of the child during the scans.
type pauseWatch struct {
	stopped, samples atomic.Int32
	leftStopped      []string // scans that did not resume it
}

func (r *runner) isStopped() (bool, error) {
	state, _, err := procState(r.env.procRoot, r.pid)
	return state == 'T' || state == 't', err
}

// pausedScan returns the options of a scan with the child paused.
func (r *runner) pausedScan() memscan.ScanOptions {
	return memscan.ScanOptions{PauseProcess: true, Progress: func(_, _ uint64) {
		r.pause.samples.Add(1)
		if stopped, err := r.isStopped(); err == nil && stopped {
			r.pause.stopped.Add(1)
		}
	}}
}

// checkRunning notes a scan after which the child is not running.
func (r *runner) checkRunning(scan string) {
	if stopped, err := r.isStopped(); err != nil || stopped {
		r.pause.leftStopped = append(r.pause.leftStopped, scan)
	}
}

func (r *runner) unknownScan() bool {
	t0 := time.Now()
	_, err := r.engine.FirstScanUnknown(scanner.Int32, r.pausedScan())
	r.checkRunning("unknown_scan")
	stats := r.engine.StorageStats()
	n := r.engine.Count()
	d := map[string]any{
		"results": n,
		"ms":      time.Since(t0).Milliseconds(),
		"storage": map[string]any{
			"mode":       stats.Mode,
			"anon_bytes": stats.AnonBytes,
			"file_bytes": stats.FileBytes,
		},
	}
	if err == nil && !r.found(r.addr) {
		err = errors.New("known address not in the results")
	}
	if err != nil {
		return r.fail("unknown_scan", d, err,
			"le scan de valeur inconnue a échoué", "the unknown-value scan failed")
	}
	return r.ok("unknown_scan", d,
		fmt.Sprintf("valeur inconnue : %d emplacements int32 mémorisés", n),
		fmt.Sprintf("unknown value: %d int32 slots remembered", n))
}

// changedScan lets the child change the value and looks for it, first as a
// value that changed, then by its new value.
func (r *runner) changedScan(value int32) bool {
	reply, err := r.child.ask("set " + strconv.FormatInt(int64(value), 10))
	if err == nil && reply != "ok" {
		err = fmt.Errorf("child answered %q", reply)
	}
	t0 := time.Now()
	if err == nil {
		_, err = r.engine.NextScanRelative(scanner.RelChanged, nil, r.pausedScan())
		r.checkRunning("changed_scan")
	}
	d := map[string]any{"results": r.engine.Count(), "ms": time.Since(t0).Milliseconds()}
	switch {
	case err != nil:
	case !r.found(r.addr):
		err = errors.New("changed value not in the results")
	case r.found(r.stable):
		err = errors.New("unchanged value reported as changed")
	default:
		want := scanner.NewInt32(value)
		_, err = r.engine.NextScanRelative(scanner.RelExact, want, r.pausedScan())
		r.checkRunning("exact_next_scan")
		d["exact_results"] = r.engine.Count()
		if err == nil && !r.found(r.addr) {
			err = errors.New("new value not in the results")
		}
	}
	if err != nil {
		return r.fail("changed_scan", d, err,
			"le scan « modifiée » a échoué", "the \"changed\" scan failed")
	}
	n := r.engine.Count()
	return r.ok("changed_scan", d,
		fmt.Sprintf("« modifiée » puis exacte %d : valeur retrouvée (%d résultat(s))", value, n),
		fmt.Sprintf("\"changed\" then exact %d: value found again (%d result(s))", value, n))
}

// checkResumed verifies that the child runs again: not stopped, and it answers.
func (r *runner) checkResumed() bool {
	pong, err := r.child.ask("ping")
	seen := r.pause.stopped.Load() > 0
	d := map[string]any{
		"stopped_during_scan": seen,
		"progress_samples":    r.pause.samples.Load(),
	}
	if err == nil && pong != "pong" {
		err = fmt.Errorf("child answered %q", pong)
	}
	if err == nil && len(r.pause.leftStopped) > 0 {
		err = fmt.Errorf("child left stopped after %s", strings.Join(r.pause.leftStopped, ", "))
	}
	if err != nil {
		return r.fail("pause_resume", d, err,
			"l'enfant est resté suspendu après un scan",
			"the child was left stopped after a scan")
	}
	if !seen {
		return r.ok("pause_resume", d,
			"enfant repris après chaque scan (scans trop courts pour observer la pause)",
			"child resumed after every scan (scans too short to observe the pause)")
	}
	return r.ok("pause_resume", d,
		"enfant suspendu pendant les scans puis repris",
		"child paused during the scans, then resumed")
}

func (r *runner) cleanup() {
	if r.child == nil {
		return
	}
	var errs []error
	if r.engine != nil {
		if err := r.engine.Close(); err != nil {
			errs = append(errs, fmt.Errorf("engine close: %w", err))
		}
	}
	if err := r.child.stop(); err != nil {
		errs = append(errs, fmt.Errorf("child exit: %w", err))
	}
	if _, _, err := procState(r.env.procRoot, r.pid); err == nil {
		errs = append(errs, fmt.Errorf("pid %d still exists", r.pid))
	}
	if err := errors.Join(errs...); err != nil {
		r.fail("cleanup", nil, err, "nettoyage incomplet", "incomplete cleanup")
		return
	}
	r.ok("cleanup", nil, "moteur fermé, processus enfant terminé",
		"engine closed, child process exited")
}

func parseHexAddr(s string) (uint64, error) {
	v, err := strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 64)
	if err != nil || !strings.HasPrefix(s, "0x") || v == 0 {
		return 0, fmt.Errorf("bad address %q", s)
	}
	return v, nil
}
