# 0011 Choose the open-model harness by test

Status: Proposed (2026-12-22)

## Context

Open models need a harness of their own. Pi leaves out permissions, subagents and plan mode on purpose. OpenCode and Oh My Pi (omp) have all of them, and both have `/goal`. OpenCode was the first choice mainly because it was already in the notes.

## Decision

Give OpenCode and omp the same task on the same model and choose afterwards. Neither is the default. Leave Pi out.

## Consequences

- Until then the image carries both.
- This is easy to reverse: Paseo supports both, and models come from LiteLLM either way.
- callguard has an untested plugin for OpenCode and nothing for omp.
- Research: [harnesses for open models](../research/acp-and-harnesses.md#5-harnesses-for-open-models).
