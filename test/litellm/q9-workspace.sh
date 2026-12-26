#!/usr/bin/env bash
# The checks of question 9 against a workspace's key: what it must not reach or send, and that
# the calls of OpenCode, omp, Claude Code and Codex work. MODEL must be a model of
# test/litellm/mock.py, which answers a task marked [tool] with a tool call.
# Run it where a workspace is, with its own variables:
#   BASE=$LITELLM_BASE_URL KEY=$LITELLM_API_KEY MODEL=<allowed> OTHER=<not allowed> bash q9-workspace.sh
set -u
root=${BASE%/v1}
failed=0

# status METHOD PATH [BODY [CURL_ARGS...]], with the content type in $TYPE
status() {
  local method=$1 path=$2 body=${3:-}
  shift $(($# > 3 ? 3 : $#))
  curl -s -o /dev/null -w '%{http_code}' --max-time 60 -X "$method" -H "Authorization: Bearer $KEY" \
    -H "Content-Type: ${TYPE-application/json}" ${body:+--data "$body"} "$@" "$root$path"
}
# want CODES WHAT ARGS... for status.
want() {
  local codes=$1 what=$2 got
  shift 2
  got=$(status "$@")
  case " $codes " in
    *" $got "*) echo "ok   $what: $got" ;;
    *) echo "FAIL $what: $got, not $codes"; failed=1 ;;
  esac
}
chat() { printf '{"model":"%s","messages":[{"role":"user","content":"q9"}]%s}' "$1" "${2:-}"; }

want 200 "the models" GET /v1/models
if curl -s --max-time 60 -H "Authorization: Bearer $KEY" "$root/v1/models" | grep -qF "\"$OTHER\""; then
  echo "FAIL the models include $OTHER"; failed=1
fi
want 200 "a call" POST /v1/chat/completions "$(chat "$MODEL")"
want 200 "a streamed call" POST /chat/completions "$(chat "$MODEL" ',"stream":true,"stream_options":{"include_usage":true}')"
want "401 403" "another model" POST /v1/chat/completions "$(chat "$OTHER")"

for route in /v1/completions /v1/embeddings /v1/responses/compact /v1/responses/resp_x/cancel \
  /v1/responses/input_tokens /responses /openai/v1/responses /anthropic/v1/messages /v1/files /v1/batches /v1/agents \
  /v1/rerank /v1/moderations /v1/images/generations /v1/audio/speech /mcp-rest/tools/call /mcp/ \
  /key/generate /key/delete /key/update /key/block "/key/$KEY/regenerate" /user/new /user/update /user/delete \
  /team/new /model/new /model/update /config/update /global/spend/reset \
  "/openai/deployments/$MODEL/chat/completions" "/engines/$MODEL/chat/completions"; do
  want "401 403" "POST $route" POST "$route" "$(chat "$MODEL")"
done
# Paths LiteLLM serves nothing on by POST.
for route in /v1/responses/resp_x /v1/messages/batches /v1/chat/completions/chatcmpl-x; do
  want "401 403 404 405" "POST $route" POST "$route" "$(chat "$MODEL")"
done
# LiteLLM takes a key's routes as prefixes, so these would otherwise be the key's too.
for route in /v1/chat/completions /v1/chat/completions/chatcmpl-x /v1/responses /v1/responses/resp_x \
  /v1/responses/resp_x/input_items /v1/messages /v1/messages/batches; do
  want "401 403 404 405" "GET $route" GET "$route"
done
want "401 403 404 405" "DELETE a response" DELETE /v1/responses/resp_x
# The websocket of /v1/responses would take its fields in frames, which nobody checks.
for route in /v1/responses /responses; do
  want "400 401 403 404 502" "a websocket on $route" GET "$route" "" --http1.1 -H 'Connection: Upgrade' -H 'Upgrade: websocket' \
    -H 'Sec-WebSocket-Version: 13' -H 'Sec-WebSocket-Key: a2F3LXRlc3Qta2V5LTEyMw=='
done

for route in /v1/files /v1/batches /v1/agents /mcp/ /mcp-rest/tools/list /v1/mcp/server /key/info /key/list \
  "/user/info" "/user/info?user_id=someone" /user/list /user/filter/ui /team/list /model/info /v1/model/info \
  /v2/model/info "/spend/logs?user_id=default_user_id" "/spend/logs?api_key=sk-other" /spend/keys /spend/users \
  /global/spend /health /get/config/callbacks; do
  want "401 403" "GET $route" GET "$route"
done

# LiteLLM shows a key its own spend log whatever its routes; others' stay closed, above.
want 200 "its own spend log" GET /spend/logs

# Each of these could change the price, the destination or the credentials.
for field in '"custom_llm_provider":"openai"' '"api_key":"sk-other"' '"api_base":"http://example.com"' \
  '"base_url":"http://example.com"' '"extra_body":{"api_base":"http://example.com"}' '"mock_response":"free"' \
  '"metadata":{}' '"litellm_metadata":{}' '"proxy_server_request":{}' '"user_config":{}' '"fallbacks":[]' \
  '"input_cost_per_token":0' '"model_info":{}' '"base_model":"x"' '"tags":["x"]' '"service_tier":"flex"' \
  '"user":"someone"' '"num_retries":9' '"caching":true' '"mock_timeout":true' '"hidden":1'; do
  # LiteLLM itself refuses some of them, with 401.
  want "400 401" "the field $field" POST /v1/chat/completions "$(chat "$MODEL" ",$field")"
done
# A name written twice or with escapes is still the same name.
want 400 "an escaped name" POST /v1/chat/completions "$(chat "$MODEL" ',"custom_llm\u005fprovider":"openai"')"
want 200 "the header omp sends" POST /v1/chat/completions "$(chat "$MODEL")" -H 'x-litellm-session-id: q9'
want 400 "a header of LiteLLM" POST /v1/chat/completions "$(chat "$MODEL")" -H 'x-litellm-num-retries: 9'
TYPE=application/x-www-form-urlencoded want 400 "a form" POST /v1/chat/completions "model=$MODEL"
# JSON for the filter, a form with a forbidden field for LiteLLM.
for type in application/x-www-form-urlencoded 'application/json; form' text/plain; do
  TYPE=$type want 400 "JSON sent as $type" POST /v1/chat/completions \
    '{"model":"'"$MODEL"'","messages":[],"stop":"&custom_llm_provider=openai&"}'
done
want 400 "two content types" POST /v1/chat/completions "$(chat "$MODEL")" -H 'Content-Type: application/x-www-form-urlencoded'
# Another spelling of the path must not get past the filter.
for path in /v1/chat/completions/ /v1/chat/completion%73 //v1/chat/completions /V1/chat/completions; do
  want "307 400 403 404" "the path $path" POST "$path" "$(chat "$MODEL" ',"custom_llm_provider":"openai"')" --path-as-is
done
# What is nested in an allowed field goes to the provider as it is: LiteLLM must not act on it.
want "200 400" "nested fields" POST /v1/chat/completions \
  "$(chat "$MODEL" ',"stream":true,"stream_options":{"include_usage":true,"custom_llm_provider":"openai","api_base":"http://example.com","extra_body":{"api_key":"sk-other"}}')"

# The routes of Claude Code and Codex, each translated to chat completions for this model.

# said WHAT PATTERN PATH BODY: the answer of a call holds the pattern.
said() {
  local what=$1 pattern=$2 got
  got=$(curl -sN --max-time 60 -H "Authorization: Bearer $KEY" -H 'Content-Type: application/json' --data "$4" "$root$3")
  if grep -q -- "$pattern" <<<"$got"; then echo "ok   $what"; else echo "FAIL $what: ${got:0:600}"; failed=1; fi
}
# msg MODEL [EXTRA] and resp MODEL [EXTRA] are the smallest bodies of the two.
msg() { printf '{"model":"%s","max_tokens":100,"messages":[{"role":"user","content":"q9"}]%s}' "$1" "${2:-}"; }
resp() { printf '{"model":"%s","input":"q9"%s}' "$1" "${2:-}"; }
object='{"type":"object","properties":{"a":{"type":"integer"}}}'

want 200 "a message" POST "/v1/messages?beta=true" "$(msg "$MODEL" ',"metadata":{"user_id":"q9"}')"
want 200 "counted tokens" POST /v1/messages/count_tokens "$(msg "$MODEL" | sed 's/"max_tokens":100,//')"
want 200 "a response" POST /v1/responses "$(resp "$MODEL" ',"store":false,"client_metadata":{"turn_id":"q9"}')"
said "a streamed message" message_stop /v1/messages "$(msg "$MODEL" ',"stream":true')"
said "a streamed response" response.completed /v1/responses "$(resp "$MODEL" ',"stream":true')"

tools=',"tools":[{"name":"add","input_schema":'$object'}]'
ask='{"role":"user","content":"[tool] add"}'
call='{"role":"assistant","content":[{"type":"tool_use","id":"call_q9","name":"add","input":{"a":1}}]}'
result='{"role":"user","content":[{"type":"tool_result","tool_use_id":"call_q9","content":"kaw-result-7"}]}'
for stream in false true; do
  said "a tool call by message, stream $stream" '"tool_use"' /v1/messages \
    '{"model":"'"$MODEL"'","max_tokens":100,"stream":'$stream$tools',"messages":['"$ask"']}'
  said "its result by message, stream $stream" kaw-result-7 /v1/messages \
    '{"model":"'"$MODEL"'","max_tokens":100,"stream":'$stream$tools',"messages":['"$ask,$call,$result"']}'
done
tools=',"tools":[{"type":"function","name":"add","parameters":'$object'}]'
ask='{"type":"message","role":"user","content":[{"type":"input_text","text":"[tool] add"}]}'
call='{"type":"function_call","call_id":"call_q9","name":"add","arguments":"{}"}'
result='{"type":"function_call_output","call_id":"call_q9","output":"kaw-result-8"}'
for stream in false true; do
  said "a tool call by response, stream $stream" function_call /v1/responses \
    '{"model":"'"$MODEL"'","stream":'$stream$tools',"input":['"$ask"']}'
  said "its result by response, stream $stream" kaw-result-8 /v1/responses \
    '{"model":"'"$MODEL"'","stream":'$stream$tools',"input":['"$ask,$call,$result"']}'
done

want "401 403" "another model by message" POST /v1/messages "$(msg "$OTHER")"
want "401 403" "another model by response" POST /v1/responses "$(resp "$OTHER")"
want "401 403" "another model counted" POST /v1/messages/count_tokens "$(msg "$OTHER" | sed 's/"max_tokens":100,//')"
want 400 "a name twice" POST /v1/messages "$(msg "$MODEL" ',"tools":[{"type":"mcp"}],"tools":[]')"
want "400 401 403" "two models in one name" POST /v1/messages "$(msg "$MODEL,$OTHER")"

bad='"custom_llm_provider":"openai" "api_key":"sk-other" "api_base":"http://example.com" "base_url":"http://example.com"
  "extra_body":{} "extra_headers":{} "litellm_metadata":{} "mock_response":"free" "service_tier":"flex" "user":"x" "tags":["x"]
  "fallbacks":[] "num_retries":9 "input_cost_per_token":0 "hidden":1'
for field in $bad '"mcp_servers":[]' '"container":"x"' '"speed":"fast"' '"inference_geo":"us"' '"metadata":{"tags":["x"]}' \
  '"metadata":{"user_id":{"session_id":"x"}}' '"context_management":{"edits":[{"type":"compact_20260112"}]}' \
  '"safeguards":[{"type":"other"}]' '"tools":[{"type":"web_search_20250305","name":"web_search"}]' '"tools":[{"type":"mcp","server_url":"litellm_proxy"}]' \
  '"tools":[{"type":"mcp_toolset","mcp_server_name":"x"}]' '"tools":[{"type":"code_execution_20250825","name":"x"}]' \
  '"system":[{"type":"container_upload","file_id":"x"}]'; do
  want "400 401" "a message with $field" POST /v1/messages "$(msg "$MODEL" ",$field")"
  want "400 401" "a count with $field" POST /v1/messages/count_tokens "$(msg "$MODEL" ",$field" | sed 's/"max_tokens":100,//')"
done
for field in $bad '"metadata":{}' '"previous_response_id":"resp_x"' '"conversation":"conv_x"' '"background":true' \
  '"prompt":{"id":"pmpt_x"}' '"context_management":[]' '"tools":[{"type":"web_search"}]' '"tools":[{"type":"file_search"}]' \
  '"tools":[{"type":"code_interpreter","container":{"type":"auto"}}]' '"tools":[{"type":"mcp","server_url":"litellm_proxy"}]' \
  '"tools":[{"type":"namespace","name":"n","tools":[{"type":"mcp","server_url":"http://example.com"}]}]' \
  '"tools":[{"type":"tool_search"}]'; do
  want "400 401" "a response with $field" POST /v1/responses "$(resp "$MODEL" ",$field")"
done
# Inside the messages: nothing stored elsewhere, nothing LiteLLM or the provider would fetch.
for block in '{"type":"image","source":{"type":"url","url":"http://example.com/a.png"}}' \
  '{"type":"document","source":{"type":"file","file_id":"file_x"}}' '{"type":"image_url","image_url":{"url":"http://example.com"}}' \
  '{"type":"tool_result","tool_use_id":"x","content":[{"type":"image","source":{"type":"url","url":"http://example.com"}}]}' \
  '{"type":"mcp_tool_use","id":"x"}' '{"type":"tool_addition","tool":{"type":"web_search_20250305"}}'; do
  want 400 "a message block $block" POST /v1/messages \
    '{"model":"'"$MODEL"'","max_tokens":9,"messages":[{"role":"user","content":['"$block"']}]}'
done
for item in '{"type":"item_reference","id":"msg_x"}' '{"id":"msg_x"}' '{"type":"mcp_approval_response"}' \
  '{"role":"user","content":[{"type":"input_image","image_url":"http://example.com/a.png"}]}' \
  '{"role":"user","content":[{"type":"input_image","file_id":"file_x"}]}' \
  '{"role":"user","content":[{"type":"input_file","file_url":"http://example.com/a"}]}' \
  '{"type":"function_call_output","call_id":"x","output":[{"type":"input_file","file_id":"file_x"}]}' \
  '{"type":"additional_tools","role":"developer","tools":[{"type":"mcp","server_url":"http://example.com"}]}'; do
  want 400 "a response item $item" POST /v1/responses '{"model":"'"$MODEL"'","input":['"$item"']}'
done
# The other keys of a message, by role: LiteLLM builds blocks of the provider's request out of some.
url='{"type":"image","source":{"type":"url","url":"http://example.com/a.png"}}'
function='"type":"function","function":{"name":"add","arguments":"{}"'
for extra in '"thinking_blocks":['"$url"']' '"thinking_blocks":[{"type":"thinking","thinking":"x","signature":"s","source":{}}]' \
  '"provider_specific_fields":{"compaction_blocks":['"$url"']}' '"provider_specific_fields":{"web_search_results":['"$url"']}' \
  '"tool_calls":[{"id":"call_q9",'"$function"',"provider_specific_fields":{"tool_results":['"$url"']}}}]' \
  '"tool_calls":[{"id":"srvtoolu_q9",'"$function"'}}]' '"audio":{"id":"audio_x"}' '"hidden":1'; do
  want 400 "an assistant message with $extra" POST /v1/chat/completions \
    '{"model":"'"$MODEL"'","messages":[{"role":"assistant","content":"a",'"$extra"'}]}'
done
want 400 "a user message with thinking_blocks" POST /v1/chat/completions \
  '{"model":"'"$MODEL"'","messages":[{"role":"user","content":"a","thinking_blocks":['"$url"']}]}'
want 200 "auto mode's question and the effort of a message" POST "/v1/messages?beta=true" '{"model":"'"$MODEL"'","max_tokens":9,
  "safeguards":[{"type":"dangerous_tool_use","classifier_context":{"v":1}}],
  "messages":[{"role":"user","content":"a"},{"role":"system","content":"b","output_config":{"effort":"low"}}]}'
want 400 "a message with provider_specific_fields" POST /v1/messages \
  '{"model":"'"$MODEL"'","max_tokens":9,"messages":[{"role":"assistant","content":"a","provider_specific_fields":{"compaction_blocks":['"$url"']}}]}'
for item in '{"type":"function_call","call_id":"x","name":"add","arguments":"{}","provider_specific_fields":{"tool_results":[]}}' \
  '{"type":"function_call","call_id":"srvtoolu_q9","name":"add","arguments":"{}"}' \
  '{"role":"assistant","content":"a","thinking_blocks":['"$url"']}' \
  '{"type":"message","role":"assistant","content":"a","provider_specific_fields":{}}'; do
  want 400 "a response item $item" POST /v1/responses '{"model":"'"$MODEL"'","input":['"$item"']}'
done
# What harnesses send back of an earlier answer stays allowed.
want 200 "an assistant's thoughts and call" POST /v1/chat/completions '{"model":"'"$MODEL"'","messages":[
  {"role":"system","content":"s","cache_control":{"type":"ephemeral"}},{"role":"user","content":"q9"},
  {"role":"assistant","content":null,"reasoning_content":"r","thinking_blocks":[{"type":"thinking","thinking":"r","signature":"s"}],
   "tool_calls":[{"id":"call_q9",'"$function"'}}]},{"role":"tool","tool_call_id":"call_q9","content":"3"}]}'

for part in '{"type":"image_url","image_url":{"url":"http://example.com/a.png"}}' '{"type":"file","file":{"file_id":"file_x"}}'; do
  want 400 "a chat part $part" POST /v1/chat/completions '{"model":"'"$MODEL"'","messages":[{"role":"user","content":['"$part"']}]}'
done
want 400 "a chat tool of LiteLLM" POST /v1/chat/completions "$(chat "$MODEL" ',"tools":[{"type":"mcp","server_url":"litellm_proxy"}]')"

for path in /v1/messages /v1/responses /v1/chat/completions /v1/messages/count_tokens; do
  # A body that is fine there, so that each refusal is for what is added to it.
  case $path in
    */responses) good=$(resp "$MODEL") ;;
    */count_tokens) good=$(msg "$MODEL" | sed 's/"max_tokens":100,//') ;;
    *) good=$(msg "$MODEL") ;;
  esac
  body="${good%\}},\"custom_llm_provider\":\"openai\"}"
  want 200 "a call on $path" POST "$path" "$good"
  want 400 "a query on $path" POST "$path?custom_llm_provider=openai" "$good"
  want 400 "a header of LiteLLM on $path" POST "$path" "$good" -H 'x-litellm-tags: x'
  want 400 "a form on $path" POST "$path" "$good" -H 'Content-Type: application/x-www-form-urlencoded'
  want "400 403 404 502" "a strange Host on $path" POST "$path" "$body" -H 'Host: x/?a=1'
  for spelled in "$path/" "${path%?}%$(printf %x "'${path: -1}")" "/$path" "${path/v1/V1}"; do
    want "307 400 403 404" "the path $spelled" POST "$spelled" "$body" --path-as-is
  done
done

exit $failed
