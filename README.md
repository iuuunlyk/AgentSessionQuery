# AgentsSessionQuery（asq）

[![Release](https://img.shields.io/github/v/release/iuuunlyk/AgentSessionQuery?style=flat-square)](https://github.com/iuuunlyk/AgentSessionQuery/releases)
[![CI](https://img.shields.io/github/actions/workflow/status/iuuunlyk/AgentSessionQuery/ci.yml?branch=master&style=flat-square&label=CI)](https://github.com/iuuunlyk/AgentSessionQuery/actions/workflows/ci.yml)
[![Downloads](https://img.shields.io/github/downloads/iuuunlyk/AgentSessionQuery/total?style=flat-square)](https://github.com/iuuunlyk/AgentSessionQuery/releases)
[![Platform](https://img.shields.io/badge/platform-Windows-0078D4?style=flat-square)](README.en.md#platform-scope)
[![License](https://img.shields.io/github/license/iuuunlyk/AgentSessionQuery?style=flat-square)](LICENSE)

**简体中文** | [English](README.en.md)

一款面向 Windows 的**单文件、只读、百毫秒级** AI 编程会话统一查询工具（当前版本：`v2.7.0`），使用纯 Go（`CGO_ENABLED=0`）编译为单个 `asq.exe`，无需安装 PowerShell 7 或 Python 运行时。

支持在一个命令内列出、搜索、查看与统计本机 **OpenAI Codex**、**Claude Code**、**WorkBuddy**、**CodeBuddy**、**Antigravity**（独立 CLI、桌面客户端 `app.agy`、T3 Code、Orca、Mira 与 Kettu 运行态）、**Kimi Code / Kimi Desktop**、**T3 Code**、**Orca**、**Mira**、**Kettu** 以及 **Google Gemini CLI** 的历史会话记录、6 桶 Token 消耗与积分明细。

> **English Summary**: `asq` (`AgentsSessionQuery`) is a zero-dependency, strictly read-only single-binary Go CLI for **Windows** (`v2.7.0`). It unifies local session search, cross-engine chain tracing, and 6-bucket token analytics across **Claude Code**, **OpenAI Codex**, **Google Gemini CLI**, **Kimi Code / Desktop**, **Antigravity**, **WorkBuddy**, **CodeBuddy**, **T3 Code**, **Orca**, **Mira**, and **Kettu** with sub-second SQLite incremental caching. See [README.en.md](README.en.md) for the full English guide.

---

## 效果展示（脱敏示例）

`asq all -g -n 10` — 跨客户端统一检索最近会话（首列按工作台 / 终端直连 / 官方桌面三大形态语义分色）：

![asq all -g -n 10 跨源列表截图](docs/assets/01-asq-list-overview.png)

<details>
<summary>展开更多示例：<code>asq claude -g -n 1 -c</code>（恢复命令与详情树）及 <code>asq -s &lt;orca_session_id&gt; -g</code>（Orca 跨引擎整链）</summary>

**1. 单会话详情、6 桶 Token 明细树与 `ResumeCommand` 恢复命令（`asq claude -g -n 1 -c`）**

![asq -c 详情与恢复命令截图](docs/assets/03-asq-resume-detail.png)

**2. Orca 逻辑会话跨引擎切换全链路汇总（`asq -s 6c8a4f20 -g`）**

![asq Orca 跨引擎全链路截图](docs/assets/02-asq-orca-chain.png)

</details>

---

## 核心特性

- **单文件零运行时依赖**：纯 Go 静态编译的单一 `asq.exe`，内嵌纯 Go SQLite 驱动，复制到任意 Windows 机器即可直接运行，不再依赖 PowerShell 7 或外部 Python。
- **百毫秒级增量查询**：首次扫描后，在 `~/.asq/cache.db` 按 `(文件路径, 修改时间, 文件大小)` 缓存单遍流式解析结果；日常查询只增量解析有变动的文件，全量跨源检索毫秒级返回。
- **数据源严格只读**：绝不修改任何 AI 客户端的会话目录、JSONL 日志或 SQLite 数据库（全部以 `?mode=ro` 只读打开）；派生缓存独立存放在 `~/.asq/cache.db`，随时可用 `asq cache rebuild` 重建或直接删除。
- **全来源覆盖与零字典 `<入口>.<内核>` 规范**：
  - 全部 28 个具体来源统一采用 `<入口>.<内核>` 零字典标识：终端直连 `sh.*`（`sh.codex` / `sh.claude` / `sh.codebuddy` / `sh.agy` / `sh.kimi` / `sh.gemini`）、官方桌面端 `app.*`（`app.workbuddy` / `app.agy` / `app.kimiwork`）、工作台挂载 `t3.*` / `orca.*` / `mira.*` / `kettu.*`；
  - 命令行输入同时兼容点号（`orca.agy`）、斜杠（`orca/agy`）及历史别名（`or-*` / `mr-*` / `t3-*` / `kt-*` / `kimi-desktop` / `agy-desktop` / `-host cli` / `-host desktop`）；
  - 通过只读关联 `~/.t3/userdata/statev2.sqlite`、`%APPDATA%\orca\agent-session-domain.db`（含历史 `journal_*` 日志表）、`~/.mirasim/sessions/` 与 `%APPDATA%\Kettu\state\sessions.json`（及 `running-sessions.json`），精准还原 T3 / Orca / Mira / Kettu 归属、界面标题与多宿主接管轨迹（`AdoptedFrom`）；
  - **跨引擎逻辑会话全链路识别**：支持传入 `orca_session_id`（含前缀）执行 `asq -s <orca_session_id> -g` 聚合 Orca 多次引擎切换与 `rewind` 回退后的全部段落；传入 `kettu_session_id`（或前缀）执行 `asq -s <kettu_session_id> -g` 聚合 Kettu 下已关联的原生会话段落（均支持 `-AsJson`；纯副本历史不重复计入）。
- **口径精确且一致**：
  - 6 桶 Token 恒等式：`Tokens = InputTokens + OutputTokens + CacheReadTokens + CacheWriteTokens + ReasoningTokens`；
  - Codex 采用对齐 `tokscale` 的 stateful-delta 算法；Claude 按 `(message.id, requestId)` 去重 MAX 合并；WorkBuddy 完整支持显示积分（`Credits`）与实际积分（`ACredits`）双口径、软删除会话与 `agent-*` 子智能体。
- **终端与脚本双友好**：
  - 统一 Unicode 终端显示宽度引擎（正确处理中文宽字符、emoji 组合序列与键帽字符），`Title` 与 `WorkspacePath` 按实际内容双向动态弹性收紧并互借余量，屏幕单次 200 条上限保护；
  - 遵循 `clig.dev` 与 `NO_COLOR` 标准的 ANSI 16 语义配色（`Source` 按工作台 `orca.*`/`mira.*`/`t3.*`/`kettu.*` 亮蓝、终端直连 `sh.*` 青色、官方桌面端 `app.*` 琥珀黄三大形态分色，覆盖列表 `Source`/`Status`、`-s`/`-c` 详情与 Orca 整链时间线；管道/重定向或设置 `NO_COLOR` 时自动降级纯文本）；
  - 友好中文参数纠错（缺值、重复、拼写相近候选、取值越界提示）；
  - `-AsJson` 输出稳定紧凑 JSON 合约，无条数上限，适合管道与自动化脚本集成。

---

## `asq.exe` 运行机制

```mermaid
flowchart LR
    U["用户终端<br/>asq <来源> [选项]"] --> CLI["CLI 入口与参数校验<br/>(cmd/asq + internal/cli)"]
    CLI --> ADP["多源并发只读采集<br/>(internal/adapter/*)"]
    ADP -->|只读扫描| SRC["本机各客户端数据目录<br/>~/.codex · ~/.claude · ~/.workbuddy · ~/.codebuddy<br/>~/.kimi-code · %APPDATA%/kimi-desktop · ~/.gemini · ~/.t3/userdata · %APPDATA%/orca · ~/.mirasim · %APPDATA%/Kettu/state"]
    ADP <-->|"(path, mtime, size) 指纹比对"| CACHE[("本地派生增量缓存<br/>~/.asq/cache.db (SQLite WAL)")]
    ADP --> Q["统一查询内核 FilterAndSort<br/>(internal/index)"]
    Q --> OUT["输出渲染<br/>表格视图 / -c -s 详情 / -AsJson"]
```

1. **严格只读与单遍流式扫描**：每个适配器对各客户端目录下的 JSONL 日志执行**单遍流式读取（无 64KB 行长上限）**，遇到正在写入的半行 JSON 或损坏行时静默跳过；对 WorkBuddy、Antigravity 与 T3 Code 的 SQLite 数据库一律以只读 URI（`?mode=ro&_pragma=busy_timeout(5000)`）连接，绝不写入源文件。
2. **本地派生增量缓存（`~/.asq/cache.db`）**：
   - `asq.exe` 仅在用户主目录维护一个派生的 SQLite 缓存库 `~/.asq/cache.db`；
   - 每次查询时，对每个会话文件比对 `(文件路径, mtime, size)`：未变化的文件直接命中缓存，只有新增或正在增长的活跃会话才重新解析并写回缓存，已删除的文件自动清理缓存记录；
   - 界面标题映射（如 T3 Code 的 `statev2.sqlite`、WorkBuddy 的 `workbuddy.db`、Codex 的 `session_index.jsonl`）每次查询直接只读拉取，不锁死在文件缓存中，在客户端界面重命名会话后下一次查询立即可见；
   - 如需绕过缓存直扫源文件，可加 `-NoCache` / `--no-cache`；日常维护可使用 `asq cache status`（查看缓存状态）与 `asq cache rebuild`（清空并重建缓存）。
3. **统一查询与渲染管道**：所有来源采集后的会话归一化为统一的 `Session` 模型，经同一套 `FilterAndSort` 管道完成 `-s` 详情反查、工作区过滤（默认当前目录 / `-r` 含子目录 / `-g` 全局）、`-q` / `-t` 模糊检索、`-d` 时间窗口筛选、`--main-only` 子智能体过滤、`-o` 排序与条数限制，最终输出对齐表格、详情树或 JSON。

---

## 支持的数据源与命令入口

| 命令入口 | 查询范围 | `Source` 显示值 | 读取路径（均只读） |
| --- | --- | --- | --- |
| `asq codex` | 全部 Codex 会话（终端 + T3 + Orca + Mira + Kettu） | `sh.codex` / `t3.codex` / `orca.codex` / `mira.codex` / `kettu.codex` | `~/.codex/sessions/**/*.jsonl` + `session_index.jsonl` |
| `asq claude` | 全部 Claude Code 会话（终端 + T3 + Orca + Mira + Kettu） | `sh.claude` / `t3.claude` / `orca.claude` / `mira.claude` / `kettu.claude` | `~/.claude/projects/**/*.jsonl` |
| `asq workbuddy` / `asq app.workbuddy` | WorkBuddy 桌面端会话（空间、任务、子智能体） | `app.workbuddy` | `~/.workbuddy/workbuddy.db` + `projects/**/*.jsonl` |
| `asq codebuddy` | 全部 CodeBuddy 会话（终端 + T3 + Orca + Kettu） | `sh.codebuddy` / `t3.codebuddy` / `orca.codebuddy` / `kettu.codebuddy` | `~/.codebuddy/projects/**/*.jsonl` |
| `asq agy` / `asq antigravity` | 全部 Antigravity 会话（终端 + 桌面端 + T3 + Orca + Mira + Kettu） | `sh.agy` / `app.agy` / `t3.agy` / `orca.agy` / `mira.agy` / `kettu.agy` | `~/.gemini/antigravity-cli` + `~/.gemini/antigravity` + `%APPDATA%\orca\agy-sessions\*` + `~/.t3/userdata/providers/antigravity/*/antigravity-acp` |
| `asq app.agy` | 仅 Antigravity 桌面客户端会话（兼容 `agy-desktop` / `agy-app`） | `app.agy` | `~/.gemini/antigravity`（自动过滤同步过来的 CLI 镜像摘要） |
| `asq kimi` | 全部 Kimi 会话（终端 + 桌面端 + T3 + Orca + Mira + Kettu） | `sh.kimi` / `app.kimiwork` / `t3.kimi` / `orca.kimi` / `mira.kimi` / `kettu.kimi` | `~/.kimi-code` + `%APPDATA%\kimi-desktop\daimon-share\daimon` |
| `asq app.kimiwork` | 仅 Kimi Desktop 桌面端会话（兼容 `kimi-desktop` / `km-desk`） | `app.kimiwork` | `%APPDATA%\kimi-desktop\daimon-share\daimon` + `hosted-logical\conversations.sqlite` |
| `asq gemini` / `asq sh.gemini` | Google Gemini CLI 会话 | `sh.gemini` | `~/.gemini/tmp/*/chats/session-*.json` |
| `asq sh` / `asq cli` | **全部终端直连 CLI 会话**（等价 `-host sh`） | `sh.codex` / `sh.claude` / `sh.codebuddy` / `sh.agy` / `sh.kimi` / `sh.gemini` | 对应原生 CLI 数据目录 |
| `asq app` / `asq desktop` | **全部官方桌面端会话**（等价 `-host app`） | `app.workbuddy` / `app.agy` / `app.kimiwork` | 对应官方桌面端数据目录 |
| `asq t3` | **T3 Code 下全部会话**（不限智能体/模型） | `t3.claude` / `t3.codex` / `t3.codebuddy` / `t3.agy` / `t3.kimi` | `~/.t3/userdata/statev2.sqlite` + 对应 provider 目录 |
| `asq orca` / `asq or` | **Orca 下全部会话**（含跨引擎切换历史段落） | `orca.claude` / `orca.codex` / `orca.codebuddy` / `orca.agy` / `orca.kimi` | `%APPDATA%\orca\agent-session-domain.db` + 对应数据源目录 |
| `asq mira` / `asq mr` | **Mira 下全部托管会话**（不限智能体/模型） | `mira.claude` / `mira.codex` / `mira.agy` / `mira.kimi` | `~/.mirasim/sessions/` + 对应数据源目录 |
| `asq kettu` / `asq kt` | **Kettu 下已关联原生会话**（仅映射有真实底层会话的段落） | `kettu.claude` / `kettu.codex` / `kettu.codebuddy` / `kettu.agy` / `kettu.kimi` | `%APPDATA%\Kettu\state\sessions.json` + `running-sessions.json` + 对应原生目录 |
| `asq <入口>.<内核>` | 精确筛选任一细分来源（输入同时兼容 `<入口>/<内核>` 与 `or-*`/`mr-*`/`t3-*`/`kt-*` 别名） | 对应 `<入口>.<内核>` | 对应数据源目录 |
| `asq all` | 跨客户端联合查询全部已安装数据源 | 上述全部规范来源名 | 并发扫描全部已安装数据源 |

> 注：`asq codex`、`asq claude`、`asq codebuddy` 与 `asq kimi` 采用家族视图——当结果中存在非终端直连来源（如 `app.kimiwork`、`t3.*`、`orca.*`、`mira.*` 或 `kettu.*`）时，表格首列会自动显示 `Source` 列区分来源。传入任意 `-选项` 时可省略 `all` 直接执行（例如 `asq -g`、`asq -host sh -g`、`asq -host kettu -g`、`asq -ai claude,codex -g`），`-AsJson` 同步透出 `Engine` 与 `Host`（`sh` / `app` / `t3` / `orca` / `mira` / `kettu`）字段。
>
> **Kettu 归属口径**：只读关联 `sessions.json` 中用户真正在 Kettu 里发起的会话——Kettu 原生新建的会话、发消息续聊已生成底层原生会话的副本（`replica`），以及已在 Kettu 内发起过对话回合（`userTurnAt` 非空）或正在 Kettu 运行的原生接管（`native`），不读取 `threads.db`。仅被 Kettu 首次批量导入挂靠、但 `userTurnAt` 为空且未在运行的旧 `native` 会话不改写其原有来源（仍显示 `orca.*` / `mira.*` / `sh.*` 等），避免后台导入或被动挂载把旧归属抢成 `kettu.*`。`acpSessionId` 为空、未发消息的空壳副本也不会单独生成会话或累加 Token。Kettu 胜出仲裁（运行中优先、再看最近活跃时间）时显示 `kettu.<内核>`、Kettu 界面标题与 `projectPath`（恢复命令仍保留原生目录），保留 `OrcaSessionID` 等原有链路编号。传入 `-s <kettu_session_id>` 可查看其下全部已关联原生段的整链汇总。

### 零字典来源规范对照表（`<入口>.<内核>`）

| 内核 (`Engine`) | 终端直连 (`sh`) | 官方桌面端 (`app`) | T3 Code (`t3`) | Orca (`orca`) | Mira (`mira`) | Kettu (`kettu`) |
| --- | --- | --- | --- | --- | --- | --- |
| `claude` | `sh.claude` | — | `t3.claude` | `orca.claude` | `mira.claude` | `kettu.claude` |
| `codex` | `sh.codex` | — | `t3.codex` | `orca.codex` | `mira.codex` | `kettu.codex` |
| `codebuddy` | `sh.codebuddy` | — | `t3.codebuddy` | `orca.codebuddy` | — | `kettu.codebuddy` |
| `agy` | `sh.agy` | `app.agy` | `t3.agy` | `orca.agy` | `mira.agy` | `kettu.agy` |
| `kimi` | `sh.kimi` | `app.kimiwork` | `t3.kimi` | `orca.kimi` | `mira.kimi` | `kettu.kimi` |
| `gemini` | `sh.gemini` | — | — | — | — | — |
| `workbuddy` | — | `app.workbuddy` | — | — | — | — |

---

## 安装

**方式一：通过 Scoop 安装（推荐，自动配置 `PATH`）**

```powershell
scoop bucket add iuuunlyk https://github.com/iuuunlyk/scoop-bucket
scoop install asq
```

**方式二：手动下载单文件**

1. 从 [GitHub Releases](https://github.com/iuuunlyk/AgentSessionQuery/releases) 下载 `asq.exe`（或按下方「从源码编译」自行构建）；
2. 将 `asq.exe` 放入任意已加入 Windows `PATH` 的目录（例如 `$HOME\bin\`）；
3. 新开终端验证：

```powershell
asq -v                 # 预期输出: asq v2.7.0
asq all -g -n 10
```

> 注：Microsoft Winget 官方社区包（`iuuunlyk.asq`）已进入首批清单提交流程，待 `microsoft/winget-pkgs` 审核合入后即可使用 `winget install iuuunlyk.asq` 安装。

---

## 常用选项与示例

### 通用选项

| 参数 / 别名 | 说明 |
| --- | --- |
| `-host <入口>` | 按交互入口/宿主正交筛选（不区分大小写，支持逗号多选）：`sh`（别名 `cli`）/ `app`（别名 `desktop`）/ `t3` / `orca`（别名 `or`）/ `mira`（别名 `mr`）/ `kettu`（别名 `kt`） |
| `-ai <智能体>` | 按智能体内核正交筛选（别名 `-engine` / `-agent`，支持逗号多选）：`codex` / `claude` / `workbuddy` / `codebuddy` / `agy` / `kimi` / `gemini`（兼容 `antigravity`、`kimiwork` 及 3 字母简写） |
| `-n`, `-Limit <N>` | 输出条数（默认 `20`；屏幕视图上限 `200`，`-AsJson` 导出无上限） |
| `-g`, `-Global` | 全局查询，不按当前目录筛选 |
| `-r`, `-IncludeSubdirectories` | 按当前目录及其子目录筛选 |
| `-WorkspacePath <路径>` | 指定工作区筛选路径（默认当前工作目录） |
| `-q`, `-SessionIdLike <词>` | 按 `SessionId` / `OrcaSessionId` / `KettuSessionId` / `Title` / `WorkspacePath` 统一模糊检索 |
| `-t`, `-TitleLike <词>` | 仅按标题模糊检索 |
| `-s`, `-SessionId <id>` | 跨项目查看单条会话完整详情；传入 Orca 或 Kettu 会话编号（含前缀）时展示对应逻辑会话全链路与汇总 Tokens |
| `-d`, `-WithinDays <值>` | 按最后活动时间筛选：`today` / `yesterday` / `week`（周一起）/ `month`（1 号起）/ `N` 或 `Nd`（滚动近 N 天） |
| `-o`, `-SortBy <字段>` | 排序：`LastActivity`（默认）/ `WorkspacePath` / `Tokens` / `Credits` |
| `-c`, `-ShowCommands` | 详细视图（展示路径、恢复命令与 6 桶 Token 明细树） |
| `-AsJson`, `--json` | 输出紧凑 JSON 合约供脚本集成 |
| `-FullSessionId` | 列表默认列头为 `ShortId`（前缀缩写：普通会话及 UUID 型子智能体取前 8 位，`agent-` 开头的子智能体沿用 `ag-` 加 6 位；遇主/子短前缀相同可用 `-MainOnly` 过滤）；加此开关后列头变为 `FullSessionId`，显示完整 SessionId |
| `-MainOnly`, `--main-only` | 仅显示主会话，隐藏子智能体（列表与 `-s` 查询均生效） |
| `-NoCache`, `--no-cache` | 绕过 `~/.asq/cache.db` 直扫源文件 |
| `-RootPath <路径>` | 覆盖数据源根目录（供隔离测试或自定义目录使用） |
| `-h`, `-?`, `--help` | 显示完整中文帮助 |
| `-v`, `-Version` | 显示当前版本号 |

### 可选列表列开关

| 参数 | 说明 |
| --- | --- |
| `-Turns` | 列表显示轮次数列 `Turns`（全来源支持，默认隐藏） |
| `-Requests` | 列表显示请求数列 `Requests`（全来源支持，默认隐藏） |
| `-Credits` | 列表显示显示积分列 `Credits`（`app.workbuddy` / `codebuddy` 家族 / `t3` / `orca` / `all`，默认隐藏） |
| `-ActualCredits` | 列表显示实际积分列 `ACredits`（`app.workbuddy` / `codebuddy` 家族 / `t3` / `orca` / `all`，默认隐藏，可与 `-Credits` 并排） |
| `-NativeTitle` | 列表显示底层 CLI 原生标题列 `NativeTitle`（全来源支持，默认隐藏） |
| `-HideStatus` | 列表隐藏 `Status` 列（全来源支持，默认显示；原生无状态源显示 `-`） |
| `-Tokens` | WorkBuddy 列表显示 `Tokens` 列（其余来源默认已显示） |

### WorkBuddy 专属选项

| 参数 | 说明 |
| --- | --- |
| `-Type <任务\|空间>` | 按会话类型筛选 |
| `-DbPath <路径>` | 指定 `workbuddy.db` 路径 |

### 缓存子命令

```powershell
asq cache status    # 查看 ~/.asq/cache.db 大小与各源缓存文件数
asq cache rebuild   # 清空并全量重建增量索引缓存
```

### 常用示例

```powershell
asq codex -g                                   # 全局最近 20 条 Codex 会话（含 sh/t3/orca/mira/kettu.codex）
asq claude -g -d today                         # 今日活动的 Claude 会话
asq codebuddy -g                               # 全部 CodeBuddy 会话（sh/t3/orca/kettu.codebuddy）
asq kimi -g                                    # 全部 Kimi 会话（sh.kimi / app.kimiwork / orca.kimi / mira.kimi / kettu.kimi）
asq agy -g                                     # 全部 Antigravity 会话（sh/app/t3/orca/mira/kettu.agy）
asq sh -g                                      # 全部终端直连 CLI 会话（兼容 asq cli -g / -host sh）
asq app -g                                     # 全部官方桌面端会话（兼容 asq desktop -g / -host app）
asq orca.agy -g                                # 仅 Orca 下的 Antigravity 会话（兼容 orca/agy、or-agy）
asq kettu -g                                   # 查看 Kettu 下已关联的原生会话（兼容 asq kt -g / -host kettu）
asq app.kimiwork -g                            # 仅 Kimi Desktop 桌面端会话（兼容 kimi-desktop）
asq -s <orca_session_id> -g                    # 传入 Orca 会话编号（含前 8 位），查看跨引擎切换全链路与汇总 Tokens
asq -s <kettu_session_id> -g                   # 传入 Kettu 会话编号（含前 8 位），查看已关联原生段整链汇总
asq workbuddy -g -Tokens -Credits -ActualCredits  # WorkBuddy 列表同时展示 Token 与双积分
asq workbuddy -s ag-2046da                     # 用列表缩略号直查子智能体详情
asq all -g -d week -o Tokens -MainOnly         # 本周全客户端主会话按 Token 降序排行
asq all -g -AsJson                             # 导出全部会话 JSON 合约
```

---

## 开发者指南

### 开发环境与依赖

- **必需**：Windows 10/11、Go 1.22+。
- **零 CGo / 零外部运行时**：纯 Go 编译（`CGO_ENABLED=0`），内置纯 Go SQLite 驱动（`modernc.org/sqlite`），**无需安装 GCC / MinGW**，也无需安装 Python。
- **可选工具**：
  - PowerShell 7（`pwsh`）：仅在使用便捷构建脚本 `build.ps1` 时推荐；直接运行原厂 `go test` / `go build` 时不依赖 PowerShell 7。若本机 Go 未加入全局 `PATH`，可通过 `.\build.ps1 -GoExe <go.exe路径>` 或环境变量 `$env:ASQ_GO_BIN` 指定。
  - Python 3：仅在需要修改并重新生成 `testdata/fixtures/sample-workbuddy/workbuddy.db` 测试库时运行 `create-fixture.py` 用到，日常开发与跑单测不需要。

### 项目目录结构

```text
AgentSessionQuery/
├── .github/
│   └── workflows/            # GitHub Actions CI（单测与构建）与 tag 自动发版流水线
├── cmd/
│   └── asq/                  # CLI 入口（main.go，直接调用 internal/cli.Run）
├── configs/
│   ├── embed.go              # 通过 go:embed 将内置配置编译进二进制
│   └── model-aliases.json    # Claude 模型别名归一化映射表
├── docs/
│   ├── assets/               # README 脱敏终端展示截图
│   ├── VERSION_MAP.md        # 对外公开版本号落位登记表与查漏命令
│   └── v*-release-notes.md   # 各版本发布说明（Release Notes）
├── internal/
│   ├── model/                # 统一 Session、TokenBreakdown、QuerySpec 与来源常量
│   ├── adapter/              # 插件化只读数据源适配器层
│   │   ├── adapter.go        # 统一 Adapter 接口与流式扫描工具
│   │   ├── hostmeta.go       # 统一 T3 / Orca / Mira / Kettu 多宿主仲裁、标题覆盖与接管履历解析器
│   │   ├── t3meta/           # 共用只读 ~/.t3/userdata/statev2.sqlite（T3 归属、状态与界面标题）
│   │   ├── orcameta/         # 共用只读 %APPDATA%\orca\agent-session-domain.db（Orca 归属、全链路历史回溯与切换轨迹）
│   │   ├── mirameta/         # 共用只读 ~/.mirasim/sessions/（Mira 托管归属与界面标题）
│   │   ├── kettumeta/        # 共用只读 %APPDATA%\Kettu\state\sessions.json（Kettu 原生段归属、运行态与 projectPath）
│   │   ├── codex/            # OpenAI Codex（stateful-delta 6 桶算法 + GBK mojibake 修复）
│   │   ├── claude/           # Claude Code（(message.id, requestId) 去重 MAX 合并 + 模型别名）
│   │   ├── workbuddy/        # WorkBuddy（只读 SQLite + transcript 解析 + 显示/实际双积分）
│   │   ├── codebuddy/        # CodeBuddy CLI（单遍流式解析 + 6 桶 Token + 积分 + T3/Orca/Kettu 归属）
│   │   ├── kimi/             # Kimi Code CLI + Kimi Desktop（app.kimiwork 双根只读与子智能体）
│   │   ├── agy/              # Antigravity（原生 CLI / app.agy 桌面端 / T3 / Orca / Mira / Kettu，过滤空探测会话）
│   │   └── gemini/           # Google Gemini CLI（session-*.json + cached 扣除重算）
│   ├── index/                # ~/.asq/cache.db 增量派生缓存（v7）与统一 FilterAndSort 查询管道
│   └── cli/                  # 参数解析与正交筛选、并发采集、Orca 整链聚合（orca_chain.go）、Kettu 整链聚合（kettu_chain.go）、ANSI 16 语义配色（style.go）、动态列宽与渲染、Unicode 宽度引擎
├── testdata/
│   ├── fixtures/             # 脱敏合成测试样例（Codex / Claude / WorkBuddy，零个人隐私）
│   └── golden/               # 三源脱敏黄金 JSON 基线（使用 <TESTDATA> 占位符，任意路径可跑）
├── tools/
│   └── genversioninfo/       # 纯 Go 零依赖 Windows PE 版本资源（.syso）生成器
├── build.ps1                 # Windows 一键测试、嵌入 PE 版本资源与静态编译脚本（输出 asq.exe）
├── go.mod / go.sum           # Go 模块与依赖锁定
├── CHANGELOG.md              # 用户视角版本变更记录
├── README.md                 # 项目说明与使用文档（中文）
└── README.en.md              # 项目说明与使用文档（English）
```

### 构建、测试与本地隔离调试

```powershell
# 一键运行全部单元测试（含三源脱敏黄金基线逐字段校验）、自动嵌入 Windows PE 版本资源并编译 asq.exe
pwsh -NoProfile -File .\build.ps1 -Test

# 或直接使用 Go CLI（任意克隆路径下均可直接通过测试）
$env:CGO_ENABLED = '0'
go test -v ./...
go build -trimpath -ldflags '-s -w' -o asq.exe ./cmd/asq
```

> 说明：`build.ps1` 会在编译前调用零外部依赖的纯 Go 工具 `tools/genversioninfo`，自动按 `internal/cli/args.go` 的 `AppVersion` 生成临时 `.syso` 并写入 Windows PE 版本元数据（使 `Get-Command asq` 与文件属性正确显示版本号），编译结束后自动清理临时 `.syso` 文件。

本地调试时，建议通过 `-RootPath`、`-DbPath`、`-CachePath` 或 `-NoCache` 将调试指向临时目录与独立缓存库，避免污染本机真实的 `~/.asq/cache.db`：

```powershell
.\asq.exe codex -RootPath .\testdata\fixtures\sample-codex -g -CachePath "$env:TEMP\asq-test-cache.db"
.\asq.exe workbuddy -DbPath .\testdata\fixtures\sample-workbuddy\workbuddy.db -g -Tokens -Credits -NoCache
```

### 扩展接入新的 AI 客户端数据源

架构采用插件化适配器模式，接入新客户端只需 3 步：

1. **新增只读适配器**：在 `internal/adapter/<新来源>/` 下实现 `adapter.Adapter` 接口（`Name()` / `Label()` / `Collect(CollectOptions)`），严格保证对源目录只读、通过 `opts.Cache` 复用增量文件缓存；
2. **注册来源常量**：在 `internal/model/session.go` 新增 `Source*` 常量及必要的家族判定函数；
3. **挂接 CLI 与测试**：在 `internal/cli/args.go`（有效来源与帮助文案）、`internal/cli/run.go`（适配器路由与 `all` 并发采集）和 `internal/cli/render.go`（表格列定义、详情与 JSON 合约）中接入，并在 `internal/cli/` 补充脱敏单元测试。

### 平台边界

本项目目前面向 **Windows** 终端与路径规范设计验证（如 Windows 控制台列宽 API 与反斜杠路径归一化），macOS / Linux 暂不在官方支持范围内。

---

## 开源协议

[MIT License](LICENSE)
