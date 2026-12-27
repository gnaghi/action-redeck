// Copyright (C) 2025 kayon <kayon.hu@gmail.com>
// Copyright (C) 2026 gnaghi
// SPDX-License-Identifier: GPL-3.0-or-later

package scanner

// CollectorFunc receives the offset of each match in the scanned memory. It
// returns false to stop the scan.
type CollectorFunc func(offset int) bool
