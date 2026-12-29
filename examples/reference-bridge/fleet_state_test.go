// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 The go-fabric Authors.

package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"

	fandef "thingfabric.dev/go-fabric/cluster/spec/fancontrol"
	"thingfabric.dev/go-fabric/store"
)

func newStateStore(t *testing.T) (context.Context, settings) {
	t.Helper()
	ctx := context.Background()
	db, err := store.OpenSQLite(filepath.Join(t.TempDir(), "reference-bridge.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if err := store.Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	return ctx, store.New(db)
}

// A light switched on is on again after the daemon restarts: the stored state is read back into the device.
func TestLightStateSurvivesARestart(t *testing.T) {
	t.Parallel()
	ctx, st := newStateStore(t)
	first := newDemoLight("light")
	first.restoreState(newStateSaver(ctx, st, "light", slog.Default()))
	if _, err := first.device(ctx, part("demo:light:test")); err != nil {
		t.Fatal(err)
	}
	first.setOn(ctx, true)

	second := newDemoLight("light")
	second.restoreState(newStateSaver(ctx, st, "light", slog.Default()))
	if _, err := second.device(ctx, part("demo:light:test")); err != nil {
		t.Fatal(err)
	}
	if !second.isOn(ctx) {
		t.Fatal("restarted light is off, want on")
	}
}

// A speaker's level and its on/off state survive a restart: the stored values are read back into the device.
func TestSpeakerStateSurvivesARestart(t *testing.T) {
	t.Parallel()
	ctx, st := newStateStore(t)
	first := newDemoSpeaker("speaker", 120)
	first.restoreState(newStateSaver(ctx, st, "speaker", slog.Default()))
	first.mu.Lock()
	first.level = 200
	first.mu.Unlock()
	first.setOn(ctx, true)

	second := newDemoSpeaker("speaker", 120)
	second.restoreState(newStateSaver(ctx, st, "speaker", slog.Default()))
	if _, err := second.device(ctx, part("demo:speaker:test")); err != nil {
		t.Fatal(err)
	}
	if level, _ := second.CurrentLevel(ctx); level != 200 {
		t.Fatalf("restarted speaker level %d, want 200", level)
	}
	if !second.isOn() || !second.onOff.Get(ctx).OnOff {
		t.Fatal("restarted speaker is off, want on")
	}
}

// A fan's mode survives a restart, and its percent setting follows the mode.
func TestFanStateSurvivesARestart(t *testing.T) {
	t.Parallel()
	ctx, st := newStateStore(t)
	first := newDemoFan("fan")
	first.restoreState(newStateSaver(ctx, st, "fan", slog.Default()))
	mode := fandef.FanModeHigh
	if err := first.ApplyFanSettings(ctx, fandef.Patch{FanMode: &mode}); err != nil {
		t.Fatal(err)
	}

	second := newDemoFan("fan")
	second.restoreState(newStateSaver(ctx, st, "fan", slog.Default()))
	got := second.FanState(ctx)
	if got.FanMode != fandef.FanModeHigh || got.PercentSetting == nil || *got.PercentSetting != 100 {
		t.Fatalf("restarted fan %+v, want High at 100%%", got)
	}
}

// A selector's mode, reported by the device, survives a restart.
func TestSelectorStateSurvivesARestart(t *testing.T) {
	t.Parallel()
	ctx, st := newStateStore(t)
	first := newDemoSelector("selector")
	first.restoreState(newStateSaver(ctx, st, "selector", slog.Default()))
	if err := first.reportFromDevice(ctx, brewStrong); err != nil {
		t.Fatal(err)
	}

	second := newDemoSelector("selector")
	second.restoreState(newStateSaver(ctx, st, "selector", slog.Default()))
	if got := second.CurrentMode(ctx); got != brewStrong {
		t.Fatalf("restarted selector at %d, want %d", got, brewStrong)
	}
}

// A stored state that cannot be read leaves the device at its default.
func TestUnreadableStateKeepsTheDefaults(t *testing.T) {
	t.Parallel()
	ctx, st := newStateStore(t)
	if err := st.SetSetting(ctx, store.Setting("device.state.demo:selector:1"), "{not json"); err != nil {
		t.Fatal(err)
	}
	sel := newDemoSelector("selector")
	sel.restoreState(newStateSaver(ctx, st, "selector", slog.Default()))
	if got := sel.CurrentMode(ctx); got != brewNormal {
		t.Fatalf("selector with unreadable state at %d, want %d", got, brewNormal)
	}
}
