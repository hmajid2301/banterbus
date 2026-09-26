# Banter Bus bot harness

This bot harness was completely coded by AI while splitting MR !322 into smaller reviewable MRs.

It drives multiple websocket bot players through a Banter Bus game. The harness can run in normal mode for smoke coverage or chaos mode to exercise timing, reconnect, validation, and protocol edge cases.

Use it as a QA tool, not production code. Findings from earlier runs were moved to the private notes notebook at `~/projects/notes/projects/banterbus/findings-to-fix.md`.

## Run

```bash
go run ./cmd/bot -url ws://localhost:8381/ws -players 4 -mode normal -max-runtime 4m
```

With Taskfile:

```bash
task bot:run -- -players 4 -mode chaos
```
