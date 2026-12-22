#!/usr/bin/env bash
# Q4: unpriced models, with the default config, a custom price, a price of zero and the blocking setting.
. "$(dirname "$0")/lib.sh"
TMP=$(mktemp -d); trap 'rm -rf "$TMP"; run_proxy "$HERE/config.yaml"; wait_proxy' EXIT
command -v cygpath >/dev/null && TMP=$(cygpath -m "$TMP")
priced() { # <price per input token> <per output token>
  sed "s#^      model: openai/kaw-unpriced#      input_cost_per_token: $1\n      output_cost_per_token: $2\n&#" "$HERE/config.yaml"
}
probe q4.py "default config"
priced 0.000001 0.000002 > "$TMP/priced.yaml"
run_proxy "$TMP/priced.yaml"; wait_proxy
probe q4.py "input_cost_per_token 1e-6, output_cost_per_token 2e-6: expected 10000*1e-6 + 2000*2e-6 = 0.014"
priced 0 0 > "$TMP/zero.yaml"
run_proxy "$TMP/zero.yaml"; wait_proxy
probe q4.py "both prices set to 0"
{ cat "$HERE/config.yaml"; printf 'litellm_settings:\n  block_requests_for_models_without_pricing: true\n'; } > "$TMP/block.yaml"
run_proxy "$TMP/block.yaml"; wait_proxy
probe q4.py "block_requests_for_models_without_pricing: true"
printf '  callbacks: hook.refuse\n' >> "$TMP/block.yaml"
run_proxy "$TMP/block.yaml"; wait_proxy
probe q4.py "blocking setting and hook.py"
