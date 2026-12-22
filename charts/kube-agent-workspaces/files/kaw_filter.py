"""Lets only known fields of a chat completion through to LiteLLM.

One unknown field can make a call cost nothing, or send the provider's key elsewhere
(docs/test-results-litellm.md, question 9), so the list is of what is allowed.

It runs as LiteLLM's custom_auth, not as a pre-call hook: a hook sees the body with
LiteLLM's own fields mixed in, such as metadata, and cannot tell who set them. It does not
authenticate anyone: it hands the key back to LiteLLM, which needs
custom_auth_run_common_checks, or it would skip the users' budgets.
"""
import json

from fastapi import Request

from litellm.proxy._types import ProxyException

# What OpenCode and omp send, and the rest of the chat completions API that changes neither
# the price nor where the call goes.
ALLOWED = frozenset("""
model messages stream stream_options max_tokens max_completion_tokens temperature top_p n stop
presence_penalty frequency_penalty logit_bias logprobs top_logprobs seed response_format
tools tool_choice parallel_tool_calls functions function_call reasoning_effort verbosity
prediction prompt_cache_key prompt_cache_retention safety_identifier store
""".split())

CHAT = ("/chat/completions", "/v1/chat/completions")
# LiteLLM's own headers set retries, timeouts, tags and more. These two only label the logs,
# and omp sends the first.
HEADERS = ("x-litellm-session-id", "x-litellm-trace-id")


def refuse(what):
    return ProxyException(message=what + " is not allowed in the request", type="bad_request_error", param=None, code=400)


async def auth(request: Request, api_key: str) -> str:
    if request.method == "POST" and request.url.path.rstrip("/") in CHAT:
        for name in request.headers:
            if name.lower().startswith("x-litellm-") and name.lower() not in HEADERS:
                raise refuse("the header " + name)
        # LiteLLM reads a form as a form, so one that is also JSON would show it other fields.
        kinds = [k.lower().replace(" ", "") for k in request.headers.getlist("content-type")]
        if kinds not in (["application/json"], ["application/json;charset=utf-8"]):
            raise refuse("a content type other than application/json")
        try:
            body = json.loads(await request.body())
        except ValueError:
            body = None
        if not isinstance(body, dict):
            raise refuse("a body that is not a JSON object")
        for field in body:
            if field not in ALLOWED:
                raise refuse("the field " + json.dumps(field))
    return api_key
