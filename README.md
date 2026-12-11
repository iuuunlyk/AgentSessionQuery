# AgentsSessionQuery（asq）

一款面向 Windows 的**单文件、只读、百毫秒级** AI 编程会话统一查询工具（当前版本：`v2.5.1`），使用纯 Go（`CGO_ENABLED=0`）编译为单个 `asq.exe`，无需安装 PowerShell 7 或 Python 运行时。

支持在一个命令内列出、搜索、查看与统计本机 **OpenAI Codex**、**Claude Code**、**WorkBuddy**、**CodeBuddy**、**Antigravity**（独立 CLI、桌面客户端 `agy-desktop`、T3 Code、Orca 与 Mira 运行态）、**Kimi Code / Kimi Desktop**、**T3 Code**、**Orca**、**Mira** 以及 **Google Gemini CLI** 的历史会话记录、6 桶 Token 消耗与积分明细。

---

## 核心特性

- **单文件零运行时依赖**：纯 Go 静态编译的单一 `asq.exe`，内嵌纯 Go SQLite 驱动，复制到任意 Windows 机器即可直接运行，不再依赖 PowerShell 7 或外部 Python。
- **百毫秒级增量查询**：首次扫描后，在 `~/.asq/cache.db` 按 `(文件路径, 修改时间, 文件大小)` 缓存单遍流式解析结果；日常查询只增量解析有变动的文件，全量跨源检索毫秒级返回。
- **数据源严格只读**：绝不修改任何 AI 客户端的会话目录、JSONL 日志或 SQLite 数据库（全部以 `?mode=ro` 只读打开）；派生缓存独立存放在 `~/.asq/cache.db`，随时可用 `asq cache rebuild` 重建或直接删除。
- **全来源覆盖与 T3 / Orca 归属识别**：
  - 原生客户端：`codex`、`claude`、`workbuddy`、`codebuddy`、`antigravity`、`agy-desktop`、`kimi`、`kimi-desktop`、`gemini`；
  - 宿主运行态（统一 `<2字母宿主>-<3字母CLI>` 规范）：通过只读关联 `~/.t3/userdata/statev2.sqlite` 与 `%APPDATA%\orca\agent-session-domain.db`，精准区分 **T3 Code**（`t3-cld` / `t3-cdx` / `t3-cdb` / `t3-agy` / `t3-kim`）与 **Orca**（`or-cld` / `or-cdx` / `or-cdb` / `or-agy` / `or-kim`）会话归属并同步界面中文标题；支持 `asq t3`、`asq orca`（或 `asq or`）按宿主汇总、`asq all` 联合查询全部数据源，并对 CLI 旧别名（`t3-claude` / `t3-codex` / `t3-cb` / `orca-*`）保持向后兼容。
  - 被宿主接管（`adopted`）的历史会话按最新接管宿主归属列表一行（避免重复 SessionId 与 Token 割裂），并在 `-s` / `-c` 详情与 `-AsJson` 中通过 `AdoptedFrom` 保留接管前身记录。
- **口径精确且一致**：
  - 6 桶 Token 恒等式：`Tokens = InputTokens + OutputTokens + CacheReadTokens + CacheWriteTokens + ReasoningTokens`；
  - Codex 采用对齐 `tokscale` 的 stateful-delta 算法；Claude 按 `(message.id, requestId)` 去重 MAX 合并；WorkBuddy 完整支持显示积分（`Credits`）与实际积分（`ACredits`）双口径、软删除会话与 `agent-*` 子智能体。
- **终端与脚本双友好**：
  - 统一 Unicode 终端显示宽度引擎（正确处理中文宽字符、emoji 组合序列与键帽字符），自适应列宽、路径中间截断、屏幕单次 200 条上限保护；
  - 友好中文参数纠错（缺值、重复、拼写相近候选、取值越界提示）；
  - `-AsJson` 输出稳定紧凑 JSON 合约，无条数上限，适合管道与自动化脚本集成。

---

## `asq.exe` 运行机制

```mermaid
flowchart LR
    U["用户终端<br/>asq <来源> [选项]"] --> CLI["CLI 入口与参数校验<br/>(cmd/asq + internal/cli)"]
    CLI --> ADP["多源并发只读采集<br/>(internal/adapter/*)"]
    ADP -->|只读扫描| SRC["本机各客户端数据目录<br/>~/.codex · ~/.claude · ~/.workbuddy · ~/.codebuddy<br/>~/.kimi-code · %APPDATA%/kimi-desktop · ~/.gemini · ~/.t3/userdata · %APPDATA%/orca · ~/.mirasim"]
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
| `asq codex` | 全部 Codex 会话（原生 + T3 + Orca） | `codex` / `t3-cdx` / `or-cdx` | `~/.codex/sessions/**/*.jsonl` + `session_index.jsonl` |
| `asq claude` | 全部 Claude Code 会话（原生 + T3 + Orca） | `claude` / `t3-cld` / `or-cld` | `~/.claude/projects/**/*.jsonl` |
| `asq workbuddy` | WorkBuddy 会话（空间、任务、子智能体） | `workbuddy` | `~/.workbuddy/workbuddy.db` + `projects/**/*.jsonl` |
| `asq codebuddy` | 全部 CodeBuddy 会话（原生 + T3 + Orca） | `codebuddy` / `t3-cdb` / `or-cdb` | `~/.codebuddy/projects/**/*.jsonl` |
| `asq agy` / `asq antigravity` | 全部 Antigravity 会话（原生 CLI + 桌面端 + T3 + Orca + Mira） | `antigravity` / `agy-desktop` / `t3-agy` / `or-agy` / `mr-agy` | `~/.gemini/antigravity-cli` + `~/.gemini/antigravity` + `%APPDATA%\orca\agy-sessions\*` + `~/.t3/userdata/providers/antigravity/*/antigravity-acp` |
| `asq agy-desktop` | 仅 Antigravity 桌面客户端会话（兼容 `agy-app` / `antigravity-desktop`） | `agy-desktop` | `~/.gemini/antigravity`（自动过滤同步过来的 CLI 镜像摘要） |
| `asq kimi` | 全部 Kimi 会话（CLI + Desktop + T3 + Orca） | `kimi` / `kimi-desktop` / `t3-kim` / `or-kim` | `~/.kimi-code` + `%APPDATA%\kimi-desktop\daimon-share\daimon` |
| `asq kimi-desktop` | 仅 Kimi Desktop 客户端会话（含子智能体） | `kimi-desktop` | `%APPDATA%\kimi-desktop\daimon-share\daimon` + `hosted-logical\conversations.sqlite` |
| `asq gemini` | Google Gemini CLI 会话 | `gemini` | `~/.gemini/tmp/*/chats/session-*.json` |
| `asq t3` | **T3 Code 下全部会话**（不限智能体/模型） | `t3-cld` / `t3-cdx` / `t3-cdb` / `t3-agy` / `t3-kim` | `~/.t3/userdata/statev2.sqlite` + 对应 provider 目录 |
| `asq t3-<cli>` | 仅 T3 Code 下指定 CLI（`cld`/`cdx`/`cdb`/`agy`/`kim`） | `t3-cld` / `t3-cdx` / `t3-cdb` / `t3-agy` / `t3-kim` | 对应数据源目录（兼容 `t3-claude` / `t3-codex` / `t3-cb` 旧写法） |
| `asq orca` / `asq or` | **Orca 下全部会话**（不限智能体/模型） | `or-cld` / `or-cdx` / `or-cdb` / `or-agy` / `or-kim` | `%APPDATA%\orca\agent-session-domain.db` + 对应数据源目录 |
| `asq or-<cli>` | 仅 Orca 下指定 CLI（`cld`/`cdx`/`cdb`/`agy`/`kim`） | `or-cld` / `or-cdx` / `or-cdb` / `or-agy` / `or-kim` | 对应数据源目录（兼容 `orca-claude` / `orca-cb` 等别名） |
| `asq mira` / `asq mr` | **Mira 下全部托管会话**（不限智能体/模型） | `mr-cld` / `mr-cdx` / `mr-agy` / `mr-kim` | `~/.mirasim/sessions/` + 对应数据源目录 |
| `asq mr-<cli>` | 仅 Mira 下指定 CLI（`cld`/`cdx`/`agy`/`kim`） | `mr-cld` / `mr-cdx` / `mr-agy` / `mr-kim` | 对应数据源目录（兼容 `mira-claude` / `mira-agy` 等别名） |
| `asq all` | 跨客户端联合查询全部已安装数据源 | 上述全部规范来源名 | 并发扫描全部已安装数据源 |

> 注：`asq codex`、`asq claude`、`asq codebuddy` 与 `asq kimi` 采用家族视图——当结果中存在非原生来源（如 `kimi-desktop`、`t3-*` 或 `or-*`）会话时，表格首列会自动显示 `Source` 列区分来源；若全是原生 CLI 会话则保持紧凑布局。传入任意 `-选项` 时可省略 `all` 直接执行（例如 `asq -g`、`asq -host t3 -g`、`asq -host desktop -g`、`asq kimi -host cli -g`、`asq -ai claude,codex -g`），`-AsJson` 同步透出 `Engine` 与 `Host` 字段。

### CLI 来源简写规范表

| CLI 工具 | 原生展示/参数 | 3 字母简写 | T3 Code (`t3-`) | Orca (`or-`) | Mira (`mr-`) |
| --- | --- | --- | --- | --- | --- |
| Claude Code | `claude` | `cld` | `t3-cld` | `or-cld` | `mr-cld` |
| OpenAI Codex | `codex` | `cdx` | `t3-cdx` | `or-cdx` | `mr-cdx` |
| CodeBuddy | `codebuddy` | `cdb` | `t3-cdb` | `or-cdb` | — |
| Antigravity | `antigravity` / `agy-desktop` | `agy` | `t3-agy` | `or-agy` | `mr-agy` |
| Kimi Code / Desktop | `kimi` / `kimi-desktop` | `kim` | `t3-kim` | `or-kim` | `mr-kim` |
| Gemini CLI | `gemini` | `gem` | — | — | — |
| WorkBuddy | `workbuddy` | `wkb` | — | — | — |

---

## 安装与从 v1.x 升级

### 全新安装

1. 从 [GitHub Releases](https://github.com/iuuunlyk/AgentSessionQuery/releases) 下载 `asq.exe`（或按下方「从源码编译」自行构建）；
2. 将 `asq.exe` 放入任意已加入 Windows `PATH` 的目录（例如 `C:\Users\<你的用户名>\bin\` 或 `~\scripts\`）；
3. 新开终端验证：

```powershell
asq -v
asq all -g -n 10
```

### 从 v1.x（PowerShell 脚本版）升级（重要：破坏性变更）

v2 架构由 PowerShell 脚本彻底切换为 Go 单二进制 `asq.exe`：

- **已移除旧脚本**：仓库不再提供 `asq.ps1` 与 `session-profile-aliases.ps1`（如需继续使用旧脚本版，可切回 `v1.7.5` 标签）；
- **不再依赖外部运行时**：无需配置 PowerShell 7 或 Python；
- **必须清理旧 PowerShell Profile 别名**：在 PowerShell 中，**同名函数的优先级高于 `asq.exe`**。如果你此前按 v1.x 文档在 `$PROFILE` 中点加载了 `session-profile-aliases.ps1`，请按以下 4 步完成切换：

1. **排查当前 `asq` 是否仍被旧函数遮蔽**：

```powershell
Get-Command asq -All
```

若输出中 `Function` 类型的 `asq` 排在 `Application` 的 `asq.exe` 之前，说明旧 Profile 仍在生效。

2. **定位并清理 PowerShell 7 与 Windows PowerShell 5.1 的 `$PROFILE`**（检查两套 Profile 后，删除或注释掉加载 `session-profile-aliases.ps1` 的行）：

```powershell
# 检索两套 PowerShell Profile 中是否含旧脚本加载行
@(
    "$HOME\Documents\PowerShell\Microsoft.PowerShell_profile.ps1",
    "$HOME\Documents\WindowsPowerShell\Microsoft.PowerShell_profile.ps1"
) | Where-Object { Test-Path $_ } | ForEach-Object {
    Write-Output "=== $_ ==="
    Select-String -Path $_ -Pattern 'session-profile-aliases|asq\.ps1'
}

# 用记事本打开当前终端的 Profile，删除或注释匹配行
notepad $PROFILE
```

3. **将 `asq.exe` 复制到固定目录并加入当前用户 `PATH`**（以 `$HOME\bin` 为例）：

```powershell
$binDir = "$HOME\bin"
New-Item -ItemType Directory -Force -Path $binDir | Out-Null
Copy-Item .\asq.exe (Join-Path $binDir 'asq.exe') -Force
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
if ($userPath -notlike "*$binDir*") {
    [Environment]::SetEnvironmentVariable('Path', "$userPath;$binDir", 'User')
}
```

4. **重开终端验证生效**：

```powershell
Get-Command asq        # CommandType 应为 Application，Version 为 2.5.1.0，Source 指向 asq.exe
asq -v                 # 应输出 asq v2.5.1
```

---

## 常用选项与示例

### 通用选项

| 参数 / 别名 | 说明 |
| --- | --- |
| `-host <载体>` | 按运行载体/宿主正交筛选（不区分大小写，支持逗号多选）：`cli` / `desktop`（别名 `app`）/ `t3` / `orca`（别名 `or`） |
| `-ai <智能体>` | 按智能体内核正交筛选（别名 `-engine` / `-agent`，支持逗号多选）：`codex` / `claude` / `workbuddy` / `codebuddy` / `agy` / `kimi` / `gemini`（兼容 `antigravity` 及 3 字母简写） |
| `-n`, `-Limit <N>` | 输出条数（默认 `20`；屏幕视图上限 `200`，`-AsJson` 导出无上限） |
| `-g`, `-Global` | 全局查询，不按当前目录筛选 |
| `-r`, `-IncludeSubdirectories` | 按当前目录及其子目录筛选 |
| `-WorkspacePath <路径>` | 指定工作区筛选路径（默认当前工作目录） |
| `-q`, `-SessionIdLike <词>` | 按 `SessionId` / `Title` / `WorkspacePath` 统一模糊检索 |
| `-t`, `-TitleLike <词>` | 仅按标题模糊检索 |
| `-s`, `-SessionId <id>` | 跨项目查看单条会话完整详情（支持完整 ID、子串或列表缩略号如 `ag-2046da`） |
| `-d`, `-WithinDays <值>` | 按最后活动时间筛选：`today` / `yesterday` / `week`（周一起）/ `month`（1 号起）/ `N` 或 `Nd`（滚动近 N 天） |
| `-o`, `-SortBy <字段>` | 排序：`LastActivity`（默认）/ `WorkspacePath` / `Tokens` / `Credits` |
| `-c`, `-ShowCommands` | 详细视图（展示路径、恢复命令与 6 桶 Token 明细树） |
| `-AsJson`, `--json` | 输出紧凑 JSON 合约供脚本集成 |
| `-FullSessionId` | 列表显示完整 SessionId（默认普通会话前 8 位，子智能体 `ag-` + 6 位） |
| `-MainOnly`, `--main-only` | 仅显示主会话，隐藏子智能体 |
| `-NoCache`, `--no-cache` | 绕过 `~/.asq/cache.db` 直扫源文件 |
| `-RootPath <路径>` | 覆盖数据源根目录（供隔离测试或自定义目录使用） |
| `-h`, `-?`, `--help` | 显示完整中文帮助 |
| `-v`, `-Version` | 显示当前版本号 |

### 可选列表列开关

| 参数 | 说明 |
| --- | --- |
| `-Turns` | 列表显示轮次数列 `Turns`（全来源支持，默认隐藏） |
| `-Requests` | 列表显示请求数列 `Requests`（全来源支持，默认隐藏） |
| `-Credits` | 列表显示显示积分列 `Credits`（`workbuddy` / `codebuddy` / `t3-cdb` / `or-cdb` / `t3` / `orca` / `all`，默认隐藏） |
| `-ActualCredits` | 列表显示实际积分列 `ACredits`（`workbuddy` / `codebuddy` / `t3-cdb` / `or-cdb` / `t3` / `orca` / `all`，默认隐藏，可与 `-Credits` 并排） |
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
asq codex -g                                   # 全局最近 20 条 Codex 会话（含 t3-cdx / or-cdx）
asq claude -g -d today                         # 今日活动的 Claude 会话（含 t3-cld / or-cld）
asq codebuddy -g                               # 全部 CodeBuddy 会话（codebuddy + t3-cdb + or-cdb）
asq kimi -g                                    # 全部 Kimi Code 会话（kimi + or-kim）
asq agy -g                                     # 全部 Antigravity 会话（antigravity + agy-desktop + t3-agy + or-agy + mr-agy）
asq antigravity -g                             # 等价 asq agy -g（仅原生 CLI 用 asq agy -host cli -g）
asq agy-desktop -g                             # 仅 Antigravity 桌面客户端会话
asq t3 -g                                      # T3 Code 下全部会话（t3-agy + t3-cld + t3-cdx + t3-cdb）
asq orca -g                                    # Orca 下全部会话（亦可写 asq or -g）
asq or-cld -g                                  # 仅 Orca 下的 Claude Code 会话
asq t3-cld -g                                  # 仅 T3 Code 下的 Claude 会话（兼容 t3-claude）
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
│   ├── VERSION_MAP.md        # 对外公开版本号落位登记表与查漏命令
│   └── v*-release-notes.md   # 各版本发布说明（Release Notes）
├── internal/
│   ├── model/                # 统一 Session、TokenBreakdown、QuerySpec 与来源常量
│   ├── adapter/              # 插件化只读数据源适配器层
│   │   ├── adapter.go        # 统一 Adapter 接口与流式扫描工具
│   │   ├── hostmeta.go       # 统一 T3 / Orca 宿主归属与接管履历解析器
│   │   ├── t3meta/           # 共用只读 ~/.t3/userdata/statev2.sqlite（归属与 T3 界面标题）
│   │   ├── orcameta/         # 共用只读 %APPDATA%\orca\agent-session-domain.db（Orca 归属/状态/标题）
│   │   ├── codex/            # OpenAI Codex（stateful-delta 6 桶算法 + GBK mojibake 修复）
│   │   ├── claude/           # Claude Code（(message.id, requestId) 去重 MAX 合并 + 模型别名）
│   │   ├── workbuddy/        # WorkBuddy（只读 SQLite + transcript 解析 + 显示/实际双积分）
│   │   ├── codebuddy/        # CodeBuddy CLI（单遍流式解析 + 6 桶 Token + 积分 + T3/Orca 归属）
│   │   ├── kimi/             # Kimi Code CLI（~/.kimi-code state.json + wire.jsonl 用量统计）
│   │   ├── agy/              # Antigravity（原生 CLI / T3 / Orca 运行态，过滤空探测会话）
│   │   └── gemini/           # Google Gemini CLI（session-*.json + cached 扣除重算）
│   ├── index/                # ~/.asq/cache.db 增量派生缓存与统一 FilterAndSort 查询管道
│   └── cli/                  # 参数解析与中文纠错、并发采集、声明式表格/详情/JSON 渲染、Unicode 宽度引擎
├── testdata/
│   ├── fixtures/             # 脱敏合成测试样例（Codex / Claude / WorkBuddy，零个人隐私）
│   └── golden/               # 三源脱敏黄金 JSON 基线（使用 <TESTDATA> 占位符，任意路径可跑）
├── tools/
│   └── genversioninfo/       # 纯 Go 零依赖 Windows PE 版本资源（.syso）生成器
├── build.ps1                 # Windows 一键测试、嵌入 PE 版本资源与静态编译脚本（输出 asq.exe）
├── go.mod / go.sum           # Go 模块与依赖锁定
├── CHANGELOG.md              # 用户视角版本变更记录
└── README.md                 # 项目说明与使用文档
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
