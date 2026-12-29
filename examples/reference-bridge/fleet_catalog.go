// SPDX-License-Identifier: Apache-2.0
// Copyright (C) 2026 The go-fabric Authors.

package main

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// catalogKind is one bridged device of the fleet: its kind (the StableKey
// segment of demo:<kind>:1) and its default name.
type catalogKind struct{ kind, name string }

// fleetKinds lists the bridged devices in the order their endpoint numbers
// were first given out.
var fleetKinds = []catalogKind{
	{"light", "Desk Lamp"},
	{"thermometer", "Study Thermometer"},
	{"valve", "Garden Tap"},
	{"selector", "Coffee Machine"},
	{"speaker", "Kitchen Speaker"},
	{"ceiling", "Ceiling Light"},
	{"fan", "Ceiling Fan"},
	{"smoke", "Hallway Smoke Alarm"},
	{"pump", "Heating Pump"},
	{"flow", "Water Meter"},
	{"washer", "Washing Machine"},
	{"vacuum", "Robot Vacuum"},
	{"thermostat", "Living Room Thermostat"},
	{"blind", "Bedroom Blind"},
	{"lock", "Front Door"},
	{"humidity", "Bathroom Humidity"},
	{"occupancy", "Hall Motion"},
	{"contact", "Window Contact"},
	{"button", "Wall Button"},
	{"purifier", "Air Purifier"},
	{"garage", "Garage Door"},
	{"colorlight", "Color Bulb"},
	{"fridge", "Kitchen Fridge"},
	{"airquality", "Air Quality Sensor"},
	{"waterheater", "Water Heater"},
	{"meter", "Electricity Meter"},
	{"dishwasher", "Dishwasher"},
	{"oven", "Oven"},
	{"microwave", "Microwave"},
	{"dryer", "Tumble Dryer"},
	{"evse", "EV Charger"},
	{"panel", "Patio Door Panel"},
	{"soil", "Garden Soil"},
	{"tariff", "Energy Tariff"},
	{"electricalmeter", "Grid Meter"},
	{"esa", "Charger ESA"},
	{"lightsensor", "Patio Light Sensor"},
	{"pressure", "Barometer"},
	{"cooktop", "Cooktop"},
	{"nim", "Network Manager"},
}

const catalogSchema = `CREATE TABLE IF NOT EXISTS reference_bridge_devices (
	stable_key TEXT PRIMARY KEY,
	kind       TEXT NOT NULL UNIQUE,
	name       TEXT NOT NULL,
	position   INTEGER NOT NULL,
	enabled    INTEGER NOT NULL DEFAULT 1
)`

// catalogRow is one device row of the catalog table.
type catalogRow struct {
	Kind    string
	Name    string
	Enabled bool
}

// fleetCatalog is the device list in endpoint order; empty means the
// built-in list.
type fleetCatalog []catalogRow

func defaultCatalog() fleetCatalog {
	c := make(fleetCatalog, 0, len(fleetKinds))
	for _, k := range fleetKinds {
		c = append(c, catalogRow{Kind: k.kind, Name: k.name, Enabled: true})
	}
	return c
}

func (c fleetCatalog) rows() fleetCatalog {
	if len(c) == 0 {
		return defaultCatalog()
	}
	return c
}

func (c fleetCatalog) nameOf(kind string) string {
	for _, r := range c {
		if r.Kind == kind {
			return r.Name
		}
	}
	return defaultName(kind)
}

func defaultName(kind string) string {
	for _, k := range fleetKinds {
		if k.kind == kind {
			return k.name
		}
	}
	return kind
}

// loadCatalog creates the catalog table, adds a row for every built-in
// kind the table lacks (all of them on an empty database, the new ones on a
// database an earlier release wrote) and returns the rows in position
// order. Rows of a kind this release does not build are left in the table
// and left out of the result.
func loadCatalog(ctx context.Context, db *sql.DB) (fleetCatalog, error) {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := tx.ExecContext(ctx, catalogSchema); err != nil {
		return nil, fmt.Errorf("create the catalog table: %w", err)
	}
	for i, k := range fleetKinds {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR IGNORE INTO reference_bridge_devices (stable_key, kind, name, position) VALUES (?, ?, ?, ?)`,
			"demo:"+k.kind+":1", k.kind, k.name, i); err != nil {
			return nil, fmt.Errorf("seed %s: %w", k.kind, err)
		}
	}
	rows, err := tx.QueryContext(ctx, `SELECT kind, name, enabled FROM reference_bridge_devices ORDER BY position, rowid`)
	if err != nil {
		return nil, fmt.Errorf("read the catalog: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out fleetCatalog
	for rows.Next() {
		var (
			r       catalogRow
			enabled int
		)
		if err := rows.Scan(&r.Kind, &r.Name, &enabled); err != nil {
			return nil, fmt.Errorf("read the catalog: %w", err)
		}
		if !knownKind(r.Kind) {
			continue
		}
		if strings.TrimSpace(r.Name) == "" {
			r.Name = defaultName(r.Kind)
		}
		r.Enabled = enabled != 0
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the catalog: %w", err)
	}
	_ = rows.Close()
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return out, nil
}

func knownKind(kind string) bool {
	for _, k := range fleetKinds {
		if k.kind == kind {
			return true
		}
	}
	return false
}

// applyCatalog names the fleet's devices after the catalog rows and keeps
// the catalog for endpoints.
func (f *fleet) applyCatalog(c fleetCatalog) {
	names := f.nameFields()
	for _, r := range c {
		if p, ok := names[r.Kind]; ok {
			*p = r.Name
		}
	}
	f.catalog = c
}

// nameFields maps each kind to the name its device is built with; the
// thermometer, a bare sensor with no fleet field, takes its name from the
// catalog in endpoints.
func (f *fleet) nameFields() map[string]*string {
	return map[string]*string{
		"light":           &f.light.name,
		"valve":           &f.valve.name,
		"selector":        &f.selector.name,
		"speaker":         &f.speaker.name,
		"ceiling":         &f.ceiling.name,
		"fan":             &f.fan.name,
		"smoke":           &f.smoke.name,
		"pump":            &f.pump.name,
		"flow":            &f.flow.name,
		"washer":          &f.washer.name,
		"vacuum":          &f.vacuum.name,
		"thermostat":      &f.thermostat.name,
		"blind":           &f.blind.name,
		"lock":            &f.lock.name,
		"humidity":        &f.humidity.name,
		"occupancy":       &f.occupancy.name,
		"contact":         &f.contact.name,
		"button":          &f.button.name,
		"purifier":        &f.purifier.name,
		"garage":          &f.garage.name,
		"colorlight":      &f.colorLight.name,
		"fridge":          &f.fridge.name,
		"airquality":      &f.airQuality.name,
		"waterheater":     &f.heater.name,
		"meter":           &f.meter.name,
		"dishwasher":      &f.dishwasher.name,
		"oven":            &f.oven.name,
		"microwave":       &f.microwave.name,
		"dryer":           &f.dryer.name,
		"evse":            &f.evse.name,
		"panel":           &f.panel.name,
		"soil":            &f.soil.name,
		"tariff":          &f.energyTariff.name,
		"electricalmeter": &f.electricalMeter.name,
		"esa":             &f.esa.name,
		"lightsensor":     &f.lightLevel.name,
		"pressure":        &f.barometer.name,
		"cooktop":         &f.cooktop.name,
		"nim":             &f.nim.name,
	}
}

func (f *fleet) closeStore() error {
	if f.closeDB == nil {
		return nil
	}
	return f.closeDB()
}
