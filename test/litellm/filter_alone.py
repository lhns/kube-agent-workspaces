"""The chart's filter without LiteLLM: stand-ins for the few names it imports, and one call."""
import asyncio
import importlib.util
import json
import pathlib
import sys
import types

FILTER = pathlib.Path(__file__).resolve().parents[2] / "charts/kube-agent-workspaces/files/kaw_filter.py"
MASTER = "sk-master"


class ProxyException(Exception):
    def __init__(self, message, type, param, code):
        super().__init__(message)
        self.message, self.code = message, code


class Request:
    def __init__(self, method, path, query, headers, body):
        self.method, self._body = method, body
        self.scope = {"path": path, "query_string": query.encode()}
        self.headers = Headers(headers)

    async def body(self):
        return self._body


class Headers(list):
    """Of (name, value) pairs, as Starlette's: iterating gives the names."""

    def __iter__(self):
        return (name for name, _ in super().__iter__())

    def getlist(self, name):
        return [v for n, v in super().__iter__() if n.lower() == name]


def load(aliases, deployments, path=FILTER):
    """The filter in a LiteLLM where every key but "sk-unknown" has these aliases, and the models
    are these: {name: its litellm_params}."""

    async def get_key_object(hashed_token, prisma_client, user_api_key_cache):
        if hashed_token == "sk-unknown":
            raise ProxyException("no such key", None, None, 401)
        return types.SimpleNamespace(aliases=aliases)

    registry = types.SimpleNamespace(
        deployments=lambda name: [{"litellm_params": deployments[name]}] if name in deployments else [])
    server = types.SimpleNamespace(master_key=MASTER, prisma_client=None, user_api_key_cache=None,
                                   llm_router=types.SimpleNamespace(registry=lambda: registry))
    modules = {"fastapi": {"Request": Request}, "litellm": {"model_cost": {"claude-listed": {"search_context_cost_per_query": {"search_context_size_medium": 0.01}},
                                         "claude-no-search": {"input_cost_per_token": 1e-6}}}, "litellm.proxy": {"proxy_server": server},
               "litellm.proxy._types": {"ProxyException": ProxyException, "hash_token": lambda token: token},
               "litellm.proxy.auth": {}, "litellm.proxy.auth.auth_checks": {"get_key_object": get_key_object}}
    for name, content in modules.items():
        sys.modules[name] = types.ModuleType(name)
        vars(sys.modules[name]).update(content)
    spec = importlib.util.spec_from_file_location("kaw_filter", path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


def refusal(module, path, body, method="POST", query="", headers=(("content-type", "application/json"),), key="sk-key"):
    """Why the filter refuses the call, or None."""
    raw = body if isinstance(body, bytes) else json.dumps(body).encode()
    try:
        asyncio.run(module.auth(Request(method, path, query, headers, raw), key))
    except ProxyException as e:
        return e.message
    return None
