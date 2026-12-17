// Copyright (c) 2026 BigGeoData & Spatial AI, Technische Hochschule Deggendorf
// SPDX-License-Identifier: MIT

package service_test

import (
	"testing"
	"time"

	"github.com/enerplanet/meme/internal/model"
	"github.com/enerplanet/meme/internal/service"
)

func TestSessions(t *testing.T) {
	store := service.NewJobStore()
	if _, ok := store.BySession(7); ok {
		t.Fatal("unknown session found")
	}
	first := store.Create(model.TargetPyPSA, t.TempDir(), nil)
	store.Link(7, first)
	if rec, ok := store.BySession(7); !ok || rec != first {
		t.Fatal("session 7 should find its job")
	}
	// a rerun of the same session points at the new job
	second := store.Create(model.TargetPyPSA, t.TempDir(), nil)
	store.Link(7, second)
	if rec, _ := store.BySession(7); rec != second {
		t.Fatal("session 7 should find the newer job")
	}

	second.Start()
	second.Finish(nil, nil, nil)
	store.StartGC(contextWithQuickCancel(t), time.Nanosecond, time.Millisecond)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if _, ok := store.BySession(7); !ok {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("the session of a collected job should be gone")
}
