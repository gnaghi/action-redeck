// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package proc

// Used by the tests of the packages that pause a process.

// PausedCount returns the number of processes paused now.
func PausedCount() int {
	pauses.Lock()
	defer pauses.Unlock()
	return len(pauses.paused)
}

// BlockPauses does what a shutdown signal does to the next pauses, or undoes
// it.
func BlockPauses(v bool) {
	pauses.Lock()
	pauses.blocked = v
	pauses.Unlock()
}
