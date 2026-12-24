# 0027 Sign in through a dialog

Status: Proposed (2026-12-24)

## Context

Sign-ins happen in the sandbox ([0009](0009-subscription-logins-stay-in-the-pod.md), [0024](0024-github-sign-in-in-the-sandbox.md)). The plugin showed the vendor's command in a terminal; the first user found opening a link from it and pasting a code back into it fiddly. 0009 records that Anthropic bars developers from handling users' credentials.

## Decision

The user chose a dialog that takes the code. It runs the vendor's unmodified command in a terminal that isn't shown, reads the terminal's screen for the link and the one-time code, and types the code the user pastes into it. Tokens and credential files are never read; the pasted code is never stored or logged. The command may run for 15 minutes, GitHub's with its clone for 30. The terminal is ended after a successful sign-in, and else an hour after the command ended, so that someone who comes back sees the result. A dialog takes up only a terminal its browser started. Only links to the vendor's own sign-in pages are shown.

## Consequences

- The pasted code passes through the plugin in the browser and the Paseo connection to the sandbox. While the terminal lives, up to an hour after a failed or unseen sign-in, its screen can hold the code.
- A vendor changing its output can break the dialog; the image's test reads the real commands' output with the plugin's code, and the terminal can still be opened.
- This replaces "the terminal shows the sign-in" for the plugin.
- The dialog works per sandbox for now. The owner has decided that accounts will belong to the user; a later ADR replaces 0009.
