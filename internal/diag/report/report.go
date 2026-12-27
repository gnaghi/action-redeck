// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

// Package report holds the results of the diagnostic commands, in French and
// English, and prints them.
package report

import "strings"

// Status of a doctor check.
type Status string

const (
	StatusOK   Status = "ok"
	StatusWarn Status = "warn"
	StatusFail Status = "fail"
	StatusInfo Status = "info"
)

// Text is a message in both languages.
type Text struct {
	FR string `json:"fr"`
	EN string `json:"en"`
}

func (t Text) In(l string) string {
	return Tr(l, t.FR, t.EN)
}

func (t *Text) Add(fr, en string) {
	t.FR += fr
	t.EN += en
}

// JoinTexts joins the messages of each language.
func JoinTexts(list []Text, sepFR, sepEN string) Text {
	fr, en := make([]string, len(list)), make([]string, len(list))
	for i, t := range list {
		fr[i], en[i] = t.FR, t.EN
	}
	return Text{FR: strings.Join(fr, sepFR), EN: strings.Join(en, sepEN)}
}

// JoinHints makes one hint of several, nil without any.
func JoinHints(list []Text) *Text {
	if len(list) == 0 {
		return nil
	}
	t := JoinTexts(list, " — ", " — ")
	return &t
}

// Check is one doctor result. Hint is a concrete action proposed to the user
// when the check is not ok; doctor never runs it.
type Check struct {
	ID      string         `json:"id"`
	Status  Status         `json:"status"`
	Summary Text           `json:"summary"`
	Hint    *Text          `json:"hint,omitempty"`
	Details map[string]any `json:"details,omitempty"`
}

func NewCheck(id string, s Status, d map[string]any, fr, en string) Check {
	return Check{ID: id, Status: s, Summary: Text{fr, en}, Details: d}
}

// WithHint returns the check with an action proposed to the user.
func (c Check) WithHint(fr, en string) Check {
	c.Hint = &Text{fr, en}
	return c
}

// ErrorDetails is for a check that could not be made.
func ErrorDetails(err error) map[string]any {
	return map[string]any{"error": err.Error()}
}

// Report is the doctor output.
type Report struct {
	Version string  `json:"version"`
	Checks  []Check `json:"checks"`
}
