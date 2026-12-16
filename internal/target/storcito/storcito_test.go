// Copyright (c) 2026 BigGeoData & Spatial AI, Technische Hochschule Deggendorf
// SPDX-License-Identifier: MIT

package storcito

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/enerplanet/meme/internal/model"
	"github.com/enerplanet/meme/internal/target"
)

func job(t *testing.T, mode string, files map[string]any) model.Job {
	t.Helper()
	block, _ := json.Marshal(map[string]any{
		"settings": map[string]any{"case_name": "a3", "run_type": "res_80", "climate_year": 2024},
		"files":    files,
	})
	raw := `{"model": {"metadata": {"name": "a3"},
		"time": {"start": "2030-01-01", "end": "2030-12-31T23:00", "resolution": "1H"},
		"carriers": {"CO2captured": {}},
		"nodes": {"E_x": {"coords": {"lat": 51.9, "lon": 4.3}}},
		"native": {"adopt-net0-storcito": ` + string(block) + `}},
		"experiment": {"mode": "` + mode + `"}}`
	var j model.Job
	if err := json.Unmarshal([]byte(raw), &j); err != nil {
		t.Fatal(err)
	}
	return j
}

func goodFiles() map[string]any {
	return map[string]any{
		"Topology.json":                         map[string]any{"nodes": []string{"E_x"}},
		"ConfigModel.json":                      map[string]any{"optimization": map[string]any{}},
		"period1/node_data/E_x/ClimateData.csv": "time;pv\n1;0.5\n",
	}
}

// files land as they came, the mode sets the objective
func TestEmit(t *testing.T) {
	for mode, objective := range map[string]string{"plan": "cost", "pareto": "pareto"} {
		j := job(t, mode, goodFiles())
		if _, err := target.ValidateFor(&j, model.TargetAdOptStorcito); err != nil {
			t.Fatalf("%s: %v", mode, err)
		}
		base, err := Storcito{}.Emit(&j, t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		csv, _ := os.ReadFile(filepath.Join(base, "period1", "node_data", "E_x", "ClimateData.csv"))
		if string(csv) != "time;pv\n1;0.5\n" {
			t.Errorf("csv written as %q", csv)
		}
		var topo map[string]any
		raw, _ := os.ReadFile(filepath.Join(base, "Topology.json"))
		if err := json.Unmarshal(raw, &topo); err != nil {
			t.Errorf("Topology.json is not json: %v", err)
		}
		var settings map[string]any
		raw, _ = os.ReadFile(filepath.Join(base, "_meme_settings.json"))
		_ = json.Unmarshal(raw, &settings)
		if settings["objective"] != objective || settings["run_type"] != "res_80" {
			t.Errorf("%s: settings %v", mode, settings)
		}
	}
}

func TestValidateRejects(t *testing.T) {
	for name, files := range map[string]map[string]any{
		"no topology": {"ConfigModel.json": map[string]any{}},
		"escapes":     {"Topology.json": 1, "ConfigModel.json": 1, "../x.csv": ""},
		"absolute":    {"Topology.json": 1, "ConfigModel.json": 1, "/etc/x": ""},
		"backslash":   {"Topology.json": 1, "ConfigModel.json": 1, `a\b.csv`: ""},
	} {
		j := job(t, "plan", files)
		if _, err := target.ValidateFor(&j, model.TargetAdOptStorcito); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestPlan(t *testing.T) {
	j := job(t, "pareto", goodFiles())
	dirs := target.RunDirs{RunDir: t.TempDir(), OutDir: "/out"}
	plan, err := Storcito{}.Plan(&j, "/in/input_data", dirs)
	if err != nil {
		t.Fatal(err)
	}
	script, _ := os.ReadFile(filepath.Join(dirs.RunDir, "run.py"))
	for _, want := range []string{`BASE = "/in/input_data"`, `SOLVER = "gurobi"`, "ModelApi"} {
		if !strings.Contains(string(script), want) {
			t.Errorf("run.py misses %s", want)
		}
	}
	if plan.Target != model.TargetAdOptStorcito {
		t.Errorf("plan target %s", plan.Target)
	}
	if plan.Command[0] != "storcito-python" {
		t.Errorf("plan runs %v, want the storcito venv", plan.Command)
	}
}
