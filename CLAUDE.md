# CLAUDE.md

Guidance for Claude Code when working in this repository.

## Project

`ccgp` translates Anthropic Messages API requests from Claude Code to:

- OpenAI-compatible Chat Completions (`internal/converter`, `internal/server/chat/handlers.go`);
- the ChatGPT Codex Responses API via OAuth (`internal/codex`, `internal/oauth`,
  `internal/server/codexh/codex.go`).

## Layout

| Path | Role |
| --- | --- |
| `cmd/ccgpy` | `ccgpy <profile> …`: runs the sibling `ccgp <profile> --dangerously-skip-permissions …`, nothing else (no profile: `.`) |
| `cmd/ccgp` | CLI: `<profile>` launcher (`.`: choose the profile, or plain `claude`, from a list, `tui/tui.go`) plus `--commands` (one table in `cli/main.go`: dispatch, `--help`, completion; a bare word is always a profile). `main.go` only calls `cli.Main`; the code is in subpackages: `cli` (dispatch, help, completion, serve/status/config), `core` (profiles, providers, login, models, launch), `tune` (peak, speed, connections), `prompt` (`--prompt`), `ops` (doctor, restart, update, logs), `sess` (`--send`), `tui` (the interface and the `.` picker; it is above `cli`, which reaches it through `cli.InteractiveHook` / `cli.LaunchPickedHook` set in `hooks.go`), `common` (shared helpers). Commands: `--serve/--start/--stop/--restart/--status/--logs/--doctor`, `--login/--logout`, `--models/--which`, `--config`, `--profile add/list/rm/set/unset`, `--provider` (list, set/unset base_url and api_key_env), `--connections` (active/total/proxy of everybody, a provider or a profile), `--peak` (peak hours of a provider, pause), `--prompt` (the instructions of Claude Code's prompts a profile drops), `--interactive`/`-i` (Bubble Tea interface that covers every command: `tui/tui.go`, `tui/tui_screens.go`), `--send/--import/--export`, `--update`, `--completion`; `--json` where documented |
| `internal/config` | env + Ktav config (`providers[]`, `profiles[]`), model mapping (`ResolveModel`), surgical config editing (`config/cfgedit`, over the line primitives of `config/cfgtext`: `EditFile`, `AddProfileText`, `RemoveProfileText`, `SetProviderPeakText`, `SetProfileKeyText`/`SetProviderKeyText`, `SetProfileProxyText`/`SetProviderProxyText`) with backup and loader validation; provider peak hours (`config/peak`: windows, zone, `Schedule.At`, `Pauses`: the pause file in creds) |
| `internal/promptedit` | the `prompt_drop` edits of a profile: `Apply` removes named sentences of Claude Code's prompts (the attribution reminder, the subagents' report-file ban) from a Messages body, in the system prompt and the text of user / system messages only, every other byte kept; called once in `server.go` (`dropPrompts`) before the provider handlers; the loader checks the names |
| `internal/creds` | generated secrets: profile URL tokens, API keys, OAuth file paths; `TokenIndex` |
| `internal/ktavfile` | read/write ccgp's own files (logins, URL tokens, mirror manifest) as Ktav, verified to read back; converts and removes the JSON files of earlier versions |
| `internal/home` | where ccgp keeps its files: default config/cache dirs, or one home directory (`--home <dir>`, `--local` = `./.ccgp`, `CCGP_HOME`, a `.ccgp` dir in the current directory) for config, creds, Claude dirs and log; flag parsing shared with `ccgpy` |
| `internal/claudehome` | the isolated Claude Code dir of a profile: `Prepare` (proxy profiles: mirror + seeded `.claude.json`, credentials removed) and `PrepareOwn` (profiles of type `claude`, the real Claude Code: mirror only, no account state, the user's own login kept; also `claude_api`, which gets an API key and optional server in `launchOwn`/`apiEnv`; `config.IsOwnType` tells both); `claudehome/dirlock` (cross-process lock of a profile directory), `claudehome/safefs` (stage-then-publish files, link and junction checks) |
| `internal/securefile` | atomic owner-only writes (Windows DACL / Unix 0600) |
| `internal/oauth` | Codex device-code login, refresh rotation, `Session` |
| `internal/codex` | Messages → Responses request, Responses SSE → Messages events, backend client (large bodies zstd-compressed with a plain fallback, `compress.go`; websocket transport with delta requests (default `CODEX_TRANSPORT=auto`, HTTP fallback)); subpackages `codex/catalog` (the model catalog, picks, Fast tier), `codex/sse` (Responses SSE → Messages events), `codex/ws` (the websocket manager: `wsmanager.go`, side requests, lifetimes), `codex/ws/chain` (delta requests, divergence), `codex/ws/conn` (the connection and handshake) |
| `internal/clientver` | `codex.client_version` upkeep: newest Codex CLI release (GitHub), `Upgrader.Raise` (only raises, lookups at most every 10 min), `RefreshMappings` (managed blocks from the catalog); the server calls it on a backend refusal that asks for a newer client (`codex.NeedsNewerClient`, `server/codexh/tier/clientver.go`), the CLI before `--models` and the login refresh |
| `internal/connpool` | upstream transport: active window of lanes (fewest in flight; `connections.active`, default 7), pools renewed every 10 min at staggered times, old pools drained and capped with the active ones by `connections.total` (default 10; renewal waits, running requests are never cut), next pool warmed up in the background and the lane switches the moment it is open; the warm connection goes to the next request (ties prefer its lane) or is dropped after 20 s (`warm.go`), HTTP/2 health pings (quiet 15 s -> ping, no answer 30 s -> closed), a connect failure is retried on lanes with a working connection for up to 30 s (backoff), a connection broken before the reply at most twice; `Observer.Discard` gives a lane a fresh pool at once (the server calls it when the edge answers a request with an HTML block page) |
| `internal/proxydial` | SOCKS5 and HTTP(S) CONNECT dialers; `Choice` (proxy / none / env) on the request context, cascade `connections.proxy` -> provider `proxy:` -> profile `proxy:` (the nearest level that sets one replaces the ones above whole; `none` = direct) in `Config.ProxyChoice`; default proxy for context-less calls set by `config.Load` |
| `internal/sessions` | `ccgp --send` (aliases `--import`/`--export`): copy session transcripts (`projects/*/*.jsonl` + sidecar dir) and their artifacts (tasks, file versions, plan: `artifacts.go`) between Claude Code config dirs; `--fork` gives a copy ids of its own (`forkids.go`); the failed end of a transcript (turns with only API errors) is left out (`failedtail.go`); `jsonl.StripThinking`; subpackages `sessions/jsonl` (line streams in parallel, thinking stripper, failed-tail finder) and `sessions/forkids` (the ids of a fork: scan, map, derive) |
| `internal/server` | fiber app (`server.go`), `/call/:token/...` auth, per-profile config, hot config reload; peak hours: `POST /v1/messages` in a provider's peak window is refused with a 400 before any upstream call (`peak.go`); subpackages: `shared` (helpers, `OwnString`, auth, rate limit, `Sessions`), `obs` (cache stats, link and trace logging), `rt` (request runtime: active requests, client watch, access log, upstream context, `keepalive.go`: pings of a silent stream), `chat` (Anthropic/OpenAI-compatible handlers and error mapping), `codexh` (Codex handler; `codexh/wsh`: websocket path and retry, `codexh/tier`: Fast tier and client version) |
| `internal/angel` | detached background process, `/health`-based control; the server's run record (`server.run`), crash reports (`crash/`), the stop note (`StopBy`); `angel/proc`: detach, terminate and the Windows job it lives in per OS |

## Invariants

- Every model endpoint is under `/call/:token/`; unknown token → 404. Never log tokens
  (`maskToken`).
- `config.ktav` is written only on the user's command: `ccgp --profile add` / `rm`, `ccgp --connections`, `ccgp --peak`, `ccgp --prompt` and `ccgp --interactive` (surgical edit through
  `cfgedit.EditFile`: validated with the real loader, `config.ktav.bak-<timestamp>` backup), `ccgp --models apply`
  and the refresh after `ccgp --login` (only the marked `ccgp:managed-models` block) and `ccgp --config reset` (default
  template, old file backed up). One exception without a command: `codex.client_version` (`internal/clientver`,
  `config/cfgedit/settings.go`) is seeded with the built-in default on first use and raised (never lowered) by
  `--models apply`, the login refresh and the server when the backend asks for a newer client; the server then also
  refreshes the managed mappings of that provider's profiles. Secrets go through `securefile.WriteFile`.
  Every editor (`EditFile`, `ApplyManaged`, `EnsureManaged`) holds the cross-process lock `.ccgp-config.lock` (`dirlock.LockPath`) for its
  whole read-modify-write cycle, so the server and the CLI never overwrite each other's change; it is not reentrant.
- Rotated OAuth refresh tokens are persisted before use (`Session.refreshLocked`).
- The API key of a `claude_api` profile goes only into the environment of that profile's `claude` process, after the
  parent's endpoint / OAuth / cloud-auth variables and the gateway session's own session-scoped variables
  (compaction window and percent, MCP / Auto-mode servers: one list with what `CompactEnv` / `gatewayDefaults` set) were
  dropped (`core.OwnEnv`; a profile of type `claude` drops every `ANTHROPIC_*`, a `claude_api` one keeps the user's
  other ones); never into the proxy, a log or a listing.
- Codex backend calls happen before streaming starts so upstream HTTP status reaches the client.
- The user's own Claude Code dir is only read, except `ccgp --send ... claude` / `ccgp --export`, which may add or
  extend files under `projects/` (append-only rule in `sessions.syncFile`; diverged data is left alone, unless `--fork` writes it under a new id or
  `--force` renames the old file to `.bak-<time>` first: nothing is ever lost) and bring the artifacts of a copied session in step: `tasks/<id>/`,
  `file-history/<id>/`, `plans/<slug>.md` (`sessions/artifacts.go`; only for a session the destination did not go its own way on; a newer or removed
  file is kept as `.bak-<time>`).
  Credentials, `history.jsonl`, `sessions/` are never copied in either direction.

## Releases and licensing

- Licensed `MIT OR Apache-2.0` (`LICENSE-MIT`, `LICENSE-APACHE`, `NOTICE`); the fork origin
  nielspeter/claude-code-proxy stays credited. Dependencies must be permissive (allowlist in
  `.github/workflows/licenses.yml`).
- A release is a tag `vX.Y.Z` on main; `.github/workflows/release.yml` builds, publishes and
  sets the version via ldflags. Do not tag or bump versions unless the user asks. npm is published only through
  Trusted Publishing, never with a token (no `NPM_TOKEN` secret may exist). Process and setup: `docs/releasing.md`.
- Keep the README's first line (fork notice) and `CHANGELOG.md` `## [Unreleased]` up to date.

## Size limits

At most 1000 lines in a file and 7 code files (`.go`, `.mjs`, `.sh`, `.cmd`, `.ps1`, …, tests included) in a directory;
subdirectories do not count toward their parent. `node scripts/ci/limits.mjs` checks the tracked files, CI runs it. A file or
directory over a limit is split, and in Go a subdirectory is a package of its own: cut along the seams of the code, export
only what crosses a seam, and move a test with the code it tests. Name a test file after what it checks (`parity_test.go`,
`retry_test.go`), never by a number.

## Gotchas

- Ktav comments are `##`; a single `#` is text, and `# key: [` opens a list. Every comment in the default template and
  in test fixtures uses `##`.
- `ccgp --interactive` is a Bubble Tea model (`tui/tui.go`, `tui/tui_screens.go`): test it by sending `tea.KeyMsg`s to
  `Update` and reading `View`, never by starting a program (no terminal in CI). It must only change the config
  through `cfgedit.EditFile` and the same editors the commands use; what a command does besides editing, a screen does
  by running that command (`app.run`, `tui/tui.go`; tests replace it with a recorder).
- **The command line and the interface cover each other, both ways** (`cmd/ccgp/tui/`, the parity test). Adding either side
  means adding the other in the same change: a command (or a verb: `cli.Command.Verbs` in `cli/main.go`) needs a screen
  item, a screen item (`menuItem.id`, required on every item) needs a command, and both go into `features()` in the
  test, with a run that proves they do the same (the same file left behind, or the same command started). What cannot
  be in the interface goes into `cliOnly` with its reason. Help, completion, README, `docs/cli.md` follow.
- Strings from the fiber context (`c.Get`, `c.Params`, `c.Query`, …) alias fasthttp's request buffer, which the next
  request overwrites. Kept anywhere (a variable, a header of an upstream request) they must be copied with
  `shared.OwnString`: the HTTP/2 transport keeps header strings in its HPACK table, and strings that change under it panic the
  whole server (`id (N) <= evictCount (M)`, in a goroutine that cannot be recovered). `header_strings_test.go` (in `internal/server`) checks
  the source for it.
- Windows finds a `ccgp.exe` in the current directory before `PATH`: a stale build in the repo root hides the
  installed one (it is git-ignored; `scripts\deploy.cmd` installs into `%USERPROFILE%\bin`).

## Commands

```sh
go vet ./...
go test ./...
make build
scripts/deploy.sh          # or scripts\deploy.cmd: build, install into $CCGP_BIN (default ~/bin), restart the server
```

## Which tests CI runs

CI tests what a change can affect, not everything (`scripts/ci/affected.mjs`, run by `scripts/ci/tests.sh`): the packages with
changed files plus every package that imports them, from the diff of a push (against the previous head) or of a pull
request (against its base). A change that touches no Go package (docs, npm scripts, other workflows) runs no Go tests.

The whole suite runs in these cases:

- the head commit message of a push holds the marker `[ci full]` (e.g. `git commit -m "release prep [ci full]"`): the
  explicit trigger, use it for the last commit of a sprint and before a release;
- a manual run: Actions tab -> CI -> Run workflow;
- the change touches `go.mod`, `go.sum`, `.github/workflows/ci.yml`, `scripts/ci/`, `.golangci*` or a Go file outside every
  package, or the diff cannot be computed (new branch, force push);
- `release.yml` always tests everything.

A partial run skips the coverage upload. Vet, build, lint and cross-compile jobs run in every case. Runs on main are never
cancelled by a newer push: each push is tested by its own diff.

The installers (`install.sh`, `install.ps1`) are checked against the published release by their own workflow,
`.github/workflows/installers.yml`: when an installer changes, weekly, and by hand; not on every push.
