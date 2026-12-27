// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package proc

import (
	"testing"

	"redeck/internal/testtarget/testutil"
)

func TestMain(m *testing.M) {
	testutil.Main(m, map[string]func(){
		signalChildEnv: runSignalChild,
		bssChildEnv:    runBSSChild,
	})
}
