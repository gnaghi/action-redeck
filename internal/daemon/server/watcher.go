// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 gnaghi

package server

import (
	"context"
	"errors"
	"strconv"
	"time"

	"redeck/internal/steam/game"
)

// Watch polls the game detector every watchEvery until ctx is done: it
// emits game_started / game_stopped when the detected AppID changes and
// process_lost when the attached process exits.
func (s *Server) Watch(ctx context.Context) {
	var last uint64
	t := time.NewTicker(s.watchEvery)
	defer t.Stop()
	for {
		last = s.watchOnce(last)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (s *Server) watchOnce(last uint64) (cur uint64) {
	defer func() {
		if v := recover(); v != nil {
			s.logf("panic in game watcher: %v", v)
			cur = last
		}
	}()
	s.session.checkAlive()
	g, err := s.cfg.Detector.Current()
	if err != nil && !errors.Is(err, game.ErrNoGame) {
		return last // transient failure: no change
	}
	if err == nil && g != nil {
		cur = g.AppID
	}
	if cur == last {
		return cur
	}
	if last != 0 {
		s.hub.broadcast(
			event{"type": "game_stopped", "app_id": strconv.FormatUint(last, 10)},
		)
		s.freezer.clearAll(freezeRemovedGameChanged)
	}
	if cur != 0 {
		s.hub.broadcast(event{"type": "game_started", "game": g})
		s.logTr("jeu détecté : %s (AppID %d)", "game detected: %s (AppID %d)", g.Name, cur)
	}
	return cur
}
