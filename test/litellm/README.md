# LiteLLM tests

LiteLLM with Postgres, a fake provider (`mock.py`) and a client, on one Docker network. No real API key is used or needed. Results: [docs/test-results-litellm.md](../../docs/test-results-litellm.md).

Needs Docker and Bash (Git Bash works). Nothing is bind-mounted or published, so a remote Docker host works too. It takes about 3 GB of disk for LiteLLM and Postgres, and 2.6 GB more for the harness image.

```sh
./up.sh                     # start; on the test host LiteLLM took 3 to 4 minutes
. ./lib.sh
probe q1.py                 # Q1: what is counted (about 2 min)
probe q2.py                 # Q2, Q3: budgets; waits for a budget reset (about 14 min)
probe q2-parallel.py        # Q2: parallel calls (about 2 min)
./q2-restart.sh             # Q2: restart and kill
./q3.sh                     # Q3: OpenCode and omp; builds their image
./q4.sh                     # Q4: unpriced models; restarts LiteLLM several times
probe q5.py                 # Q5, Q6: keys and user budgets (about 2 min)
probe q5-again.py           # Q5: the same value twice, deleted keys
probe q5-delete.py          # Q5: deleting a key and the user's budget
./q7.sh                     # Q7: memory, load, Postgres down
./q8.sh                     # Q8: outbound connections, internal network; ends with a new up.sh
probe q9.py                 # Q9: routes and request fields
probe q9-more.py            # Q9: minted keys, restricted keys
probe q9-cost.py            # Q9: request fields and counting
probe q9-models.py          # Q9: every GET route, for other models and users (about 4 min)
probe q9-leaks.py           # Q9: what the routes it finds show
./q9-vendor.sh              # Q9: where custom_llm_provider sends the provider key
./routes.sh             # the routes of Claude Code and Codex; starts its own stack
./q10.sh                # Q10: accounts per user; starts its own stack
./accounts.sh           # accounts: two of one vendor, restart, emptied database; its own stack
./unchanged.sh IMAGE    # the harnesses' own requests, recorded now: what reaches the vendor; its own stack
./down.sh                   # removes the containers and networks
docker image rm kaw-llm-harness:test
```

`filter_test.py` checks the chart's filter alone, without Docker or LiteLLM (`make filter-test`). [`../harness-requests/check.sh`](../harness-requests/check.sh) runs the harnesses of a workspace image against it and fails when a request is refused; the image's CI runs it.

`q9-workspace.sh` asks the same of a workspace's own key, through its proxy; `hack/e2e.sh` runs it on pull requests that touch the code, the chart or the image, so run that before the pinned LiteLLM moves, and `unchanged.sh`, which nothing else runs.

Most runs are longer than a minute, because LiteLLM writes spend in batches and resets budgets every 10 minutes, and it is slow to start.

On a host that others use, `PREFIX=name` names the containers and networks of `up.sh`, `down.sh`, `routes.sh`, `unchanged.sh` and `q10.sh` (the other scripts expect the default).

The mock picks its behaviour from a marker in the last user message, see the top of `mock.py`. `GET http://kaw-llm-mock:8000/_log` shows what reached it.

DeepSeek is cheaper off-peak and LiteLLM follows that, so the same run costs twice as much between 01:00 and 04:00 and between 06:00 and 10:00 UTC on weekdays.
