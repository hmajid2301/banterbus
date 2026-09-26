---
name: playing
description: Use when asked to play or QA-test the project with AI agents/browsers. The project is Banter Bus (banterbus). Also use when told to "play the game", "run another game", spawn player agents for the fibbing_it party game, or investigate Banter Bus gameplay bugs with real browser sessions.
---

# Playing the project: Banter Bus

## Overview

Run N AI agents as real browser players (playwright-cli, one named session per player) against a live Banter Bus server. Each agent = one player + QA probe. Coordination via files in /tmp/banterbus-ai; findings via per-player markdown reports. Jev (decision engine) can drive answers/votes for consistency; scripted driver runs are the fast deterministic alternative. QA specialist agents (XSS, responsive, a11y) test non-gameplay surfaces in parallel.

## Environment (verify first)

- Ports come from `.env` (read by both `docker compose` and `task`): postgres `POSTGRES_PORT`
  (default 15432), redis `REDIS_PORT` (default 16379), oauth2 `OAUTH2_PORT` (default 19091).
  Never point the app at the default postgres port 5432 — on shared hosts that is an unrelated
  database.
- Preferred way to run the app: `task dev` from the repo root (starts the compose profiles,
  then `air` + templ/tailwind watchers on port **8381**). It picks the ports up from `.env`.
  Docker needs `sg docker -c '...'` on hosts where the user lacks the docker group; a herdr
  pane survives between commands (`herdr pane run <pane-id> 'cd ... && sg docker -c "bash /path/to/task-dev.sh"'`).
- Verify before playing: `curl -s -o /dev/null -w "%{http_code}" http://localhost:8381/` → 200.
  The old QA instance on :8082 runs a stale build — do not QA against it.
- DB on **:15432** (postgres/postgres, db `banterbus`): room/round/vote ground truth when an
  agent claims a bug. Read-only via psql; verify the room state before filing "server did X"
  findings — agents misread screens more often than the server misbehaves.
- playwright-cli is NOT on PATH. Run it via: `cd /home/haseeb/projects/banterbus && nix develop ~/projects/lettucego -c bash -c 'playwright-cli -s=<session> <args>'` (~3s nix overhead; batch multiple playwright commands inside one bash -c).
- Subagent model: use `deepseek/deepseek-v4-flash` (provider-qualified). Bare `deepseek-v4-flash` or gpt-5.4 will fail to spawn. glm-5.3:cloud works until ollama session quota 429s.
- Screenshots for UI critique: ollama `kimi-k3:cloud` has vision (localhost:11434):
  `curl -s http://localhost:11434/api/generate -d '{"model":"kimi-k3:cloud","prompt":"...","images":["<base64>"],"stream":false}'` — response `.response` field, thinking is separate. Use it to validate screens look right after UI changes.

## Orchestration protocol

1. `mkdir -p /tmp/banterbus-ai/reports && rm -f /tmp/banterbus-ai/room-code.txt /tmp/banterbus-ai/reports/*`
2. Spawn ONE host agent (persistent coordination, `await_result: false`). Host: opens the server URL, fills nickname, clicks **Start** (creates fibbing_it room), writes ONLY the room code to `/tmp/banterbus-ai/room-code.txt`.
3. Poll `room-code.txt` (~10s intervals, ≤4 min). Code file empty = host failed — check its run status, do NOT spawn joiners.
4. Spawn N-1 joiners in parallel with the code. 6 players is the sweet spot (min 3).
5. Poll `/tmp/banterbus-ai/reports/*.md` + server log for completion. Full game ≈ 5-16 min.

Session names: host uses `-s=hostN`, joiners `-s=p1..p5`. NEVER `playwright-cli close-all` / `kill-all` — other agents own their sessions.

## Personas + jev decision layer (agent games)

Give each agent a **persona** (nickname + personality + answer style) so answers are consistent and creative; 6 personas ≈ a real party. For decisions the agent may call jev (below) — in-persona judgment is fine too; the point is varied, non-degenerate play.

Use agent games when you want exploratory QA: weird inputs, timing races, real voting psychology, UX complaints a human wouldn't type. Expect ~10-20 anomalies per game, most of which are agent misreads — always triage against the DB and server log before fixing.

## Scripted smoke runs (drive.js)

Use the deterministic driver when you want speed or regression coverage: one headless browser drives all 6 players with fixed answers/votes (majority vote every round → guaranteed winner), screenshots each screen per round, logs anomalies + per-phase timeline to JSON. Run:
`PLAYWRIGHT_BROWSERS_PATH=/nix/store/...-playwright-browsers BASE=http://localhost:8381 GAME_NO=N PERSONAS=2 MAX_MS=780000 node drive.js` (script in /tmp/banterbus-ai). ~10-13 min, 0 console errors expected on a healthy build. Known benign anomaly: `ready-toggle-noop` when a click lands after the 15s deadline (client toast only, no server error).

## QA specialist agents (parallel, non-player)

Spawn alongside games for coverage a player flow can't reach; give each: the server URL (do NOT restart it), this skill, min 3 players, `PLAYWRIGHT_BROWSERS_PATH`, report path under /tmp/banterbus-ai/reports/, and a no-repo-modification rule:

- **xss-hunter**: injection payloads as nicknames/answers/reactions/room codes; check the `hx-swap-oob="innerHTML:#page"` surface and reaction/toast escaping.
- **mobile-auditor**: 375×667 + 390×844 pass over all screens; overflow + tap-target measurements; validate worst screens with the kimi vision recipe above.
- **a11y-auditor**: axe-core injected per screen, keyboard-only play test, contrast/focus-order findings. Use the pause button to freeze timed screens.

Also cheap and worth running before any commit: `go test -race ./internal/...` (nohup it; check the log for `EXIT:` and grep `DATA RACE`) and `go test -count=1 ./internal/...` — statistical tests can flake on boundaries.

## Player flow (embed in every agent task)

Every command: `cd /home/haseeb/projects/banterbus && nix develop ~/projects/lettucego -c bash -c 'playwright-cli -s=<session> <args>'`

1. open the server URL → snapshot; note connection alerts
2. Nickname textbox → nickname; joiners also fill Room Code + click **Join**; host clicks **Start**
3. Lobby: click Ready (verify READY badge); poll snapshot ~15s until 6 players; host clicks **Start Game**
4. Loop until Winner screen or 15 min:
   - Question: read role modal + question; type short creative answer in persona; Submit; click Ready/confirm button
   - Voting: click most suspicious player's card (Submit Vote); then voting Ready toggle
   - Reveal/Score: observe only, wait 15-20s between snapshots
   - Handles free-form text, multiple-choice radios, most-likely-to player picks
5. Log every anomaly w/ timestamp (console errors via `playwright-cli console error`, error toasts, stale screens, disconnect banners, frozen >90s, ghost players, empty answer slots, vote misroutes, score oddities). Screenshot each: `playwright-cli -s=<session> screenshot --filename=/tmp/banterbus-ai/reports/<player>-<slug>.png`
6. End: close ONLY own session; write `/tmp/banterbus-ai/reports/<player>.md` (screens seen, anomalies, UX suggestions, verdict). Final message: 4-8 terse bullets.

## Known bug landscape (verify against build you run)

Fixed on `fix/scoring-end-game` across games 1-10 (2026-09-22): game ending after 3 free_form rounds; fibber evade scoring (double-count, wrong-round-type votes, per-round attribution); majority fibber catch (was unanimity); fibber rotates each round; zombie state machines; **room_state case mismatch** (`'PLAYING'` vs stored `'Playing'`) that made recovery + nickname guards no-ops; ready toggles not round-scoped; submissions rewriteable after readying; negative countdown timer; hardcoded ws-origin allowlist; modal/toast/voting-card UI bugs; question/voting-screen mismatch; duplicate questions (now excluded per game); most_likely bare fragments; no play-again / winner reload; join error messages; round-label inconsistency; FIBBER badge contrast.

Open (design/tuning, not code bugs): MC Likert options for non-statement questions; ~20 min game length not communicated; "No answer" cards still votable (intentional — fibber could dodge otherwise).

## Jev (optional decision layer)

Key: `/tmp/banterbus-ai/jev.key` (chmod 600, never commit). Helper: `.agents/skills/playing-banterbus/jev-ask.sh '<instructions>' '{"opt":"why"}' [state-json]` → prints {choice, confidence, probabilities}. criteria is a DICT (option → rationale); `state` field is REQUIRED (pass at least {}). Agents call it for answer/vote decisions; fall back to own judgment if it errors and RECORD the failure (that's a finding too).

Also useful outside games: triage (rank QA findings by severity/repro cost), flake classification, and ensemble judging of multiple vision critiques.

## Agent verification (do this every game)

The highest-value agent behaviour is **proving a claim against the DB before filing it**: `PGPASSWORD=postgres psql -h 127.0.0.1 -p 15432 -U postgres -d banterbus` (read-only). A "click did nothing" is only a real bug if the DB row didn't change after a fresh click. Examples: `SELECT is_ready FROM fibbing_it_answers/votes`, `SELECT state, submit_deadline FROM game_state`, `SELECT * FROM fibbing_it_scores`.

Full-page swaps (`hx-swap-oob="innerHTML:#page"`) invalidate Playwright element refs (`Ref eNNNN not found`) ~1-2 s after any broadcast — so agents using `click <ref>` will report false "first-click no-op" bugs. Instruct agents to re-resolve fresh locators (`getByRole` / `run-code`) before retrying, and only trust a no-op after a DB check.

After UI changes, spawn a `designer` agent to screenshot every screen and critique spacing/hierarchy/contrast ("make it look sharper"), then kimi-vision-validate the worst screens.

## Common mistakes

- Spawning joiners before room code exists → they burn 15 min polling
- Bare model ids → silent exit code 1; always provider-qualify
- Agents running from wrong cwd (playwright config dir) → browser launches with wrong config
- Agents forgetting to write the report file before finishing → collection step fails
- Game stuck ≠ server dead: check herdr pane server log first (`herdr pane read <pane-id> --source recent-unwrapped --lines 40`)
- Filing agent-reported bugs without DB/server-log verification → most are misreads
- Editing Go/templ files while a game is live → air restarts and wedges the in-flight game (recovery now self-heals within a minute, but don't do it)
- Trusting a `click <ref>` "no-op" without a DB check → ref staleness from the whole-page swap
- Committing without nix shell → prek hooks fail (`--no-verify` or run inside `nix develop`)