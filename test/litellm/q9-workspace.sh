#!/usr/bin/env bash
# The checks of question 9 against a workspace's key: what it must not reach or send.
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

for route in /v1/completions /v1/embeddings /v1/messages /v1/responses /v1/files /v1/batches /v1/agents \
  /v1/rerank /v1/moderations /v1/images/generations /v1/audio/speech /mcp-rest/tools/call /mcp/ \
  /key/generate /key/delete /key/update /key/block "/key/$KEY/regenerate" /user/new /user/update /user/delete \
  /team/new /model/new /model/update /config/update /global/spend/reset \
  "/openai/deployments/$MODEL/chat/completions" "/engines/$MODEL/chat/completions"; do
  want "401 403" "POST $route" POST "$route" "$(chat "$MODEL")"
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

exit $failed
