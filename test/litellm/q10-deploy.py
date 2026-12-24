"""Question 10b: a model added while LiteLLM runs, its key changed, and os.environ/ in it.
Run it with "add", restart LiteLLM, run it with "after". The proxy needs KAW_SECRET set."""
import sys

from lib import *

PARAMS = {"model": "custom_openai/mock", "api_base": "http://kaw-llm-mock:8000/v1", "api_key": "sk-first",
          "input_cost_per_token": 0.000001, "output_cost_per_token": 0.000002}


def auth_of(model):
    mock_reset()
    status, _, text = chat(MASTER, "hi", model=model)
    return status, [e["auth"] for e in mock_log()], "" if status == 200 else text[:200]


def add(name, params):
    status, body = api("POST", "/model/new", {"model_name": name, "model_info": {"id": name},
                                              "litellm_params": params})
    print("model/new", name, status, "" if status == 200 else str(body)[:300])


if sys.argv[1] == "add":
    add("kaw-run", PARAMS)
    print("at once:", auth_of("kaw-run"))
    status, body = api("PATCH", "/model/kaw-run/update", {"litellm_params": {"api_key": "sk-second"}})
    print("patched", status, "" if status == 200 else str(body)[:300])
    print("at once after the change:", auth_of("kaw-run"))
    add("kaw-env", {**PARAMS, "api_key": "os.environ/KAW_SECRET"})
    print("os.environ/ as api_key:", auth_of("kaw-env"))
    add("kaw-envbase", {**PARAMS, "api_base": "os.environ/KAW_BASE"})
    mock_reset("kaw-llm-canary")
    print("os.environ/ as api_base:", auth_of("kaw-envbase"),
          "canary:", [(e["path"], e["auth"]) for e in mock_log("kaw-llm-canary")])
for name in ("kaw-run", "kaw-env"):
    print(sys.argv[1], name, auth_of(name))
status, body = api("GET", "/model/info?litellm_model_id=kaw-env")
print("model/info of kaw-env shows:", {k: v for k, v in body["data"][0]["litellm_params"].items() if "api" in k})
