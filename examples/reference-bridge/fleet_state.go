// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 The go-fabric Authors.

package main

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"

	fandef "thingfabric.dev/go-fabric/cluster/spec/fancontrol"
	"thingfabric.dev/go-fabric/store"
)

// stateSaver keeps one device's state as a JSON value in the node's settings
// table under device.state.<StableKey>.
type stateSaver struct {
	ctx    context.Context
	st     settings
	key    store.Setting
	logger *slog.Logger

	mu   sync.Mutex
	last string
}

func newStateSaver(ctx context.Context, st settings, kind string, logger *slog.Logger) *stateSaver {
	return &stateSaver{ctx: ctx, st: st, key: store.Setting("device.state.demo:" + kind + ":1"), logger: logger}
}

// restore fills v from the stored value; false when nothing usable is stored.
func (s *stateSaver) restore(v any) bool {
	raw, ok, err := s.st.GetSetting(s.ctx, s.key)
	if err != nil {
		s.logger.Warn("device.state.restore", slog.String("key", s.key.Name()), slog.Any("err", err))
		return false
	}
	if !ok {
		return false
	}
	if err := json.Unmarshal([]byte(raw), v); err != nil {
		s.logger.Warn("device.state.restore", slog.String("key", s.key.Name()), slog.Any("err", err))
		return false
	}
	s.logger.Info("device.state.restore", slog.String("key", s.key.Name()), slog.String("value", raw))
	return true
}

// save writes v unless it equals the value last written.
func (s *stateSaver) save(v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		s.logger.Warn("device.state.save", slog.String("key", s.key.Name()), slog.Any("err", err))
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if string(raw) == s.last {
		return
	}
	if err := s.st.SetSetting(context.WithoutCancel(s.ctx), s.key, string(raw)); err != nil {
		s.logger.Warn("device.state.save", slog.String("key", s.key.Name()), slog.Any("err", err))
		return
	}
	s.last = string(raw)
	s.logger.Info("device.state.save", slog.String("key", s.key.Name()), slog.String("value", s.last))
}

type lightState struct {
	On bool `json:"on"`
}

type dimmerState struct {
	On    bool  `json:"on"`
	Level uint8 `json:"level"`
}

type fanState struct {
	Mode    fandef.FanModeEnum `json:"mode"`
	Percent *uint8             `json:"percent"`
	Speed   *uint8             `json:"speed"`
}

type selectorState struct {
	Mode uint8 `json:"mode"`
}

// restoreState seeds the fleet's devices from the settings table and keeps
// saving every change they report. Call it before fleet.endpoints: each
// device builds its servers from the seeded state.
func (f *fleet) restoreState(ctx context.Context, st settings, logger *slog.Logger) {
	saver := func(kind string) *stateSaver { return newStateSaver(ctx, st, kind, logger) }
	f.light.restoreState(saver("light"))
	f.speaker.restoreState(saver("speaker"))
	f.ceiling.restoreState(saver("ceiling"))
	f.colorLight.restoreState(saver("colorlight"))
	f.fan.restoreState(saver("fan"))
	f.purifier.restoreState(saver("purifier"))
	f.selector.restoreState(saver("selector"))
}

func (d *demoLight) restoreState(s *stateSaver) {
	var v lightState
	if s.restore(&v) {
		d.initialOn = v.On
	}
	d.persist = func(on bool) { s.save(lightState{On: on}) }
}

func (s *dimmer) restoreState(saver *stateSaver) {
	var v dimmerState
	if saver.restore(&v) && v.Level >= s.minLevel && v.Level <= levelMax {
		s.mu.Lock()
		s.on, s.level = v.On, v.Level
		s.mu.Unlock()
	}
	s.OnMatterValueChanged(func(context.Context) {
		s.mu.Lock()
		cur := dimmerState{On: s.on, Level: s.level}
		s.mu.Unlock()
		saver.save(cur)
	})
}

func (f *demoFan) restoreState(s *stateSaver) {
	var v fanState
	if s.restore(&v) && validFanState(v) {
		f.mu.Lock()
		f.state.FanMode = v.Mode
		f.state.PercentSetting, f.state.SpeedSetting = copyUint8(v.Percent), copyUint8(v.Speed)
		if v.Percent != nil {
			f.state.PercentCurrent = *v.Percent
		}
		if v.Speed != nil {
			f.state.SpeedCurrent = *v.Speed
		}
		f.mu.Unlock()
	}
	f.OnMatterValueChanged(func(ctx context.Context) {
		st := f.FanState(ctx)
		s.save(fanState{Mode: st.FanMode, Percent: st.PercentSetting, Speed: st.SpeedSetting})
	})
}

func validFanState(v fanState) bool {
	return (v.Percent == nil || *v.Percent <= 100) && (v.Speed == nil || *v.Speed <= fanSpeedMax)
}

func (s *demoSelector) restoreState(saver *stateSaver) {
	var v selectorState
	if saver.restore(&v) && s.supports(v.Mode) {
		s.mu.Lock()
		s.current = v.Mode
		s.mu.Unlock()
	}
	s.OnMatterValueChanged(func(ctx context.Context) { saver.save(selectorState{Mode: s.CurrentMode(ctx)}) })
}
