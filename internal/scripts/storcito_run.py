# Copyright (c) 2026 BigGeoData & Spatial AI, Technische Hochschule Deggendorf
# SPDX-License-Identifier: MIT

# the plan prepends BASE (input_data), OUT (results) and SOLVER.
# ModelApi adds the renewable share and emitter on/off constraints, quick_solve would drop them
import json
import os
from pathlib import Path

import coati
from storcito.global_vars import MODEL_YEAR
from storcito.model_api import ModelApi

settings = json.load(open(os.path.join(BASE, "_meme_settings.json")))
model = ModelApi(test=False, run_id=0, case_name=settings["case_name"], climate_year=settings["climate_year"],
                 run_type=settings["run_type"], input_data_path=BASE)
model.build_model()
model.define_run_folder(OUT)
model.construct_model()
model.solve_model(settings.get("objective", "pareto"), solver=SOLVER)

# one coati.json per result folder (pareto point), the platform reads those.
# a failed conversion keeps the solved run, the h5 is still in the bundle
options = coati.ExtractOptions(time_start=f"{MODEL_YEAR}-01-01T00:00", time_step="1h")
for h5 in sorted(Path(OUT).rglob("optimization_results.h5")):
    try:
        coati.convert(h5.parent, h5.parent / "coati.json", "adopt-net0-v0-1-10", options)
    except coati.CoatiError as error:
        print(f"coati failed on {h5.parent.name}: {error}")
