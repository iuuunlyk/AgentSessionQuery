# AgentsSessionQuery (`asq`)

[![Release](https://img.shields.io/github/v/release/iuuunlyk/AgentSessionQuery?style=flat-square)](https://github.com/iuuunlyk/AgentSessionQuery/releases)
[![CI](https://img.shields.io/github/actions/workflow/status/iuuunlyk/AgentSessionQuery/ci.yml?branch=master&style=flat-square&label=CI)](https://github.com/iuuunlyk/AgentSessionQuery/actions/workflows/ci.yml)
[![Downloads](https://img.shields.io/github/downloads/iuuunlyk/AgentSessionQuery/total?style=flat-square)](https://github.com/iuuunlyk/AgentSessionQuery/releases)
[![Platform](https://img.shields.io/badge/platform-Windows-0078D4?style=flat-square)](#platform-scope)
[![License](https://img.shields.io/github/license/iuuunlyk/AgentSessionQuery?style=flat-square)](LICENSE)

[简体中文](README.md) | **English**

**AgentsSessionQuery (`asq`)** is a **single-binary, strictly read-only, sub-second** CLI tool for **Windows** (current version: `v2.7.0`). Compiled in pure Go (`CGO_ENABLED=0`) into a standalone `asq.exe`, it requires no PowerShell 7, Python, or Node.js runtime.

With a single command, you can list, search, inspect, and aggregate local session history, 6-bucket token usage, and credit details across **OpenAI Codex**, **Claude Code**, **Google Gemini CLI**, **Kimi Code / Kimi Desktop**, **Antigravity** (CLI, desktop client `app.agy`, T3 Code, Orca, Mira, and Kettu), **WorkBuddy**, **CodeBuddy**, **T3 Code**, **Orca**, **Mira**, and **Kettu**.

---

## Screenshots (Sanitized Demo)

`asq all -g -n 10` — Unified cross-client session table with 3-tier host category ANSI 16 semantic colors:

![asq all -g -n 10 overview](docs/assets/01-asq-list-overview.png)

<details>
<summary>More examples: <code>asq claude -g -n 1 -c</code> (ResumeCommand &amp; 6-bucket tree) and <code>asq -s &lt;orca_session_id&gt; -g</code> (Orca cross-engine chain)</summary>

**1. Single-session detail, 6-bucket token tree &amp; `ResumeCommand` (`asq claude -g -n 1 -c`)**

![asq -c resume detail](docs/assets/03-asq-resume-detail.png)

**2. Orca cross-engine switching timeline &amp; segment summary (`asq -s 6c8a4f20 -g`)**

![asq Orca cross-engine chain](docs/assets/02-asq-orca-chain.png)

</details>

---

## Key Features

- **Single Binary, Zero Runtime Dependencies**: Pure Go static binary (`asq.exe`) with an embedded pure-Go SQLite driver (`modernc.org/sqlite`). Drop it into your `PATH` on any Windows machine and run immediately.
- **Sub-Second Incremental Indexing**: After the first scan, parsed metadata is cached in `~/.asq/cache.db` keyed by `(file_path, mtime, size)`. Subsequent queries only re-parse changed or active files.
- **Strictly Read-Only Against Source Data**: Never modifies any AI client directory, JSONL log, or SQLite database (all SQLite connections use `?mode=ro`). Derived cache lives solely in `~/.asq/cache.db` and can be rebuilt (`asq cache rebuild`) or deleted at any time.
- **Unified `<entry>.<harness>` Naming (28 Concrete Sources)**:
  - Terminal CLIs `sh.*` (`sh.codex` / `sh.claude` / `sh.codebuddy` / `sh.agy` / `sh.kimi` / `sh.gemini`), official desktop clients `app.*` (`app.workbuddy` / `app.agy` / `app.kimiwork`), and workspace hosts `t3.*` / `orca.*` / `mira.*` / `kettu.*`.
  - CLI input accepts dots (`orca.agy`), slashes (`orca/agy`), orthogonal filters (`-host` / `-ai`), and legacy aliases (`or-*` / `mr-*` / `t3-*` / `kt-*` / `kimi-desktop` / `agy-desktop` / `-host cli` / `-host desktop`).
  - Read-only correlation with `~/.t3/userdata/statev2.sqlite`, `%APPDATA%\orca\agent-session-domain.db` (including `journal_*` history tables), `~/.mirasim/sessions/`, and `%APPDATA%\Kettu\state\sessions.json` (+ `running-sessions.json`) resolves workspace ownership, UI titles, and takeover provenance (`AdoptedFrom`).
  - **Cross-Engine Logical-Chain Tracing**: Pass an `orca_session_id` to `asq -s <orca_session_id> -g` for Orca switching/rewind chains, or a `kettu_session_id` to `asq -s <kettu_session_id> -g` for Kettu-linked native segments (both support `-AsJson`; pure imported copies are never double-counted).
- **Accurate & Consistent Token Accounting**:
  - 6-bucket identity: `Tokens = InputTokens + OutputTokens + CacheReadTokens + CacheWriteTokens + ReasoningTokens`.
  - Codex follows the `tokscale` stateful-delta algorithm; Claude Code deduplicates `(message.id, requestId)` with MAX merge; WorkBuddy supports dual credits (`Credits` and `ACredits`), soft-deleted sessions, and `agent-*` subagents.
- **Terminal & Script Friendly**:
  - Custom Unicode terminal display width engine (handling CJK wide chars, emoji sequences, and keycaps) with bidirectional `Title` / `WorkspacePath` column width balancing and a 200-row screen cap.
  - `clig.dev` & `NO_COLOR`-compliant ANSI 16 semantic coloring (`Source` distinguishes workspace hosts `orca.*`/`mira.*`/`t3.*`/`kettu.*` in bright blue, terminal `sh.*` in cyan, and desktop `app.*` in amber; automatically degrades to plain text when piped or when `NO_COLOR` is set).
  - Compact, unbounded `-AsJson` contract for scripting and automation pipelines.

---

## How `asq.exe` Works

```mermaid
flowchart LR
    U["Terminal<br/>asq <source> [options]"] --> CLI["CLI Parser & Validation<br/>(cmd/asq + internal/cli)"]
    CLI --> ADP["Concurrent Read-Only Adapters<br/>(internal/adapter/*)"]
    ADP -->|Read-only scan| SRC["Local Client Directories<br/>~/.codex · ~/.claude · ~/.workbuddy · ~/.codebuddy<br/>~/.kimi-code · %APPDATA%/kimi-desktop · ~/.gemini · ~/.t3/userdata · %APPDATA%/orca · ~/.mirasim · %APPDATA%/Kettu/state"]
    ADP <-->|"(path, mtime, size) fingerprint"| CACHE[("Derived Incremental Cache<br/>~/.asq/cache.db (SQLite WAL)")]
    ADP --> Q["Unified Query Engine FilterAndSort<br/>(internal/index)"]
    Q --> OUT["Output Renderer<br/>Table / -c -s Detail / -AsJson"]
```

1. **Strictly Read-Only Single-Pass Streaming**: Each adapter streams JSONL logs in a single pass with no 64KB line limit, gracefully skipping half-written or malformed lines in active sessions. Source SQLite databases (WorkBuddy, Antigravity, T3 Code, Orca, Kimi Desktop) are always opened with `?mode=ro&_pragma=busy_timeout(5000)`.
2. **Derived Incremental Cache (`~/.asq/cache.db`)**:
   - Unchanged files hit the SQLite WAL cache directly via `(file_path, mtime, size)`; only newly created or growing active files are re-parsed; deleted files are pruned automatically.
   - Live UI title mappings (from `statev2.sqlite`, `workbuddy.db`, `session_index.jsonl`, etc.) are queried directly on every run so session renames appear immediately.
   - Use `-NoCache` / `--no-cache` to bypass the cache, `asq cache status` to inspect cache statistics, or `asq cache rebuild` to rebuild from scratch.
3. **Unified Query & Render Pipeline**: All adapters normalize sessions into a unified `Session` model and run through `FilterAndSort` for `-s` lookup, workspace filtering (current directory by default, `-r` recursive, `-g` global), `-q` / `-t` fuzzy matching, `-d` time windows, `--main-only` subagent filtering, and `-o` sorting.

---

## Supported Sources & Command Entrypoints

| Command | Query Scope | `Source` Output | Local Data Paths (Read-Only) |
| --- | --- | --- | --- |
| `asq codex` | All Codex sessions (terminal + T3 + Orca + Mira + Kettu) | `sh.codex` / `t3.codex` / `orca.codex` / `mira.codex` / `kettu.codex` | `~/.codex/sessions/**/*.jsonl` + `session_index.jsonl` |
| `asq claude` | All Claude Code sessions (terminal + T3 + Orca + Mira + Kettu) | `sh.claude` / `t3.claude` / `orca.claude` / `mira.claude` / `kettu.claude` | `~/.claude/projects/**/*.jsonl` |
| `asq workbuddy` / `asq app.workbuddy` | WorkBuddy desktop sessions & subagents | `app.workbuddy` | `~/.workbuddy/workbuddy.db` + `projects/**/*.jsonl` |
| `asq codebuddy` | All CodeBuddy sessions (terminal + T3 + Orca + Kettu) | `sh.codebuddy` / `t3.codebuddy` / `orca.codebuddy` / `kettu.codebuddy` | `~/.codebuddy/projects/**/*.jsonl` |
| `asq agy` / `asq antigravity` | All Antigravity sessions (CLI + desktop + T3 + Orca + Mira + Kettu) | `sh.agy` / `app.agy` / `t3.agy` / `orca.agy` / `mira.agy` / `kettu.agy` | `~/.gemini/antigravity-cli` + `~/.gemini/antigravity` + `%APPDATA%\orca\agy-sessions\*` + `~/.t3/userdata/providers/antigravity/*/antigravity-acp` |
| `asq app.agy` | Antigravity desktop client only (`agy-desktop` / `agy-app`) | `app.agy` | `~/.gemini/antigravity` (filters mirrored CLI summaries) |
| `asq kimi` | All Kimi sessions (CLI + desktop + T3 + Orca + Mira + Kettu) | `sh.kimi` / `app.kimiwork` / `t3.kimi` / `orca.kimi` / `mira.kimi` / `kettu.kimi` | `~/.kimi-code` + `%APPDATA%\kimi-desktop\daimon-share\daimon` |
| `asq app.kimiwork` | Kimi Desktop client only (`kimi-desktop` / `km-desk`) | `app.kimiwork` | `%APPDATA%\kimi-desktop\daimon-share\daimon` + `hosted-logical\conversations.sqlite` |
| `asq gemini` / `asq sh.gemini` | Google Gemini CLI sessions | `sh.gemini` | `~/.gemini/tmp/*/chats/session-*.json` |
| `asq sh` / `asq cli` | All terminal CLI sessions (`-host sh`) | `sh.codex` / `sh.claude` / `sh.codebuddy` / `sh.agy` / `sh.kimi` / `sh.gemini` | Native CLI directories |
| `asq app` / `asq desktop` | All official desktop sessions (`-host app`) | `app.workbuddy` / `app.agy` / `app.kimiwork` | Official desktop directories |
| `asq t3` | All T3 Code sessions | `t3.claude` / `t3.codex` / `t3.codebuddy` / `t3.agy` / `t3.kimi` | `~/.t3/userdata/statev2.sqlite` + provider directories |
| `asq orca` / `asq or` | All Orca sessions (including switched engine segments) | `orca.claude` / `orca.codex` / `orca.codebuddy` / `orca.agy` / `orca.kimi` | `%APPDATA%\orca\agent-session-domain.db` + source directories |
| `asq mira` / `asq mr` | All Mira managed sessions | `mira.claude` / `mira.codex` / `mira.agy` / `mira.kimi` | `~/.mirasim/sessions/` + source directories |
| `asq kettu` / `asq kt` | Kettu-linked native sessions only | `kettu.claude` / `kettu.codex` / `kettu.codebuddy` / `kettu.agy` / `kettu.kimi` | `%APPDATA%\Kettu\state\sessions.json` + `running-sessions.json` + source directories |
| `asq <entry>.<harness>` | Exact source filter (also accepts `<entry>/<harness>` and `kt-*` / `or-*` aliases) | Matching `<entry>.<harness>` | Corresponding source directory |
| `asq all` | Cross-client unified query across all installed sources | All canonical sources | Concurrent scan across installed sources |

> Note: You can omit `all` whenever any `-option` is passed (for example: `asq -g`, `asq -host sh -g`, `asq -host kettu -g`, `asq -ai claude,codex -g`). `-AsJson` exposes both `Engine` and `Host` (`sh` / `app` / `t3` / `orca` / `mira` / `kettu`) fields across all sources.
>
> **Kettu attribution**: Reads Kettu sessions that the user actually started or continued in Kettu — Kettu-created native sessions, materialized `replica` continuations with a real `acpSessionId`, and `native` attachments that either have a user turn in Kettu (`userTurnAt` non-empty) or are currently running. Passive bulk-imported `native` links (`userTurnAt` empty and not running) never override their original `Source` (they stay `orca.*` / `mira.*` / `sh.*`), and `threads.db` is never read. Unmaterialized replicas never create rows or duplicate tokens. When Kettu wins arbitration (`running` first, then newest activity), `Source` is `kettu.<engine>`, `Title` is the Kettu sidebar title, and `WorkspacePath` is Kettu's `projectPath` (while `ResumeCommand` keeps the native directory). `KettuSessionId` is exposed in detail/JSON and `-q`, and `-s <kettu_session_id>` renders the Kettu logical-chain summary.

### Zero-Dictionary Source Matrix (`<entry>.<harness>`)

| Harness (`Engine`) | Terminal (`sh`) | Desktop (`app`) | T3 Code (`t3`) | Orca (`orca`) | Mira (`mira`) | Kettu (`kettu`) |
| --- | --- | --- | --- | --- | --- | --- |
| `claude` | `sh.claude` | — | `t3.claude` | `orca.claude` | `mira.claude` | `kettu.claude` |
| `codex` | `sh.codex` | — | `t3.codex` | `orca.codex` | `mira.codex` | `kettu.codex` |
| `codebuddy` | `sh.codebuddy` | — | `t3.codebuddy` | `orca.codebuddy` | — | `kettu.codebuddy` |
| `agy` | `sh.agy` | `app.agy` | `t3.agy` | `orca.agy` | `mira.agy` | `kettu.agy` |
| `kimi` | `sh.kimi` | `app.kimiwork` | `t3.kimi` | `orca.kimi` | `mira.kimi` | `kettu.kimi` |
| `gemini` | `sh.gemini` | — | — | — | — | — |
| `workbuddy` | — | `app.workbuddy` | — | — | — | — |

---

## Installation

**Option 1: Install via Scoop (Recommended, adds `asq` to `PATH` automatically)**

```powershell
scoop bucket add iuuunlyk https://github.com/iuuunlyk/scoop-bucket
scoop install asq
```

**Option 2: Manual Single-Binary Download**

1. Download `asq.exe` (and optionally verify `asq.exe.sha256`) from [GitHub Releases](https://github.com/iuuunlyk/AgentSessionQuery/releases), or build from source (`go build ./cmd/asq`).
2. Place `asq.exe` into a directory on your Windows `PATH` (for example `$HOME\bin`).
3. Verify in a new terminal:

```powershell
asq -v                 # Expected: asq v2.7.0
asq all -g -n 10
```

> Note: The initial WinGet manifest for `iuuunlyk.asq` has been submitted to `microsoft/winget-pkgs`. Once merged by Microsoft, `winget install iuuunlyk.asq` will also be available.

---

## Common Options & Examples

### General Options

| Flag / Alias | Description |
| --- | --- |
| `-host <entry>` | Orthogonal filter by host/entrypoint (case-insensitive, comma-separated): `sh` (`cli`) / `app` (`desktop`) / `t3` / `orca` (`or`) / `mira` (`mr`) / `kettu` (`kt`) |
| `-ai <harness>` | Orthogonal filter by AI harness (`-engine` / `-agent`, comma-separated): `codex` / `claude` / `workbuddy` / `codebuddy` / `agy` / `kimi` / `gemini` |
| `-n`, `-Limit <N>` | Maximum rows to return (default `20`; screen cap `200`; unlimited with `-AsJson`) |
| `-g`, `-Global` | Query globally without filtering by current working directory |
| `-r`, `-IncludeSubdirectories` | Match current working directory and subdirectories |
| `-WorkspacePath <path>` | Filter by a specific workspace path (defaults to current directory) |
| `-q`, `-SessionIdLike <term>` | Fuzzy search across `SessionId`, `OrcaSessionId`, `KettuSessionId`, `Title`, and `WorkspacePath` |
| `-t`, `-TitleLike <term>` | Fuzzy search on `Title` only |
| `-s`, `-SessionId <id>` | Inspect full session details by ID (or prefix); pass an Orca or Kettu session ID to view its logical chain and aggregated tokens |
| `-d`, `-WithinDays <val>` | Filter by last activity: `today` / `yesterday` / `week` / `month` / `N` / `Nd` |
| `-o`, `-SortBy <field>` | Sort by `LastActivity` (default), `WorkspacePath`, `Tokens`, or `Credits` |
| `-c`, `-ShowCommands` | Detailed view (file paths, resume command, and 6-bucket token breakdown tree) |
| `-AsJson`, `--json` | Output compact JSON for scripting |
| `-FullSessionId` | List header is `ShortId` by default (prefix abbreviation: first 8 chars for normal and UUID-shaped subagent IDs, or `ag-` + 6 chars for `agent-` IDs; use `-MainOnly` if a parent/subagent share the same 8-char prefix); with this flag the header becomes `FullSessionId` and shows full IDs |
| `-MainOnly`, `--main-only` | Show main sessions only and hide subagents (applies to both lists and `-s` lookups) |
| `-NoCache`, `--no-cache` | Bypass `~/.asq/cache.db` and scan source files directly |
| `-RootPath <path>` | Override source root directory (useful for isolated testing or custom paths) |
| `-h`, `-?`, `--help` | Show CLI help |
| `-v`, `-Version` | Show version |

### Optional Table Columns

| Flag | Description |
| --- | --- |
| `-Turns` | Show `Turns` column (all sources, hidden by default) |
| `-Requests` | Show `Requests` column (all sources, hidden by default) |
| `-Credits` | Show display `Credits` column (`app.workbuddy` / `codebuddy` / `t3` / `orca` / `all`) |
| `-ActualCredits` | Show actual `ACredits` column (`app.workbuddy` / `codebuddy` / `t3` / `orca` / `all`) |
| `-NativeTitle` | Show underlying CLI `NativeTitle` column (all sources, hidden by default) |
| `-HideStatus` | Hide `Status` column (shown by default across all sources) |
| `-Tokens` | Show `Tokens` column for WorkBuddy (already shown by default for other sources) |

### Cache Subcommands

```powershell
asq cache status    # Inspect ~/.asq/cache.db size and per-source cached file counts
asq cache rebuild   # Clear and rebuild the incremental index cache
```

### Examples

```powershell
asq codex -g                                     # Last 20 Codex sessions globally (sh/t3/orca/mira/kettu.codex)
asq claude -g -d today                           # Today's Claude Code sessions
asq kimi -g                                      # All Kimi sessions (CLI + Kimi Desktop + T3 + Orca + Mira + Kettu)
asq agy -g                                       # All Antigravity sessions
asq sh -g                                        # All terminal CLI sessions (sh.*)
asq app -g                                       # All official desktop sessions (app.*)
asq orca.agy -g                                  # Antigravity sessions inside Orca
asq kettu -g                                     # Native sessions linked to Kettu (kettu.*)
asq -s <orca_session_id> -g                      # Inspect cross-engine Orca chain & aggregated tokens
asq -s <kettu_session_id> -g                     # Inspect Kettu-linked native segments & aggregated tokens
asq all -g -d week -o Tokens -MainOnly           # Top main sessions this week sorted by tokens
asq all -g -AsJson                               # Export all sessions as compact JSON
```

---

## Developer Guide

### Prerequisites

- **Required**: Windows 10/11, Go 1.22+.
- **Zero CGo / Zero External Toolchain**: Compiles with `CGO_ENABLED=0` and `modernc.org/sqlite` — no GCC, MinGW, or Python needed for building or running tests.

### Project Structure

```text
AgentSessionQuery/
├── .github/workflows/        # GitHub Actions CI (tests & build) and tag release pipeline
├── cmd/asq/                  # CLI entrypoint (main.go -> internal/cli.Run)
├── configs/                  # Embedded model-aliases.json via go:embed
├── docs/                     # Sanitized README screenshots, VERSION_MAP.md, and release notes
├── internal/
│   ├── model/                # Unified Session, TokenBreakdown, QuerySpec, and source constants
│   ├── adapter/              # Pluggable read-only adapters (codex, claude, workbuddy, codebuddy, kimi, agy, gemini, hostmeta, t3meta, orcameta, mirameta, kettumeta)
│   ├── index/                # ~/.asq/cache.db incremental SQLite cache (v7) & FilterAndSort engine
│   └── cli/                  # Flag parser, orthogonal filters, orca_chain.go, ANSI 16 styling, Unicode width allocator
├── testdata/                 # Sanitized synthetic fixtures & golden JSON baselines (<TESTDATA> portable)
├── tools/genversioninfo/     # Zero-dependency pure Go Windows PE VS_VERSIONINFO (.syso) generator
├── build.ps1                 # Windows test, PE version embedding, and static build script
├── CHANGELOG.md              # Release changelog
├── README.md                 # Chinese documentation
└── README.en.md              # English documentation (this file)
```

### Build, Test & Isolated Debugging

```powershell
# Run full unit tests (including sanitized golden JSON verification), embed Windows PE metadata, and build asq.exe
pwsh -NoProfile -File .\build.ps1 -Test

# Or using standard Go CLI directly
$env:CGO_ENABLED = '0'
go test -v ./...
go build -trimpath -ldflags '-s -w' -o asq.exe ./cmd/asq
```

To test locally without touching your personal `~/.asq/cache.db` or client directories, override `-RootPath`, `-DbPath`, `-CachePath`, or `-NoCache`:

```powershell
.\asq.exe codex -RootPath .\testdata\fixtures\sample-codex -g -CachePath "$env:TEMP\asq-test-cache.db"
.\asq.exe workbuddy -DbPath .\testdata\fixtures\sample-workbuddy\workbuddy.db -g -Tokens -Credits -NoCache
```

### Adding a New AI Client Adapter

1. Implement `adapter.Adapter` (`Name()`, `Label()`, `Collect(CollectOptions)`) under `internal/adapter/<new_source>/`, ensuring strictly read-only source access and reusing `opts.Cache`.
2. Register `Source*` constants and family helpers in `internal/model/session.go`.
3. Wire routing, CLI help, rendering, and sanitized unit tests in `internal/cli/` (`args.go`, `run.go`, `render.go`).

### Platform Scope

`asq` is currently designed and tested specifically for **Windows** (using `golang.org/x/sys/windows` console width APIs and Windows path normalization). macOS and Linux are not officially supported yet.

---

## License

[MIT License](LICENSE)
