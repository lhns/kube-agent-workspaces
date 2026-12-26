"""Lets only known requests through to LiteLLM.

One unknown field can make a call cost nothing, or send the provider's key elsewhere
(docs/test-results-litellm.md, question 9), so the lists are of what is allowed. And a key's
allowed_routes match by prefix, so /v1/responses alone would also grant what lies under it,
such as other people's stored responses.

It runs as LiteLLM's custom_auth, not as a pre-call hook: a hook sees the body with
LiteLLM's own fields mixed in, such as metadata, and cannot tell who set them. It does not
authenticate anyone: it hands the key back to LiteLLM, which needs
custom_auth_run_common_checks, or it would skip the users' budgets.

The controller asks for this behaviour before it opens /v1/messages and /v1/responses to keys
(internal/llm, FiltersModelCalls).
"""
import json
import secrets

from fastapi import Request

import litellm
from litellm.proxy import proxy_server
from litellm.proxy._types import ProxyException, hash_token
from litellm.proxy.auth.auth_checks import get_key_object

# LiteLLM's own headers set retries, timeouts, tags and more. These two only label the logs,
# and omp sends the first.
HEADERS = ("x-litellm-session-id", "x-litellm-trace-id")


def refuse(what, code=400):
    return ProxyException(message=what + " is not allowed in the request", type="bad_request_error", param=None, code=code)


# What is nested in an allowed field must not make LiteLLM or the provider act on something
# the key did not send: a server's tool, a stored file or response, an address to fetch.

def inline(url):
    """Content is sent along, never fetched."""
    if not (isinstance(url, str) and url.startswith("data:")):
        raise refuse("content by address")


def blocks(content, kinds):
    if content is None or isinstance(content, str):
        return
    if not isinstance(content, list):
        raise refuse("content that is neither text nor a list")
    for block in content:
        if not isinstance(block, dict) or block.get("type") not in kinds:
            raise refuse("a content block of this type")
        if "file_id" in block or "file_url" in block:
            raise refuse("a file by reference")
        if "image_url" in block:
            image = block["image_url"]
            inline(image.get("url") if isinstance(image, dict) else image)
        if "file_data" in block:
            inline(block["file_data"])
        if "file" in block:
            file = block["file"]
            if not isinstance(file, dict) or "file_id" in file:
                raise refuse("a file by reference")
            inline(file.get("file_data"))
        if block["type"] in ("image", "document"):
            source = block.get("source")
            if not isinstance(source, dict) or source.get("type") not in ("base64", "text", "content"):
                raise refuse("content by address")
            blocks(source.get("content"), kinds)
        if "tool" in block:
            tool = block["tool"]
            if not isinstance(tool, dict) or tool.get("type") != "tool_reference":
                raise refuse("a tool added by a message")
        blocks(block.get("content"), kinds)


# The keys of messages and of what is in them, too, are lists of what is allowed: out of others,
# such as provider_specific_fields, LiteLLM builds blocks of the provider's request that
# nothing here would look into.

def only(value, keys, what):
    if not isinstance(value, dict) or not set(value) <= set(keys.split()):
        raise refuse(what)


def listed(value, what):
    if value is None:
        return []
    if not isinstance(value, list):
        raise refuse(what + " that is not a list")
    return value


def text(value, keys, what):
    for key in keys.split():
        if not isinstance(value.get(key), (str, type(None))):
            raise refuse(what)


def signature(value):
    """What Gemini wants back with a tool call."""
    if value.get("provider_specific_fields") is not None:
        only(value["provider_specific_fields"], "thought_signature", "these provider_specific_fields")
        text(value["provider_specific_fields"], "thought_signature", "this thought_signature")


def client_call(call_id):
    """LiteLLM rebuilds a call of Anthropic's own server tools from this prefix."""
    if not isinstance(call_id, (str, type(None))) or (call_id or "").startswith("srvtoolu_"):
        raise refuse("this tool call id")


def function(value):
    if value is not None:
        only(value, "name arguments provider_specific_fields", "this function call")
        text(value, "name arguments", "this function call")
        signature(value)


def tool_calls(value):
    for call in listed(value, "tool_calls"):
        only(call, "id type index function custom cache_control provider_specific_fields", "this tool call")
        client_call(call.get("id"))
        cache(call)
        signature(call)
        function(call.get("function"))
        if call.get("custom") is not None:
            only(call["custom"], "name input", "this tool call")
            text(call["custom"], "name input", "this tool call")


def cache(value):
    if value.get("cache_control") is not None:
        only(value["cache_control"], "type ttl", "this cache_control")
        text(value["cache_control"], "type ttl", "this cache_control")


def thinking(value):
    """The model's signed thoughts, sent back as they came."""
    for block in listed(value, "thinking_blocks"):
        kind = block.get("type") if isinstance(block, dict) else None
        if kind not in ("thinking", "redacted_thinking"):
            raise refuse("a thinking block of this type")
        only(block, "type thinking signature data cache_control", "this thinking block")
        text(block, "thinking signature data", "this thinking block")
        cache(block)


# Chat completions: what OpenCode and omp send, and the same of the API, by role.
TEXT = "role content name cache_control"
CHAT_ROLES = {
    "system": TEXT, "developer": TEXT, "user": TEXT, "function": TEXT,
    "tool": TEXT + " tool_call_id",
    "assistant": TEXT + """ refusal tool_calls function_call
        reasoning reasoning_content reasoning_text reasoning_details thinking_blocks""",
}


def chat_message(message, role):
    text(message, "name tool_call_id refusal reasoning reasoning_content reasoning_text", "this message")
    client_call(message.get("tool_call_id"))
    cache(message)
    tool_calls(message.get("tool_calls"))
    function(message.get("function_call"))
    thinking(message.get("thinking_blocks"))
    for detail in listed(message.get("reasoning_details"), "reasoning_details"):
        only(detail, "type id format index data text summary signature", "these reasoning_details")
        if not all(isinstance(v, (str, int, type(None))) for v in detail.values()):
            raise refuse("these reasoning_details")


def messages(body, roles, kinds):
    for message in listed(body.get("messages", []), "messages"):
        role = message.get("role") if isinstance(message, dict) else None
        if not isinstance(role, str) or role not in roles:
            raise refuse("a message of this role")
        only(message, roles[role], "a field of a " + role + " message")
        blocks(message.get("content"), kinds)
        yield message, role


def tools(value, allowed):
    """allowed(tool) says whether the tool runs in the harness, not at a server."""
    if value is None:
        return
    if not isinstance(value, list):
        raise refuse("tools that are not a list")
    for tool in value:
        if not isinstance(tool, dict) or not allowed(tool):
            raise refuse("a tool of this type")


CHAT_BLOCKS = "text image_url input_audio file refusal thinking redacted_thinking".split()


def chat_tool(tool):
    return tool.get("type") in ("function", "custom")


def check_chat(body):
    for message, role in messages(body, CHAT_ROLES, CHAT_BLOCKS):
        chat_message(message, role)
    tools(body.get("tools"), chat_tool)


MESSAGES_BLOCKS = """text image document tool_use tool_result thinking redacted_thinking
tool_reference tool_addition tool_removal search_result""".split()
# Anthropic's tools that the harness runs itself, and the free search through its own tools.
CLIENT_TOOLS = ("bash_", "text_editor_", "computer_", "memory_", "tool_search_tool_")
# Claude Code's WebSearch, which runs at Anthropic and costs per search; own_anthropic says for
# whom. Later versions of it also run code there.
WEB_SEARCH = "web_search_20250305"


def messages_tool(tool):
    kind = tool.get("type")
    return kind in (None, "custom") or isinstance(kind, str) and kind.startswith(CLIENT_TOOLS)


def web_search(tool):
    if tool.get("type") != WEB_SEARCH:
        return False
    only(tool, "type name max_uses allowed_domains blocked_domains cache_control", "this web search")
    text(tool, "name", "this web search")
    cache(tool)
    if type(tool.get("max_uses", 1)) is not int:
        raise refuse("this web search")
    for key in ("allowed_domains", "blocked_domains"):
        if not all(isinstance(domain, str) for domain in listed(tool.get(key), key)):
            raise refuse("this web search")
    return True


# A system message may set the effort from there on.
MESSAGES_ROLES = {"user": "role content", "assistant": "role content", "system": "role content output_config"}


def safeguards(value):
    """Auto mode's question whether a tool call is dangerous, which Anthropic answers beside its
    reply. The context is data for its classifier and changes with Claude Code's versions, so it
    isn't looked into: nothing in it is fetched, and LiteLLM reads it only with a classifier
    model of its own (safeguards_classifier_model), which the chart doesn't set."""
    for item in listed(value, "safeguards"):
        only(item, "type classifier_context", "this safeguard")
        if item.get("type") != "dangerous_tool_use" or not isinstance(item.get("classifier_context", {}), dict):
            raise refuse("this safeguard")


def check_messages(body):
    for message, _ in messages(body, MESSAGES_ROLES, MESSAGES_BLOCKS):
        if message.get("output_config") is not None:
            only(message["output_config"], "effort", "this output_config of a message")
            text(message["output_config"], "effort", "this output_config of a message")
    blocks(body.get("system"), MESSAGES_BLOCKS)
    tools(body.get("tools"), lambda tool: messages_tool(tool) or web_search(tool))
    safeguards(body.get("safeguards"))
    # LiteLLM takes metadata.user_id as the end user and reads tags and more out of other
    # metadata. Claude Code sends a user_id only.
    metadata = body.get("metadata", {"user_id": ""})
    if not (isinstance(metadata, dict) and set(metadata) <= {"user_id"} and isinstance(metadata.get("user_id", ""), str)):
        raise refuse("metadata other than a user_id")
    # Compaction is a second model call, for some providers made by LiteLLM itself.
    management = body.get("context_management")
    if management is not None:
        edits = management.get("edits") if isinstance(management, dict) and set(management) == {"edits"} else None
        if not isinstance(edits, list) or not all(
            isinstance(e, dict) and str(e.get("type")).startswith(("clear_thinking_", "clear_tool_uses_")) for e in edits
        ):
            raise refuse("this context_management")
    output = body.get("output_config")
    if output is not None and not (isinstance(output, dict) and set(output) <= {"effort", "format", "task_budget"}):
        raise refuse("this output_config")


RESPONSES_BLOCKS = "input_text output_text input_image input_file refusal reasoning_text summary_text text".split()
# The items of input and their keys: what Codex sends, and the same of the API. item_reference,
# and web search, MCP and other calls of a server's tools, are left out.
ITEM = "type id status call_id "
RESPONSES_ITEMS = {
    "message": "type id status role content phase cache_control",
    "reasoning": "type id status summary content encrypted_content",
    "function_call": ITEM + "name namespace arguments cache_control provider_specific_fields",
    "function_call_output": ITEM + "name output cache_control",
    "custom_tool_call": ITEM + "name namespace input",
    "custom_tool_call_output": ITEM + "name output",
    "local_shell_call": ITEM + "action",
    "local_shell_call_output": ITEM + "output",
    "tool_search_call": ITEM + "execution arguments",
    "tool_search_output": ITEM + "execution tools",
    "additional_tools": "type id role tools",
}


def responses_tool(tool):
    kind = tool.get("type")
    if kind == "namespace":
        tools(tool.get("tools"), responses_tool)
        return True
    if kind == "tool_search":
        return tool.get("execution") == "client"
    return kind in ("function", "custom", "local_shell")


def check_responses(body):
    tools(body.get("tools"), responses_tool)
    items = body.get("input")
    if isinstance(items, str):
        return
    if not isinstance(items, list):
        raise refuse("an input that is neither text nor a list")
    for item in items:
        # Without a type it is a message; with neither, a reference to a stored item.
        kind = item.get("type", "message" if "role" in item else None) if isinstance(item, dict) else None
        if not isinstance(kind, str) or kind not in RESPONSES_ITEMS:
            raise refuse("an input item of this type")
        only(item, RESPONSES_ITEMS[kind], "a field of a " + kind + " item")
        client_call(item.get("call_id"))
        cache(item)
        signature(item)
        tools(item.get("tools"), responses_tool)
        for part in ("content", "output", "summary"):
            blocks(item.get(part), RESPONSES_BLOCKS)


# What OpenCode and omp send, and the rest of the chat completions API that changes neither
# the price nor where the call goes.
CHAT = frozenset("""
model messages stream stream_options max_tokens max_completion_tokens temperature top_p n stop
presence_penalty frequency_penalty logit_bias logprobs top_logprobs seed response_format
tools tool_choice parallel_tool_calls functions function_call reasoning_effort verbosity
prediction prompt_cache_key prompt_cache_retention safety_identifier store
""".split())
# What Claude Code sends, and the same of the Messages API.
MESSAGES = frozenset("""
model messages system max_tokens stream stop_sequences temperature top_p top_k tools tool_choice
thinking output_config metadata context_management safeguards
""".split())
COUNT_TOKENS = frozenset("model messages system tools tool_choice thinking output_config context_management".split())
# What Codex sends, and the same of the Responses API. Not previous_response_id and
# conversation, which name someone's stored response, nor background and prompt.
RESPONSES = frozenset("""
model input instructions stream stream_options tools tool_choice parallel_tool_calls reasoning
text include store prompt_cache_key prompt_cache_retention client_metadata max_output_tokens
temperature top_p top_logprobs truncation
""".split())

# The only model calls, each with its fields and what to check inside them. Claude Code adds
# ?beta=true; no other query is known, and LiteLLM takes fields from the query.
BETA = (b"", b"beta=true")
ROUTES = {
    "/chat/completions": (CHAT, check_chat, (b"",)),
    "/v1/chat/completions": (CHAT, check_chat, (b"",)),
    "/v1/messages": (MESSAGES, check_messages, BETA),
    "/v1/messages/count_tokens": (COUNT_TOKENS, check_messages, BETA),
    "/v1/responses": (RESPONSES, check_responses, (b"",)),
}


def unique(pairs):
    """A name written twice: LiteLLM's parser must not get to pick another one than we check."""
    found = dict(pairs)
    if len(found) != len(pairs):
        raise ValueError
    return found


def search_counted(params):
    """Whether a search with this deployment is covered by a subscription, which setup tokens
    belong to, or has a price: the controller's, or in LiteLLM's list."""
    known = litellm.model_cost.get(params["model"].removeprefix("anthropic/")) or {}
    price = "search_context_cost_per_query"
    return bool(params.get("api_key", "").startswith("sk-ant-oat") or params.get(price) or known.get(price))


async def own_anthropic(api_key, model):
    """Whether the key calls an Anthropic account of a user by this name, and its searches are
    counted: the controller registers those under "u/", which the chart refuses for the
    administrator's models."""
    key = await get_key_object(hash_token(api_key), proxy_server.prisma_client, proxy_server.user_api_key_cache)
    name = (key.aliases or {}).get(model, model)
    found = proxy_server.llm_router.registry().deployments(name) if name.startswith("u/") else None
    return bool(found) and all(
        m["litellm_params"]["model"].startswith("anthropic/") and search_counted(m["litellm_params"]) for m in found
    )


async def check(request: Request, api_key, fields, inside, queries):
    for name in request.headers:
        name = name.lower()
        if name.startswith("x-litellm-") and name not in HEADERS or name == "custom-llm-provider":
            raise refuse("the header " + name)
    if request.scope.get("query_string", b"") not in queries:
        raise refuse("this query string")
    # LiteLLM reads a form as a form, so one that is also JSON would show it other fields.
    kinds = [k.lower().replace(" ", "") for k in request.headers.getlist("content-type")]
    if kinds not in (["application/json"], ["application/json;charset=utf-8"]):
        raise refuse("a content type other than application/json")
    try:
        # Only UTF-8: LiteLLM must not read other text out of the same bytes.
        body = json.loads((await request.body()).decode(), object_pairs_hook=unique)
    except (ValueError, RecursionError):
        body = None
    if not isinstance(body, dict):
        raise refuse("a body that is not a JSON object with each name once")
    for field in body:
        if field not in fields:
            raise refuse("the field " + json.dumps(field))
    # A list of models in one name would call them all.
    if "model" in body and not (isinstance(body["model"], str) and "," not in body["model"]):
        raise refuse("this model name")
    try:
        inside(body)
    except RecursionError:
        raise refuse("content nested this deeply")
    if any(tool.get("type") == WEB_SEARCH for tool in body.get("tools") or []):
        if not await own_anthropic(api_key, body.get("model", "")):
            raise refuse("web search with this model")


async def auth(request: Request, api_key: str) -> str:
    # The path LiteLLM judges and serves. request.url.path is rebuilt with the Host header.
    path = request.scope["path"]
    route = ROUTES.get(path.rstrip("/")) if request.method == "POST" else None
    if route:
        await check(request, api_key, *route)
        return api_key
    master = proxy_server.master_key
    if master and secrets.compare_digest((api_key or "").encode(), master.encode()):
        return api_key
    # A key may change nothing else, and read nothing under a model call: LiteLLM's stored
    # completions and responses, and the websocket of /v1/responses, whose frames nobody checks.
    under = any(path.rstrip("/") == r or path.startswith(r + "/") for r in ROUTES)
    if under or request.method not in ("GET", "HEAD", "OPTIONS"):
        raise refuse("this route", 403)
    return api_key
