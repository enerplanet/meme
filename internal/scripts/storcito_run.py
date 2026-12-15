# Copyright (c) 2026 BigGeoData & Spatial AI, Technische Hochschule Deggendorf
# SPDX-License-Identifier: MIT

# the plan prepends BASE (input_data), OUT (results) and SOLVER.
# ModelApi adds the renewable share and emitter on/off constraints, quick_solve would drop them
import json
import os

from storcito.model_api import ModelApi

settings = json.load(open(os.path.join(BASE, "_meme_settings.json")))
model = ModelApi(test=False, run_id=0, case_name=settings["case_name"], climate_year=settings["climate_year"],
                 run_type=settings["run_type"], input_data_path=BASE)
model.build_model()
model.define_run_folder(OUT)
model.construct_model()
model.solve_model(settings.get("objective", "pareto"), solver=SOLVER)
