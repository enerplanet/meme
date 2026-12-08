// Copyright (c) 2026 BigGeoData & Spatial AI, Technische Hochschule Deggendorf
// SPDX-License-Identifier: MIT

// Package calliope holds the Calliope targets, one per supported release:
//
//   - "calliope" (alias "calliope-0.7"): Calliope 0.7 — capability profile,
//     validation gates, the model.yaml + data-table emitter (with
//     ratio-pinning / piecewise / MILP extra math), and the CLI run plan
//     (this file, emitter.go).
//   - "calliope-0.6": Calliope 0.6 — the legacy model/run/techs/locations/links
//     dialect with file= timeseries references and group_constraints, driven
//     through the `calliope-0.6` CLI (v06.go, v06_emitter.go).
//
// Both share the dependency-free YAML writer (yaml.go) and the native-block
// merge; each reads its own native key (native.calliope / native["calliope-0.6"]).
package calliope

import (
	"fmt"
	"path/filepath"

	"github.com/enerplanet/meme/internal/emit"
	"github.com/enerplanet/meme/internal/model"
	"github.com/enerplanet/meme/internal/target"
)

// calliopeVersion is the Calliope 0.7 release the default target's emitter is
// validated against (pinned in environment/requirements-calliope-0.7.txt).
const calliopeVersion = "0.7.0"

// Calliope implements target.Target for Calliope 0.7.
type Calliope struct{}

func init() {
	target.Register(Calliope{})
	// The version-explicit spelling of the default Calliope target.
	target.RegisterAlias("calliope-0.7", model.TargetCalliope)
}

// Name implements target.Target.
func (Calliope) Name() model.Target { return model.TargetCalliope }

// Version implements target.Target.
func (Calliope) Version() string { return calliopeVersion }

// Capabilities is the enforced feature profile. Every claimed feature is
// backed by a runnable scenario (see the capability-coverage test).
func (Calliope) Capabilities() map[model.Feature]bool {
	return map[model.Feature]bool{
		model.FeatModePlan:               true,
		model.FeatModeOperate:            true,
		model.FeatModeAlternatives:       true,
		model.FeatTimeAggregation:        true, // method "resample" only (0.7 dropped clustering)
		model.FeatMultiCarrierConversion: true, // carrier lists + ratio-pinning extra math
		model.FeatEmissionLimit:          true, // cost classes / custom math
		model.FeatImportExport:           true, // trade -> supply/demand market techs
		model.FeatCommittable:            true, // MILP math: integer units + min stable load
		model.FeatArea:                   true, // area_use constraints
		model.FeatSource:                 true, // source_use / source_cap
		model.FeatNodeOverride:           true, // node-level parameter overrides
		model.FeatLinearConstraint:       true, // custom math
		model.FeatIndexedParams:          true, // arbitrarily-indexed parameters
		model.FeatPiecewisePerformance:   true, // piecewise_constraints math (fixed capacity)
		model.FeatCustomMath:             true, // user-defined math
	}
}

// ValidateJob holds the Calliope-specific gates: the MILP unit-commitment
// subset, piecewise preconditions, method-level time aggregation, symmetric
// storage rate bounds (one flow_cap serves both directions), the run-level
// switches Calliope lacks (copperplate, positive-only accounting), and the
// series-shaped values this emitter renders as scalars only.
func (Calliope) ValidateJob(j *model.Job) ([]string, error) {
	var warns []string
	m := &j.Model

	// area.per_capacity has no 0.7 mapping yet (0.6 emits
	// resource_area_per_energy_cap); say so instead of dropping it.
	for _, id := range emit.Keys(m.Technologies) {
		t := m.Technologies[id]
		for _, node := range t.Node {
			if a := t.At(node).Area; a != nil && a.PerCapacity != nil {
				warns = append(warns, fmt.Sprintf("tech %q: area.per_capacity is not emitted for calliope 0.7 (no area_use_per_flow_cap mapping yet); set it via native.calliope", id))
				break
			}
		}
	}

	// Calliope 0.7 removed built-in clustering; only plain resampling maps.
	if ta := j.Experiment.TimeAggregation; ta != nil {
		if ta.Method != "resample" {
			return nil, fmt.Errorf("time_aggregation method %q is not supported by calliope (0.7 removed built-in clustering); only \"resample\" is honored", ta.Method)
		}
		if ta.Resolution == "" {
			return nil, fmt.Errorf("time_aggregation method \"resample\" needs a resolution (e.g. \"3H\")")
		}
	}
	if j.Experiment.Copperplate {
		return nil, fmt.Errorf("copperplate is not supported for calliope (drop the transmission techs instead)")
	}
	if j.Experiment.EmissionAccounting == "positive_only" {
		return nil, fmt.Errorf("emission_accounting \"positive_only\" is not supported for calliope (the co2 cost class sums net)")
	}
	if ud := j.Experiment.AllowUnmetDemand; ud != nil && ud.Enabled && ud.PenaltyPrice != nil {
		warns = append(warns, "allow_unmet_demand.penalty_price is approximated on calliope: ensure_feasibility prices unmet demand at bigM, not the given penalty")
	}
	if m.Time.Weights.IsSeries() {
		return nil, fmt.Errorf("time.weights as a series is not supported for calliope (scalar only); pypsa honors it")
	}
	// Calliope 0.7.0 accepts latitude/longitude on all nodes or on none; a
	// partial set is dropped rather than failing the run.
	if !allNodesHaveCoords(m) {
		var missing []string
		for _, id := range emit.Keys(m.Nodes) {
			if m.Nodes[id].Coords == nil {
				missing = append(missing, id)
			}
		}
		if len(missing) < len(m.Nodes) {
			warns = append(warns, fmt.Sprintf("node coordinates are emitted only when every node has them (Calliope requires all or none); missing on %v, so coordinates are omitted", missing))
		}
	}
	for _, id := range emit.Keys(m.Transmission) {
		if m.Transmission[id].EnergyConsumption != nil {
			return nil, fmt.Errorf("transmission %q: energy_consumption is only supported for pypsa (multi-port link)", id)
		}
	}

	for _, id := range emit.Keys(m.Technologies) {
		t := m.Technologies[id]

		// Committable is the MILP subset: integer units + min stable load.
		// Start/stop costs and up/down times have no 0.7 math.
		if t.Operation != nil && t.Operation.Committable {
			op := t.Operation
			if op.StartUpCost != nil || op.ShutDownCost != nil || op.MinUptime != nil || op.MinDowntime != nil {
				return nil, fmt.Errorf("tech %q: start-up/shut-down costs and min up/down times are not representable in Calliope 0.7 MILP math; drop them or supply native.calliope math", id)
			}
			if _, ok := unitSize(t.Capacity); !ok {
				return nil, fmt.Errorf("tech %q: committable on calliope needs capacity.per_unit or a capacity bound (existing/max) to size the integer units", id)
			}
		}

		// Piecewise performance is a flow_in->flow_out curve with constant
		// breakpoints, so it needs a conversion tech of fixed size.
		if t.Performance.Kind() == model.PerfPiecewise {
			if t.Role != model.RoleConversion {
				return nil, fmt.Errorf("tech %q: piecewise performance on calliope is emitted as a flow_in->flow_out curve and needs role \"conversion\"", id)
			}
			if t.Capacity == nil || t.Capacity.Expandable || t.Capacity.Existing <= 0 {
				return nil, fmt.Errorf("tech %q: piecewise performance on calliope needs a fixed capacity (capacity.existing, not expandable) — the curve breakpoints are constants", id)
			}
			if len(t.Flows) > 0 {
				return nil, fmt.Errorf("tech %q: piecewise performance cannot be combined with multi-port flows on calliope (the curve and the ratio pinning would over-constrain the balance)", id)
			}
		}

		// Series-shaped values in slots this emitter renders as scalars.
		if t.Operation != nil && t.Operation.MaxPU.IsSeries() && t.Role != model.RoleSupply {
			return nil, fmt.Errorf("tech %q: operation.max_pu as a time series is not supported for target %q (role %s)", id, model.TargetCalliope, t.Role)
		}
		if t.Operation != nil && t.Operation.EqualsPU.IsSeries() && t.Role != model.RoleSupply {
			return nil, fmt.Errorf("tech %q: operation.equals_pu as a time series is not supported for target %q (role %s)", id, model.TargetCalliope, t.Role)
		}
		if op := t.Operation; op != nil {
			if op.MaxStartups != nil {
				return nil, fmt.Errorf("tech %q: operation.max_startups is only supported for adopt-net0", id)
			}
			if op.StandbyPower != nil {
				return nil, fmt.Errorf("tech %q: operation.standby_power is only supported for adopt-net0", id)
			}
		}
		if t.AnnualOutputMin != nil || t.AnnualOutputMax != nil {
			return nil, fmt.Errorf("tech %q: annual_output_min/max are only supported for target pypsa (e_sum_min/e_sum_max)", id)
		}
		if t.BuildYear != nil {
			warns = append(warns, fmt.Sprintf("tech %q: build_year is informational for calliope and not emitted", id))
		}
		if t.Capacity != nil && t.Capacity.DecommissionMode() == "only_complete" {
			return nil, fmt.Errorf("tech %q: capacity.decommission mode \"only_complete\" is only supported for adopt-net0 (calliope honors impossible/continuous)", id)
		}
		if c, ok := t.Costs[model.PrimaryCostClass]; ok {
			if c.VariableOM.IsSeries() {
				return nil, fmt.Errorf("tech %q: variable_om as a time series is only supported for target pypsa", id)
			}
			if c.FuelCost.IsSeries() {
				return nil, fmt.Errorf("tech %q: fuel_cost as a time series is not supported for calliope (scalar only)", id)
			}
		}
		if t.Storage != nil {
			if t.Storage.Inflow != nil {
				return nil, fmt.Errorf("tech %q: storage.inflow is only supported for target pypsa (StorageUnit inflow)", id)
			}
			if t.Storage.SpillCost != nil {
				return nil, fmt.Errorf("tech %q: storage.spill_cost is only supported for target pypsa", id)
			}
			// Calliope has a single flow_cap for charging and discharging, so
			// asymmetric rate bounds cannot be represented faithfully.
			if cr, dr := t.Storage.MaxChargeRate, t.Storage.MaxDischargeRate; cr != nil && dr != nil && *cr != *dr {
				return nil, fmt.Errorf("tech %q: calliope has one flow_cap for both directions; max_charge_rate and max_discharge_rate must be equal (or set only one)", id)
			}
		}
	}

	// Trade prices and limits render as scalar parameters on the market techs.
	for _, id := range emit.Keys(m.Trade) {
		tr := m.Trade[id]
		if (tr.Import != nil && tr.Import.Price.IsSeries()) || (tr.Export != nil && tr.Export.Price.IsSeries()) {
			return nil, fmt.Errorf("trade %q: a time-series price is not supported for target calliope (scalar only)", id)
		}
		if (tr.Import != nil && tr.Import.Limit.IsSeries()) || (tr.Export != nil && tr.Export.Limit.IsSeries()) {
			return nil, fmt.Errorf("trade %q: a time-series limit is not supported for target calliope (scalar only); pypsa and adopt-net0 honor it", id)
		}
	}

	// Operate mode sizes nothing (flow_cap, storage_cap, source_cap and
	// area_use become inputs): say where a maximum stands in for the installed
	// size, and refuse a model with no fixed capacity at all.
	if j.Experiment.EffectiveMode() == model.ModeOperate {
		ow, err := operateChecks(m)
		warns = append(warns, ow...)
		if err != nil {
			return nil, err
		}
	}

	// HiGHS cannot drive Calliope 0.7's pyomo backend (a persistent-solver
	// incompatibility); where the direct HiGHS backend does not apply, the
	// emitter substitutes cbc.
	solver := calliope07Solver(j)
	if j.Experiment.Solver.Name == "highs" && solver != "highs" {
		warns = append(warns, "solver \"highs\" runs on Calliope only for plan runs without piecewise performance; emitting cbc instead")
	}
	if s := j.Experiment.Solver; calliopeSolverOptions(solver, s) == nil && (s.TimeLimit != nil || s.MIPGap != nil || s.Threads != nil) {
		warns = append(warns, fmt.Sprintf("solver %q: time_limit/mip_gap/threads are not mapped for this solver on calliope (mapped: gurobi, cbc, highs); use config.solve.solver_options via native.calliope", s.Name))
	}
	return warns, nil
}

// operateChecks holds the operate-mode gates. Calliope 0.7 reads every size
// as an input parameter in operate mode (default infinite), so the emitter
// installs each element at its fixed capacity: capacity.existing, else
// capacity.max — the latter is a choice the payload did not make explicitly
// (PyPSA rejects an expandable element there), so it is reported. Trade
// imports are installed at their limit (an unlimited import is legitimately
// unbounded). A model in which nothing defines flow_cap would solve and then
// abort in Calliope's postprocessing on the missing array; it is rejected
// here, before any solver time is spent.
func operateChecks(m *model.Model) ([]string, error) {
	var warns []string
	fixed := false
	installedAtMax := func(c *model.Capacity) (float64, bool) {
		v, ok := fixedCap(c)
		return v, ok && c.Existing <= 0
	}
	for _, id := range emit.Keys(m.Technologies) {
		t := m.Technologies[id]
		if t.Role == model.RoleDemand {
			continue
		}
		if _, ok := fixedCap(t.Capacity); ok {
			fixed = true
		}
		if v, atMax := installedAtMax(t.Capacity); atMax {
			warns = append(warns, fmt.Sprintf("tech %q: operate mode sizes nothing; capacity.max %s is installed as the fixed capacity (set capacity.existing to make it explicit)", id, emit.Ftoa(v)))
		}
		if t.Area != nil && t.Area.Max != nil {
			warns = append(warns, fmt.Sprintf("tech %q: operate mode sizes nothing; area.max %s is installed as the used area (area_use)", id, emit.Ftoa(*t.Area.Max)))
		}
	}
	for _, id := range emit.Keys(m.Transmission) {
		l := m.Transmission[id]
		if _, ok := fixedCap(l.Capacity); ok {
			fixed = true
		}
		if v, atMax := installedAtMax(l.Capacity); atMax {
			warns = append(warns, fmt.Sprintf("transmission %q: operate mode sizes nothing; capacity.max %s is installed as the fixed capacity (set capacity.existing to make it explicit)", id, emit.Ftoa(v)))
		}
	}
	for _, id := range emit.Keys(m.Trade) {
		if tr := m.Trade[id]; tr.Import != nil {
			if _, ok := tr.Import.Limit.Reduce(); ok {
				fixed = true
			}
		}
	}
	if !fixed {
		return warns, fmt.Errorf("mode \"operate\" on calliope needs at least one fixed capacity (a tech or transmission capacity, or an import limit): Calliope's postprocessing reads flow_cap and aborts after the solve without it")
	}
	return warns, nil
}

// Emit writes model.yaml, the data tables, and the extra math file.
func (Calliope) Emit(j *model.Job, outDir string) (string, error) {
	return (Emitter{}).Emit(j, outDir)
}

// Plan drives the Calliope CLI, saving netCDF + CSV results into the output
// directory (no generated driver script needed).
func (Calliope) Plan(j *model.Job, entrypoint string, dirs target.RunDirs) (target.RunPlan, error) {
	return target.RunPlan{
		Target:     model.TargetCalliope,
		Entrypoint: entrypoint,
		Command: []string{"calliope", "run", entrypoint,
			"--save_netcdf", filepath.Join(dirs.OutDir, "results.nc"),
			"--save_csv", filepath.Join(dirs.OutDir, "csv")},
		WorkDir: dirs.RunDir,
	}, nil
}
