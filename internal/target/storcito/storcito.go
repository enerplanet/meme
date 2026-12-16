// Copyright (c) 2026 BigGeoData & Spatial AI, Technische Hochschule Deggendorf
// SPDX-License-Identifier: MIT

// Package storcito is the adopt-net0-storcito target: the STORCITO fork of
// AdOpT-NET0. The input_data tree comes prebuilt in
// model.native["adopt-net0-storcito"] (made by the fork's /model endpoint), is
// written as is, and solved by storcito.model_api instead of quick_solve.
package storcito

import (
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/enerplanet/meme/internal/emit"
	"github.com/enerplanet/meme/internal/model"
	"github.com/enerplanet/meme/internal/scripts"
	"github.com/enerplanet/meme/internal/target"
)

// the fork pins no release, it is installed from the mirror at a sha
const version = "storcito"

// Prebuilt is the native block: run settings and the input_data files, json
// files as objects and the rest as text.
type Prebuilt struct {
	Settings map[string]any             `json:"settings"`
	Files    map[string]json.RawMessage `json:"files"`
}

// Storcito implements target.Target.
type Storcito struct{}

func init() { target.Register(Storcito{}) }

// Name implements target.Target.
func (Storcito) Name() model.Target { return model.TargetAdOptStorcito }

// Version implements target.Target.
func (Storcito) Version() string { return version }

// VariantOf implements target.Variant: "all" never runs it.
func (Storcito) VariantOf() model.Target { return model.TargetAdOpt }

// Capabilities implements target.Target.
func (Storcito) Capabilities() map[model.Feature]bool {
	return map[model.Feature]bool{
		model.FeatModePlan:   true, // one cost-optimal run
		model.FeatModePareto: true, // cost against net emissions
	}
}

// ValidateJob implements target.Target.
func (Storcito) ValidateJob(j *model.Job) ([]string, error) {
	m := &j.Model
	// nodes and carriers are just info here, anything else would be ignored so refuse it
	if len(m.Technologies) > 0 || len(m.Transmission) > 0 || len(m.Trade) > 0 {
		return nil, fmt.Errorf("target %q runs a prebuilt input: leave technologies, transmission and trade empty", model.TargetAdOptStorcito)
	}
	p, err := prebuilt(j)
	if err != nil {
		return nil, err
	}
	for _, key := range []string{"case_name", "run_type", "climate_year"} {
		if _, ok := p.Settings[key]; !ok {
			return nil, fmt.Errorf("native.adopt-net0-storcito.settings.%s is required", key)
		}
	}
	for _, name := range []string{"Topology.json", "ConfigModel.json"} {
		if _, ok := p.Files[name]; !ok {
			return nil, fmt.Errorf("native.adopt-net0-storcito.files has no %s", name)
		}
	}
	for name := range p.Files {
		if !safePath(name) {
			return nil, fmt.Errorf("native.adopt-net0-storcito.files: bad path %q", name)
		}
	}
	if s := j.Experiment.Solver.Name; s != "" && s != "gurobi" && s != "highs" {
		return nil, fmt.Errorf("solver %q is not supported by target %q (gurobi or highs)", s, model.TargetAdOptStorcito)
	}
	return nil, nil
}

func prebuilt(j *model.Job) (Prebuilt, error) {
	var p Prebuilt
	raw := j.Model.Native.For(model.TargetAdOptStorcito)
	if len(raw) == 0 {
		return p, fmt.Errorf("target %q needs model.native.adopt-net0-storcito with settings and files", model.TargetAdOptStorcito)
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		return p, fmt.Errorf("native.adopt-net0-storcito: %w", err)
	}
	return p, nil
}

// relative, slash separated and staying inside input_data
func safePath(name string) bool {
	if name == "" || strings.Contains(name, `\`) || path.IsAbs(name) {
		return false
	}
	clean := path.Clean(name)
	return clean == name && clean != ".." && !strings.HasPrefix(clean, "../")
}

// Emit writes the files as they came; json objects are written as json, the
// rest (csv text) as plain text.
func (Storcito) Emit(j *model.Job, outDir string) (string, error) {
	p, err := prebuilt(j)
	if err != nil {
		return "", err
	}
	base := filepath.Join(outDir, "input_data")
	for name, raw := range p.Files {
		dst := filepath.Join(base, filepath.FromSlash(name))
		if err := emit.Mkdirs(filepath.Dir(dst)); err != nil {
			return "", err
		}
		data := []byte(raw)
		var text string
		if json.Unmarshal(raw, &text) == nil {
			data = []byte(text)
		}
		if err := os.WriteFile(dst, data, 0o644); err != nil {
			return "", err
		}
	}
	settings := map[string]any{}
	for k, v := range p.Settings {
		settings[k] = v
	}
	settings["objective"] = "cost"
	if j.Experiment.EffectiveMode() == model.ModePareto {
		settings["objective"] = "pareto"
	}
	if err := emit.WriteJSON(base, "_meme_settings.json", settings); err != nil {
		return "", err
	}
	return base, nil
}

// Plan writes run.py (internal/scripts/storcito_run.py) with BASE, OUT and
// SOLVER on top. It runs in the storcito venv (see environment/Dockerfile).
func (Storcito) Plan(j *model.Job, entrypoint string, dirs target.RunDirs) (target.RunPlan, error) {
	solver := j.Experiment.Solver.Name
	if solver == "" {
		solver = "gurobi"
	}
	script := fmt.Sprintf("BASE = %q\nOUT = %q\nSOLVER = %q\n", entrypoint, dirs.OutDir, solver) + scripts.StorcitoRun
	if err := os.WriteFile(filepath.Join(dirs.RunDir, "run.py"), []byte(script), 0o644); err != nil {
		return target.RunPlan{}, err
	}
	return target.RunPlan{
		Target:     model.TargetAdOptStorcito,
		Entrypoint: entrypoint,
		Command:    []string{"storcito-python", "run.py"},
		WorkDir:    dirs.RunDir,
	}, nil
}
