# Zerg Swarm

**A self-hosted local LLM cluster** — turn a few ordinary machines (Apple Silicon Macs, NVIDIA boxes) into one "swarm": load models on demand, pick the machine by VRAM and load, expose a single OpenAI-compatible endpoint, and get autonomous task execution plus a chat workbench out of the box.

> **English** | [中文](README.zh-CN.md)
>
> *Source of truth: the Chinese original ([README.zh-CN.md](README.zh-CN.md)). If the two disagree, the Chinese text prevails.*
> *Derived translation — 派生自 zh-CN（真源在 zh 侧）。*

> Design principle: **there are no weak models, only incomplete systems.**
> When a model fails a task, drifts off format, or breaks a tool call, we blame the **system** first
> (prompt design, parsing layer, guardrails, feedback protocol) — never the model.
> This principle shapes much of the project (the Format Feedback Protocol is a design doc, kept in the private tree and not shipped with the public one).

---

## What it solves

- **Many local models, not enough VRAM**: one machine cannot hold them all → Zerg **loads models on demand** onto whichever machine has room, and unloads them when idle.
- **Too many engines to unify**: llama.cpp / ds4-server / vLLM / any OpenAI-compatible engine → Zerg exposes them behind **one endpoint**.
- **Local models "not obeying"**: malformed tool calls, empty arguments, retry loops → handled at the system layer with format feedback and guardrails, instead of swapping in a bigger model.
- **You want your own AI workbench**: chat, tasks, tools, memory, logs, cluster status → one desktop UI plus an HTTP API.

## Architecture (four parts)

```
                    ┌───────────────────────────────┐
                    │  zerg-ui (Rust/egui desktop)  │
                    │  chat · tasks · cluster · tools · logs │
                    └───────────────┬───────────────┘
                                    │ HTTP + X-Auth-Token
                    ┌───────────────▼───────────────┐
                    │  controller zerg-core (Go, :8580) │
                    │  scheduling / chat / tools / memory / gateway │
                    └───────┬───────────────┬───────┘
      OpenAI-compatible     │               │  task dispatch + heartbeat
      entry (:8082 gateway) │               │
                    ┌───────▼──────┐  ┌─────▼─────────────────────┐
                    │ clients /    │  │ agent zerg-agent (Go, :8100) │
                    │ external tools │  │ load on demand · self-heal · circuit breaker │
                    └──────────────┘  └─────┬─────────────────────┘
                                            │ spawn / unload
                                  ┌─────────▼─────────┐
                                  │ llama-server /    │
                                  │ ds4-server / etc. │
                                  └───────────────────┘
```

| Component | Directory | Language | Role |
|---|---|---|---|
| Controller | `core/` | Go | Scheduling (pick machine by VRAM/load), chat and tool loop, memory, gateway (OpenAI-compatible `:8082`) |
| Agent | `agent/` | Go | Runs on every worker machine: load/unload models on demand, self-heal, 5-second heartbeat |
| Desktop UI | `ui/` | Rust + egui | Chat, tasks, cluster status, tool catalog, docs, logs |
| Menu bar app | `app/` | Swift | macOS read-only status panel (**optional**, not part of the core logic) |

## Features

- **Cluster scheduling**: the model registry declares the candidate machines for the same model; the runtime scores them by VRAM and load.
- **Load on demand**: models unload when unused; each machine is **single-slot** (one model at a time, with a machine-wide sweep on conflict).
- **Multiple engines**: any OpenAI-compatible backend can be plugged in; nothing is bound to a single engine.
- **Autonomous tasks**: hand it a natural-language task → agent loop (tool calls + feedback + retries + circuit breaker) → a report.
- **Tool system**: file read/write/edit, shell (with a deletion-scope gate), search, screenshot OCR, media processing, knowledge base, subtask decomposition … 135 registered tools.
- **Memory**: two scopes (global + per agent) with budgets, compression, and recall pointers (see 记忆体系 — a design doc, kept private and not shipped publicly).
- **Desktop workbench**: streaming chat, Markdown rendering, task panel, cluster/model status, logs, document browsing.
- **Command line**: the routine actions each have a single command — hot-reload the config (`zerg config reload`, effective immediately, no controller restart); register a model in the registry (`zerg model add`); a read-only projection of the egg face (`zerg egg ls` / `zerg egg show`, the egg × device matrix with host / model / state).

## Quick start

**Install from source, one command.** `scripts/svc/setup-zerg.sh` bootstraps a new machine end to end:
fetch the public mirror → verify the Go toolchain against the version pinned in `core/go.mod`
→ build for the role → install atomically (`bin/*.prev` kept for rollback) → register and
restart the service → check the **running process's self-reported commit** against the installed
artifact. It refuses rather than guesses: a too-old toolchain, a dirty checkout or a UI build
requested off macOS all stop it with a plain explanation.

```bash
git clone https://github.com/Mr2109/zerg-swarm.git && cd zerg-swarm

bash scripts/svc/setup-zerg.sh                 # controller (macOS): core + agent (+ ui)
bash scripts/svc/setup-zerg.sh --role node     # cluster node (Linux): core + agentd
bash scripts/svc/setup-zerg.sh --dry-run       # print the plan, touch nothing
```

Then configure the shared token and the model registry (the controller is already supervised by
launchd on macOS; a node gets a systemd unit for `zerg-agentd`):

```bash
cp .env.example .env
printf '%s\n' "$(openssl rand -hex 32)" > .env.tmp && sed -i '' "s/^ZERG_AUTH_TOKEN=.*/ZERG_AUTH_TOKEN=$(cat .env.tmp)/" .env && rm .env.tmp
set -a; . ./.env; set +a
cp gateway/fleet.example.yaml gateway/fleet.yaml   # edit for your machines/weights
```

Updates are source-based too — the client fetches the repository, builds on that machine and
hands the artifacts to the six-phase swap kernel:

```bash
zerg-core update           # no-op if current: prints "no update needed" and exits 2
zerg-core update --check   # ask first (6-hour cache, no side effects)
```

## How this repository is published

This repository is a **filtered mirror** of a private authoritative repository. It is an ordinary
git repository with real history, mapped **commit for commit**: every commit here corresponds
one-to-one with a commit in the private repository, and each carries a `GitOrigin-RevId:` trailer
recording the original commit id. Author names, dates and commit messages are preserved; the
private surface and private naming are replaced during mirroring (private paths, internal
hostnames, credentials — if any commit's tree fails the leak scan, the whole batch is aborted and
not a byte is pushed). So `git log`, `git blame`, `git diff` and `git bisect` all work here, but a
commit's short SHA will differ from its private counterpart: cross-reference through the trailer.

Details (adding an agent, wiring models, installing the desktop UI) are in [docs/QUICKSTART.en.md](docs/QUICKSTART.en.md).
The full configuration reference is [docs/CONFIGURATION.en.md](docs/CONFIGURATION.en.md).

## Requirements

| Component | Requirement |
|---|---|
| Controller / agent | Go, version **pinned by `core/go.mod`** (to build). No runtime dependencies (SQLite via a pure-Go driver) |
| Desktop UI | Rust stable (to build); runs on macOS 14+ / Linux |
| Model backend | [llama.cpp](https://github.com/ggml-org/llama.cpp) `llama-server` (recommended) or any OpenAI-compatible engine |
| Web search (optional) | Your own [searxng](https://github.com/searxng/searxng) (AGPL, **not distributed with this repo**) |
| Command-output compression (optional) | [rtk](https://github.com/rtk-ai/rtk) (Apache-2.0) — **degrades gracefully if missing**, or disable with `ZERG_RTK=0` |

## Documentation

| Document | Contents |
|---|---|
| [docs/QUICKSTART.en.md](docs/QUICKSTART.en.md) | From zero to running: single machine → add an agent → wire models → desktop UI |
| [docs/ARCHITECTURE.en.md](docs/ARCHITECTURE.en.md) | Component responsibilities, data flow, single-slot mechanism, task execution chain |
| [docs/CONFIGURATION.en.md](docs/CONFIGURATION.en.md) | Ports, environment variables, state directories, registry fields |
| [docs/MODELS.en.md](docs/MODELS.en.md) | Model onboarding, adapter mechanism, context, chat templates |
| [docs/TOOLS.en.md](docs/TOOLS.en.md) | Tool catalog (grouped by purpose) |
| [docs/FAQ.en.md](docs/FAQ.en.md) | Common questions and troubleshooting |
| [docs/design/](docs/design/) | Design notes: Format Feedback Protocol (FFP), memory system, tool-upgrade spec (Chinese) |

Every document also exists in Chinese (`docs/*.zh-CN.md`), and the Chinese version is the authoritative one.

## License and contributing

- **Apache-2.0** (see [LICENSE](LICENSE)); third-party components are listed in [THIRD_PARTY_LICENSES.md](THIRD_PARTY_LICENSES.md).
- Contributions use **DCO**: `git commit -s`, see [CONTRIBUTING.md](CONTRIBUTING.md).
- Security policy and "notes for deployers" are in [SECURITY.md](SECURITY.md).

> Copyright line: `Copyright 2026 The Zerg Swarm Authors`. Apache-2.0 grants **no trademark rights** — the names "虫族 / Zerg Swarm" are not covered by the license.

---

## Highlights

- **The publish pipeline is now in the CLI**: `zerg publish preflight <artifact-dir>` (read-only preflight) and `zerg publish run` (builds the public mirror tree under the local artifact dir; three-state confirmation, **no network, no push**).
- **Three machine kinds**: `ai` (AI-dedicated box) → `mini` (small box) → `work` (workstation). Selection follows a capability hard gate and an overflow order; the workstation is used last and can be preempted.
- **Session affinity now has keys**: a session prefers to land back on the same machine (explicit request header → session id in the body → an implicit key derived from the model and the normalized system prompt), so one session no longer gets split across two machines.
- The command surface is now **346 commands**: 223 open + 123 dangerous ones (explicit confirmation required).
- **Gates are driven from the CLI**: gates are no longer started by running `scripts/gates/*.py|sh` directly — every one is reachable as `zerg gate check <gate-name>`, which resolves the name to its real artifact and passes the exit code and output through verbatim; an unknown name is refused with the list of valid ones.
- **The script surface keeps moving to Go**: command and gate bodies migrate into Go piece by piece; only **73** `.py`/`.sh` files remain on the roster, each registered as a **retirement exception** (reason categories: `ecosystem-bound` / `OS glue` / `vendored` / `hard-wired` / `self-hosting` / `not-yet-Go`).
- **The installer is still that one command**: `bash scripts/svc/setup-zerg.sh` is not retired and stays in service (an "OS glue" exception — its core is platform-native service registration); one command bootstraps a new machine end to end.
- **The version is declared once and held in four places**: the version value comes from `core/internal/version/version.go` and is kept identical across `ui/Cargo.toml`, `wall/Cargo.toml` and `VERSION`, checked by a gate against drift.
