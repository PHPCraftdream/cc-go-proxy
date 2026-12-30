# Providers

A provider is a backend plus the way ccgp talks to it. A profile ties a name you type (`ccgp <profile>`)
to a provider and to model-mapping rules ([configuration.md](configuration.md)).

| Type | Backend | Protocol | Credentials |
| --- | --- | --- | --- |
| `codex` | ChatGPT Codex, with a ChatGPT subscription | Anthropic Messages → OpenAI Responses API | OAuth, refresh token rotates |
| `codex_api` | OpenAI, OpenRouter, Ollama, any OpenAI-compatible API | Anthropic Messages → Chat Completions | API key |
| `anthropic_compat` | z.ai GLM, any Anthropic-compatible endpoint | Anthropic Messages, forwarded unconverted | API key |
| `claude` | The real Claude Code, no proxy | none: `claude` talks to Anthropic itself | your own login inside Claude Code (`/login`), never read by ccgp |
| `claude_api` | The real Claude Code on the Claude Platform, no proxy | none: `claude` talks to the server itself | an API key of the profile, saved by ccgp (`--login`) or read from `api_key_env`; the server is the official one unless `base_url` says otherwise |

`ccgp --login <provider>` authenticates; every `ccgp <profile>` run also does it when credentials are missing.

Every provider (except `claude` and `claude_api`) can have its own way out to the network: `ccgp --connections proxy http://corp:3128
provider codex` sends all its profiles through that proxy (SOCKS5 or HTTP; `none` = directly), replacing the global one;
a profile's own proxy replaces the provider's ([the cascade](configuration.md#layout)). It can have peak hours as well
([peak hours](peak-hours.md)).

Claude Code asks for token counts all the time (`/v1/messages/count_tokens`). `anthropic_compat` forwards the call to
the endpoint; `codex` and `codex_api` have no counting endpoint, so ccgp answers with a length-based estimate
(about four bytes of request per token).

## `codex` — ChatGPT subscription

```sh
ccgp --login codex            # browser sign-in: prints a link, never opens a browser itself
ccgp --login codex --device   # device code instead, for machines without a browser
```

- **Browser flow** (default) is OAuth with PKCE and a loopback callback on `localhost:1455`.
- **Device flow** works when the account allows device-code sign-in (a ChatGPT workspace setting).
- Tokens are stored in the `creds` directory. The refresh token **rotates**: each refresh is persisted
  before the new access token is used, so a crash cannot lose the chain. Tokens are refreshed five minutes
  before they expire, a rejected one (401) triggers one forced refresh and retry, and a permanently dead
  refresh token (`refresh_token_expired`, `reused`, `invalidated`) asks you to sign in again.
- The session is separate from the Codex CLI's own login, so the two never invalidate each other.
- Requests become Responses API calls to `https://chatgpt.com/backend-api/codex/responses`: text, images,
  tools, tool results and reasoning. The reasoning `encrypted_content` travels in the thinking block's
  signature (prefix `ccgp1:`), so reasoning survives across turns.
- Claude Code's WebSearch works: it asks for Anthropic's `web_search_*` server tool, and ccgp hands that to the
  backend's own `web_search` (with the allowed and blocked domains of the call), then turns the backend's
  searches and the sources it cites back into `server_tool_use` and `web_search_tool_result` blocks (each search
  gets the cited pages it looked at). The backend keeps to the allowed and blocked domains in its searches (a
  blocked site's pages are not among the results, an allowed one's subdomains are); that it also refuses to open a blocked
  page when the model names its address is not checked. The log
  shows `web search [profile] model: the backend ran N search(es)`. Other server tools (`bash_*`, `text_editor_*`, ...)
  have no counterpart and are left out of the request; the log names each one once
  (`tool left out [profile] model: "bash_20250124" has no counterpart on the Codex backend`).

### Model mapping for Codex

`ccgp --models` reads your account's model catalog (`…/codex/models`) and maps Claude's tiers to the newest releases:

| Claude tier | Codex model |
| --- | --- |
| Fable | newest `astra` |
| Opus | newest `sol` |
| Sonnet | newest `terra` (newest `luna` while the catalog has no `terra`) |
| Haiku | newest `luna` |
| anything else | the Sonnet model (the final `match: *` rule) |

`ccgp --models apply [profile]` writes it into the profile's managed block, and every fresh
`ccgp --login codex` does too. `ccgp --models -v` shows every catalog field.

The catalog has two numbers: `context_window` is only the default of Codex clients and
`max_context_window` is the largest input the backend takes. For the GPT-6 generation and newer, ccgp
writes `max_context_window` or, when that is lower, OpenAI's documented input limit of 922000 (a 1,050,000 window
less 128,000 for output; the catalog's 872000 is conservative); for earlier releases such as `gpt-5.6-terra`, the
default (272000).
A model with no window at all is written as 272000 and noted.

> **Terms.** This path uses the private ChatGPT Codex backend that OpenAI's own clients use. Using a
> ChatGPT subscription through a third-party client is subject to OpenAI's terms and may stop working
> or be restricted at any time. That decision is yours.

## Several accounts

`ccgp --profile add codex2 --like codex` creates a second `codex`-type provider (its own login, `oauth-codex2.ktav`)
and a profile named `codex2`; `ccgp codex2` signs in on first start. Use this for separate personal and work
accounts. Pooling accounts to get around subscription limits is against OpenAI's terms.

The browser sign-in link opens in a browser where another account may already be signed in: use a private window
or another browser profile, or `ccgp --login codex2 --device`. Any provider type can be cloned with `--like`
(not only `codex`). Details: [configuration.md](configuration.md#creating-and-removing-profiles).

## `codex_api` — API key

Any OpenAI-compatible Chat Completions endpoint. `base_url` defaults to OpenAI; OpenRouter and
Ollama work by changing it. The key is asked for on first use and stored owner-only in `creds`, or read
from the environment variable named by `api_key_env`. Check the model names and `context_window`
values in the profile against your account: ccgp cannot know them for an arbitrary endpoint.

## `anthropic_compat` — z.ai (GLM)

```sh
ccgp --login zai     # asks for your z.ai API key once (hidden input), saves it owner-only
ccgp zai           # Claude Code through z.ai; extra arguments go to claude
```

Requests go to `https://api.z.ai/api/anthropic` unconverted: only the model is mapped and the model identity
in the system prompt is corrected. `ccgp --models apply zai` (also run when the key is saved) writes the
built-in preset:

<!-- ccgp:preset:zai begin -->
| Claude tier | z.ai model | Context |
| --- | --- | --- |
| Fable | `glm-5.4` | 1M |
| Opus, Sonnet, Haiku, anything else | `glm-5.3-flash` | 1M |

z.ai has three effort levels, so Claude Code's five are converted by the provider's `effort_map`:
`low` → `low`, `medium` → `high`, `high` / `xhigh` / `max` → `max`.
<!-- ccgp:preset:zai end -->

Claude Code's WebSearch needs no help here: the `web_search_*` server tool goes to z.ai unconverted, and z.ai
answers it with `server_tool_use` and `web_search_tool_result` blocks itself (checked with a request without streaming).

Any `anthropic_compat` provider can set its own `effort_map`.
`count_tokens` is forwarded; if an endpoint lacks it, a length estimate keeps Claude Code working.

If your z.ai plan counts usage higher at some hours, tell ccgp and it refuses z.ai requests then, with a notice in the
chat: `ccgp --peak zai set mon-fri 14:00-18:00` and `ccgp --peak zai tz Asia/Shanghai` (the hours and their zone are
whatever your plan states; ccgp does not know them). Any provider can have peak hours; see
[peak hours](peak-hours.md).

Endpoint and model data: [docs.z.ai](https://docs.z.ai/devpack/tool/claude).

## `claude` — the real Claude Code

Not a backend: a profile of this type does not use the proxy. It is for keeping several separate Claude Code
setups (say a personal and a work Anthropic account) next to your Codex and z.ai profiles.

```sh
ccgp --profile add work --type claude       # provider and profile "work"
ccgp --profile add personal --type claude
ccgp work                                   # first run: Claude Code's own sign-in (/login) inside the profile
ccgp personal -c                            # another account, another history, another settings copy
ccgp --profile list                         # LOGIN: "signed in inside Claude Code" once /login was done
```

`ccgp work` runs `claude` with `CLAUDE_CONFIG_DIR=<home>/claude/work`, created clean: only `CLAUDE.md`, settings
(without credential entries), agents, commands, skills, output styles and plugins are mirrored from your own Claude Code;
no `.claude.json`, account id, `userID`, MCP settings, sessions or history are copied, and the parent's
`ANTHROPIC_*` / OAuth / Bedrock / Vertex variables are dropped. The sign-in is yours, made inside Claude Code; ccgp never
reads or stores it. The profile has no URL token, no model rules and no `--login` / `--models` / `--which` /
proxy settings. To bring a conversation in on purpose use [`ccgp --import work`](sessions.md). Details and the exact
rules: [configuration](configuration.md#profiles-of-the-real-claude-code---type-claude),
[security](security.md#profiles-of-the-real-claude-code).

## `claude_api` — the real Claude Code on the Claude Platform

The same idea as `claude`, with an API key instead of a subscription login: a profile that does not use the proxy and
has a Claude Code directory of its own, so it runs next to your subscription profiles, Codex and z.ai without touching
them. Make one per key (per Platform organisation or project, say) and the usage is counted apart.

```sh
ccgp --profile add api --type claude_api                       # the official server, https://api.anthropic.com
ccgp --profile add gw  --type claude_api --base-url https://llm-gateway.example.com   # another server
ccgp --login api                                               # asks for the key (hidden input), saves it owner-only
ccgp api                                                       # the first start asks for the key too, when none is saved
ccgp --provider set api base_url https://llm-gateway.example.com   # change the server later (unset: the official one)
ccgp --provider set api api_key_env MY_ANTHROPIC_KEY           # or read the key from an environment variable
```

`ccgp api` runs `claude` with `CLAUDE_CONFIG_DIR=<home>/claude/api`, created and mirrored exactly as for `claude`, and with
two variables of its own: `ANTHROPIC_API_KEY` (the profile's key) and, only when the provider has a `base_url`,
`ANTHROPIC_BASE_URL`. Everything else that selects an endpoint or a credential in the parent's environment
(`ANTHROPIC_AUTH_TOKEN`, `CLAUDE_CODE_OAUTH_TOKEN`, Bedrock, Vertex, Foundry, and the parent's own `ANTHROPIC_API_KEY` /
`ANTHROPIC_BASE_URL`) is dropped, so one profile never sees another's key; so are the session variables a ccgp gateway
session sets (compaction window and percent, claude.ai connectors, Auto-mode server), which would misguide the real
Claude Code. Your other `ANTHROPIC_*` settings (custom headers, model pins) stay. Without a `base_url` Claude Code uses its own
default, the official server. The key is in `claude`'s environment, as with any `ANTHROPIC_API_KEY` set by hand.

The profile takes no `models`, `default_model`, `context_window`, `compact_percent`, `prompt_drop`, `proxy`, `effort_map` or peak
hours (the config loader rejects them): Claude Code talks to the server itself, so the model names are Anthropic's own.
Claude Code may ask once, at the first start, whether to use the key it found in the environment. `ccgp --profile rm api`
leaves the key behind unless `--purge` is given. Details: [configuration](configuration.md#profiles-with-an-api-key---type-claude_api).

## The model identity

Claude Code writes "You are powered by the model named …" into its prompt. ccgp replaces that sentence (and
the knowledge-cutoff line) with the real backend model, in the system prompt and in system-role or user
context messages, but never in tool results. The request log shows the mapping as `requested -> backend`.
