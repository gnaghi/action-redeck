// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package report

import (
	"bytes"
	"strings"
	"testing"
)

func TestPrintReportLanguages(t *testing.T) {
	rep := Report{Version: "v", Checks: []Check{{ID: "x", Status: StatusWarn,
		Summary: Text{FR: "bonjour", EN: "hello"}, Hint: &Text{FR: "faire", EN: "do"},
		Details: map[string]any{
			"list": []string{"a", "b"},
			"objs": []map[string]string{{"interface": "w", "addr": "1.2.3.4"}},
		}}}}
	var fr, en bytes.Buffer
	Print(&fr, rep, "fr", false)
	Print(&en, rep, "en", false)
	if !strings.Contains(fr.String(), "bonjour") || !strings.Contains(fr.String(), "faire") ||
		!strings.Contains(
			en.String(),
			"hello",
		) || strings.Contains(en.String(), "bonjour") {
		t.Fatalf("fr=%s\nen=%s", fr.String(), en.String())
	}
	if !strings.Contains(en.String(), "list: a, b") ||
		!strings.Contains(en.String(), `- {"addr":"1.2.3.4","interface":"w"`) {
		t.Fatalf("details: %s", en.String())
	}
}
