// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package work

import "context"

// Gate lets one holder in at a time.
type Gate chan struct{}

func NewGate() Gate { return make(Gate, 1) }

func (g Gate) Acquire(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case g <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (g Gate) Release() { <-g }
