// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package work runs a task on several processors, with cancellation, progress
// and the first error.
package work

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"runtime/debug"
	"sync"
)

var (
	// ErrCanceled is returned when Cancel (or Reset) interrupted the
	// scan. The results, the undo state and the round are left as they
	// were before the scan. It wraps context.Canceled.
	ErrCanceled = fmt.Errorf("scan canceled: %w", context.Canceled)
	// ErrPanic is wrapped by PanicError.
	ErrPanic = errors.New("scan worker panicked")
)

// PanicError is returned when a scan worker goroutine panicked. The
// panic is recovered (the program keeps running), the scan is canceled and
// its results are discarded. It unwraps to ErrPanic.
type PanicError struct {
	Value any    // the value passed to panic
	Stack []byte // stack of the panicking goroutine
}

func (e *PanicError) Error() string {
	return fmt.Sprintf("%v: %v", ErrPanic, e.Value)
}

func (e *PanicError) Unwrap() error { return ErrPanic }

// Run is the state of one scan: its own context (so that a Cancel
// only affects the scan in progress) and the first worker failure.
type Run struct {
	Ctx    context.Context
	Cancel context.CancelFunc
	mu     sync.Mutex
	err    error
}

func New(parent context.Context) *Run {
	ctx, cancel := context.WithCancel(parent)
	return &Run{Ctx: ctx, Cancel: cancel}
}

// Recover must be deferred in every worker goroutine, after the
// other defers (so that it runs first): it recovers a panic into run.err
// and cancels the scan, so that a worker failure never kills the program
// and the deferred resume of a paused process always runs.
func (run *Run) Recover() {
	if v := recover(); v != nil {
		run.recovered(v, nil)
	}
}

// RecoverAs is Recover with a classifier: when classify
// returns a non-nil error for the panic value, that error is the failure
// of the scan instead of a PanicError.
func (run *Run) RecoverAs(classify func(v any) error) {
	if v := recover(); v != nil {
		run.recovered(v, classify)
	}
}

func (run *Run) recovered(v any, classify func(v any) error) {
	var err error
	if classify != nil {
		err = classify(v)
	}
	if err == nil {
		err = &PanicError{Value: v, Stack: debug.Stack()}
	}
	run.Fail(err)
}

// Fail records err as the failure of the scan (the first one wins) and
// cancels it.
func (run *Run) Fail(err error) {
	run.mu.Lock()
	if run.err == nil {
		run.err = err
	}
	run.mu.Unlock()
	run.Cancel()
}

// Failure returns why the scan must be discarded, or nil.
func (run *Run) Failure() error {
	run.mu.Lock()
	defer run.mu.Unlock()
	if run.err != nil {
		return run.err
	}
	if run.Ctx.Err() != nil {
		return ErrCanceled
	}
	return nil
}

// Do runs fn in n goroutines at most and returns the first failure.
// The context given to fn is canceled by a failure.
func Do(ctx context.Context, n int, fn func(context.Context) error) error {
	run := New(ctx)
	defer run.Cancel()
	var wg sync.WaitGroup
	for range min(n, runtime.GOMAXPROCS(0)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer run.Recover()
			if err := fn(run.Ctx); err != nil {
				run.Fail(err)
			}
		}()
	}
	wg.Wait()
	if err := ctx.Err(); err != nil {
		return err
	}
	return run.Failure()
}
