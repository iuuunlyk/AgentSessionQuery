# Changelog

格式遵循 [Keep a Changelog 2.0.0](https://keepachangelog.com/en/2.0.0/)，版本号遵循 [Semantic Versioning 2.0.0](https://semver.org/spec/v2.0.0.html)。

## [Unreleased]

## [2.7.0] - 2026-12-31

### Added（新增）

- 支持查询 Kettu 工作台托管的会话，并接入多宿主来源归属与界面标识（`asq kettu` / `-host kettu` 入口、`kettu.<内核>` 亮蓝标识），仅归属在 Kettu 实际新建、续聊或正在运行的会话，导入旧历史不重复计 Token。
- 支持按 `KettuSessionId` 在详情、`-AsJson` 与 `-q` 检索中追溯 Kettu 关联，执行 `-s <kettu_session_id>` 可汇总查看其下原生分段时间线与合计 Token。

### Changed（变更）

- 列表编号列头按显示模式区分：默认缩写模式显示为 `ShortId`，传入 `-FullSessionId` 后显示为 `FullSessionId`，编号取值规则保持不变。

### Fixed（修复）

- Kimi 会话最后活跃时间被外部宿主挂载等后台日志事件刷新为最新时间的问题；现调整为仅按真实对话与工具活动更新最后活跃时间。
- Kimi 会话原生标题显示为以 `"The saved chat history below provides context..."` 开头的跨引擎交接说明文本的问题；现自动跳过该类交接前缀，回退到真实用户提问或最近一条输入。
- `-s` 按会话编号查询时 `-MainOnly`（`--main-only`）开关被忽略、仍返回子智能体记录的问题。

## [2.6.1] - 2026-12-15

### Changed（变更）

- 将列表 `Source` 列、详情与 Orca 整链视图中的来源标识按三大交互形态细分为差异化终端配色（工作台 `orca.*`/`mira.*`/`t3.*` 调整为亮蓝、终端直连 `sh.*` 保持青色、官方桌面端 `app.*` 调整为琥珀黄），并将 `OrcaSessionId` 与 `CurrentEngine` 的辅助高亮独立保持青色以区分来源语义。

## [2.6.0] - 2026-12-14

### Added（新增）

- Orca 跨引擎切换全链路识别与整链聚合查询：
  - 传入 Orca 会话编号（支持完整编号或前 8 位）执行 `asq -s <orca_session_id>` 时，输出整条逻辑会话的汇总视图、6 桶合计 Tokens、按时间串联的全部历史段落、引擎切换分割线与 `[当前]`/`[已回退]` 标记，支持 `-AsJson` 导出结构化链路；
  - 单段详情、`-AsJson` 导出与 `-q` 模糊检索同步支持 `OrcaSessionId`、`OrcaChain` 与回退状态透出。
- 终端 ANSI 16 语义配色，覆盖列表 `Source`/`Status` 列、`-s`/`-c` 详情与 Orca 整链时间线；遵循 `NO_COLOR` 环境变量规范，管道、重定向与 `-AsJson` 自动降级纯文本。
- `asq sh`（别名 `asq cli`）与 `asq app`（别名 `asq desktop`）位置入口快捷查询，支持叠加 `-ai` 正交筛选。

### Changed（变更）

- **（破坏性变更）**将全部 23 个具体来源标识 `Source` 统一切换为 `<入口>.<内核>` 零字典规范（终端直连 `sh.*`、官方桌面端 `app.workbuddy`/`app.agy`/`app.kimiwork`、工作台 `t3.*`/`orca.*`/`mira.*`），并将 `-host` 及 `-AsJson` 中的 `Host` 规范值调整为 `sh` / `app` / `t3` / `orca` / `mira`（`app.kimiwork` 的 `Engine` 保持 `kimi`）；命令行输入同时兼容斜杠写法 `<入口>/<内核>` 与全部历史别名（`or-*`、`mr-*`、`t3-*`、`kimi-desktop`、`agy-desktop`、`-host cli`、`-host desktop`）。
- 改进列表弹性列宽算法，将 `Title` 与 `WorkspacePath` 调整为按实际内容宽度双向动态收紧并互借余量，避免短标题留白与窄屏下最右列溢出。
- 将非法来源参数报错提示精简为按「家族 / 入口 / `<入口>.<内核>`」分层说明。

### Fixed（修复）

- Orca 会话在多次切换引擎或执行回退后，早期历史段落退回裸原生来源并丢失界面标题，导致按标题检索漏查与归属漂移的问题；现统一还原历史段落的 Orca 归属、界面标题与多宿主活跃时间仲裁。
- Mira 托管会话记录已有更新时间时仍被文件修改时间覆盖，导致跨宿主归属仲裁失真的问题。

## [2.5.1] - 2026-12-11

### Added（新增）

- 屏幕视图底部耗时行附本地查询时间戳，形如「本次查询耗时 0.159秒 | 查询时间: 2026-12-11 20:28:27 (UTC+8)」，时区按本机系统动态计算；`-AsJson` 导出保持纯 JSON 不受影响。

### Fixed（修复）

- Codex 家族（`codex` / `t3-cdx` / `or-cdx` / `mr-cdx`）会话续跑或跨天后，最近活跃时间仍停在会话创建时刻，导致列表排序错位、按时间筛选漏出的问题；现在最近活跃时间取对话日志末条事件时间与会话索引时间的较新值。

## [2.5.0] - 2026-12-10

### Added（新增）

- Antigravity 桌面客户端会话识别，来源标识为 `agy-desktop`：
  - `asq agy-desktop`（兼容 `agy-app` / `agy-desk` / `antigravity-desktop` / `antigravity-app` / `antigravity-desk`）单独筛选桌面端会话，并纳入 `asq agy`、`asq -host desktop` 与 `asq all`；
  - 只读读取 `~/.gemini/antigravity` 统计 6 桶 Token，自动过滤命令行镜像与空探测记录；
  - 详情页不拼接无效命令行恢复指令，`-AsJson` 透出 `Engine: "agy"` 与 `Host: "desktop"`。
- `asq kimi-code` 来源别名，与 `asq kimi` 等价汇总查询本机全部 Kimi 会话。

### Changed（变更）

- 将 `asq antigravity` 统一为 Antigravity 全家族入口（与 `asq agy` 一致，覆盖原生 CLI、`agy-desktop`、`t3-agy`、`or-agy` 与 `mr-agy`）；仅查询纯原生 CLI 会话请改用 `asq antigravity -host cli` 或 `asq agy -host cli`。

### Fixed（修复）

- 帮助文案中 `-host` 可选载体遗漏 `mira`（别名 `mr`）说明的问题。

## [2.4.0] - 2026-12-10

### Added（新增）

- Mira 桌面端托管会话识别（`mr-cld` / `mr-cdx` / `mr-agy` / `mr-kim`）：
  - 只读读取 `~/.mirasim` 会话与标题覆盖信息，仅将真实由 Mira 托管发起或续跑的会话归属到 `mira`（排除纯原生侧边栏索引）；
  - 支持 `asq mira`（别名 `asq mr` / `asq mirasim`）、`mr-*` 子来源及 `-host mira`（别名 `mr`）筛选；
  - 同一会话跨宿主续跑（如由 Orca 转为 Mira 继续）时按运行状态与最近活跃宿主自动仲裁，并在 `AdoptedFrom` 保留迁移轨迹。
- Orca 桌面端新版 Antigravity 隔离目录（`%APPDATA%\orca\agy-sessions\<hash>\`）兼容，自动聚合并归类为 `or-agy`。
- `NativeTitle` 原生标题字段与 `-NativeTitle`（别名 `-native-title` / `-cli-title`）开关：
  - 保持原有 `Title` 宿主优先策略不变，同时留存底层 CLI 原生标题到 `NativeTitle`；
  - 列表默认隐藏 `NativeTitle` 列，传入 `-NativeTitle` 时并排展示；`-s` 详情在两标题不一致或传参时显示 `NativeTitle:`；`-AsJson` 非空透出 `NativeTitle`，`-q` / `-t` 同步支持按原生标题检索。

## [2.3.0] - 2026-12-07

### Added（新增）

- 正交双维筛选参数 `-host` / `-ai` 及省略 `all` 快捷查询：
  - `-host` 按运行载体/宿主筛选（`cli` / `desktop`[别名 `app`] / `t3` / `orca`[别名 `or`]），`-ai`（别名 `-engine` / `-agent`）按智能体内核筛选，均不区分大小写且支持逗号多选；
  - 传入任意 `-` 选项时默认按 `all` 全源执行（如 `asq -g`、`asq -host desktop -g`、`asq -s <id>`），冲突参数组合直接给出中文报错提示，既有位置参数全部兼容；
  - 全来源 `-AsJson` 输出在保留 `Source` 的基础上增量补充 `Engine` 与 `Host` 字段。
- Kimi Desktop 客户端会话与子智能体识别，来源标识为 `kimi-desktop`：
  - `asq kimi-desktop`（兼容 `km-desk` / `kimi-app`）单独筛选桌面端任务，`asq kimi` 与 `asq all` 同步纳入并在列表显示 `Source` 列；
  - 同步桌面端会话标题、运行状态与工作区路径，自动过滤标题生成辅助任务及已删残余记录；
  - 独立列出非空子智能体并接入既有 `--main-only` 过滤，详情与 `-AsJson` 补充 `ParentSessionId` 与 `IsSubagent` 字段。

## [2.2.0] - 2026-12-03

### Added（新增）

- Orca 桌面端托管会话识别，区分为 `or-cld` / `or-cdx` / `or-cdb` / `or-agy` / `or-kim`：
  - `asq orca`（简写 `asq or`）汇总查询 Orca 下全部会话，`asq all` 同步纳入；
  - 同步 Orca 界面标题与运行 `Status`，并保留子智能体归属、过滤未启动空页签。
- Kimi Code CLI 会话查询，支持 `asq kimi` 统计 6 桶 Token，并在详情提供 `kimi -S` 恢复命令。

### Changed（变更）

- 将托管来源 `Source` 统一规整为 `<2字母宿主>-<3字母CLI>` 简称（`t3-cld`、`t3-cdx`、`t3-cdb` 等）；外部脚本读取 `-AsJson` 结果时需同步改用新简称，命令输入继续兼容 `t3-claude` / `t3-codex` / `t3-cb` / `orca-*` 旧写法。
- 将被宿主接管的历史会话调整为按最新接管宿主归属（如 `or-cld`），并在详情及 `-AsJson` 的 `AdoptedFrom` 字段标注接管前身。

## [2.1.2] - 2026-12-03

### Added（新增）

- `t3-claude` 与 `t3-codex` 支持在列表、详情及 `-AsJson` 中展示 T3 Code 运行状态。

### Changed（变更）

- 统一全来源默认列表，均展示 `Status` 列并支持 `-HideStatus` 隐藏（原生无状态会话显示 `-`）。
- 调整 `asq claude` 列表的 `LastActivity` 精度为精确到秒，与其余来源保持一致。

### Fixed（修复）

- `asq codebuddy` 与 `asq t3-cb` 列表默认未展示 `Status` 列的问题。

## [2.1.1] - 2026-12-01

### Fixed（修复）

- `asq t3`、`asq all`、`asq agy`、`asq gemini`、`asq codex`、`asq claude` 等查询传入 `-Turns`、`-Requests`、`-HideStatus`、`-ActualCredits` 时列表未生效的问题，同时补齐 Codex 与 Claude 的轮次和请求数统计。
- 当前展示结果不含退化会话或未显示 `Tokens` 列时仍误报 Token 退化 `WARNING` 的问题，并在提示文案中明确归属 WorkBuddy。

## [2.1.0] - 2026-11-30

### Added（新增）

- 支持查询本机 CodeBuddy CLI 与 T3 Code 下的 CodeBuddy 历史会话，自动区分原生 `codebuddy` 与 T3 来源 `t3-cb`：
  - `asq codebuddy` 合并查询原生 `codebuddy` 与 `t3-cb` 会话，命中 T3 时首列自动以 `Source` 区分来源并优先显示 T3 界面标题；
  - `asq t3-cb` 单独筛选 T3 Code 下的 CodeBuddy 会话，`asq t3` 与 `asq all` 同步自动纳入；
  - 自动过滤无消息的空会话，支持 6 桶 Token、积分统计、`-s` / `-c` 详情、`-AsJson` 导出与 `codebuddy --resume` 恢复命令。

## [2.0.1] - 2026-11-30

### Fixed（修复）

- `Get-Command asq` 与 Windows 文件属性中 `asq.exe` 版本号显示为 `0.0.0.0` 的问题，现正确展示正式文件版本与产品信息。

## [2.0.0] - 2026-11-30

### Changed（变更）

- 运行载体切换为单文件可执行程序 `asq.exe`，不再依赖 PowerShell 7 与外部 Python；从 v1.x 升级时请将 `asq.exe` 放入 `PATH`，并从 PowerShell `$PROFILE` 移除对旧脚本 `session-profile-aliases.ps1` 的点加载行，避免旧函数遮蔽新版命令。
- 列表读取改为按文件指纹增量解析机制，日常查询仅重新解析有变动的会话文件，源文件目录保持严格只读。
- `asq claude` 与 `asq codex` 扩展为同时纳入对应 T3 Code 会话并在首列自动以 `Source` 区分 `claude` / `t3-claude`、`codex` / `t3-codex`，优先同步显示 T3 Code 界面标题。

### Removed（移除）

- PowerShell 脚本引擎 `asq.ps1` 与 Profile 包装脚本 `session-profile-aliases.ps1`，仍需旧脚本版请检出 `v1.7.5` 标签，新版本统一改用 `asq.exe`。

### Added（新增）

- 支持查询 Antigravity、T3 Code 与 Gemini CLI 的本机历史会话，覆盖全部常见命令入口：
  - `asq antigravity` 仅查询原生独立 Antigravity CLI 会话；
  - `asq agy` 合并查询原生 `antigravity` 与 T3 Code 下的 `t3-agy` 会话；
  - `asq t3` 汇总 T3 Code 下的全部会话，`asq t3-agy`、`asq t3-claude`、`asq t3-codex` 按智能体单独筛选；
  - `asq gemini` 查询 Google Gemini CLI 会话；
  - `asq all` 联合查询本机全部已安装客户端会话，首列自动显示 `Source` 区分来源。
- 支持按消耗排序与主会话筛选：`-o Tokens`、`-o Credits` 按用量降序排列，`-MainOnly`（或 `--main-only`）隐藏子智能体。
- `asq codex` 补齐 `-s` 单条会话详情查询，支持按完整编号、子串或列表缩略号反查。
- 本地派生增量缓存 `~/.asq/cache.db` 及维护命令：`asq cache status` 查看缓存状态、`asq cache rebuild` 清空重建、`--no-cache` 绕过缓存直扫源文件。

## [1.7.5] - 2026-11-24

### Added（新增）

- 查询结果末尾显示本次查询耗时，精确到毫秒；超过一分钟时补充显示分、秒。

### Changed（变更）

- 改进会话列表的读取机制，只加载本次要显示的会话内容，缩短列表加载等待。

## [1.7.4] - 2026-11-21

### Added（新增）

- 新增屏幕单次 200 条的显示上限，超过上限时提示改用 -AsJson 导出全部。

### Changed（变更）

- 优化查询结果条数行的显示，前后加尖括号并以青色高亮。
- 调整 Token 退化警告，移至输出末行、改为灰色，句末原文「不恒等式」改为「非精确值」。

## [1.7.3] - 2026-11-16

### Fixed（修复）

- 列表标题含 emoji 合成字符（如 `1️⃣`）时，按终端实际显示宽度计算列宽。

## [1.7.2] - 2026-11-09

### Changed（变更）

- 列表 Model 列宽按查询结果页的最长模型名自适应，上限沿用各来源（codex、claude、workbuddy）原有宽度，三个来源一致。
- 实际积分（原 ActualCredits）列表头改为 `ACredits`。

## [1.7.1] - 2026-11-09

### Added（新增）

- 新增查询结果条数统计，列表与 `-c` 视图上、下各显示一行「共 M 条会话，本次列出 N 条」。
- 新增按列表缩略号查看会话详情，`-s` 支持直接输入列表上的编号。

### Changed（变更）

- 列表会话编号改为普通会话显示前 8 位，子智能体显示 `ag-` 加 6 位（如 `ag-2046da`）。

## [1.7.0] - 2026-11-03

### Added（新增）

- 参数写错时输出中文提示，替代原英文报错：
  - 参数缺少取值：提示该参数后面需要一个值，并给出示例写法；
  - 同一参数以不同大小写或缩写重复出现：提示二者为同一参数，只写一次即可；
  - 参数名不存在：提示最接近的正确参数名；
  - 参数取值超出允许范围：列出允许的取值。
  - 提示末尾附「运行 asq -h 查看完整参数说明」，退出码为 1。
- WorkBuddy 列表的 `-Credits` 与 `-ActualCredits` 可同时使用：并排显示两列，`Credits` 在左、`ActualCredits` 在右；只带其中一个时行为不变。

### Fixed（修复）

- 修复 WorkBuddy 积分列对「无积分记账条目」会话显示 `-` 的问题。
  - 修复前：会话有会话日志、但平台未生成积分记账条目（如全部请求使用免积分模型）时，列表与详情的积分列显示 `-`，与「无记录」不可区分。
  - 修复后：此类会话显示 `0.00`；子智能体行与无会话日志的会话仍显示 `-`；`-AsJson` 输出不变（无记录仍为 `null`）。

## [1.6.1] - 2026-11-02

### Fixed（修复）

- 修复子智能体 Model 列缺少 BYOK 标识的问题。
  - 修复前：同一模型下，主会话显示 BYOK:<模型名>，子智能体仅显示 <模型名>。
  - 修复后：子智能体与主会话显示一致，均显示 BYOK:<模型名>。

## [1.6.0] - 2026-10-29

### Added（新增）

- 新增 WorkBuddy 实际积分口径：
  - 列表新增 `-ActualCredits` 开关：带上后积分列切换为实际积分（列头 `ActualCredits`），子智能体行显示实际数值，不再为 `-`；
  - `-s` / `-c` 详情视图并列显示 `Credits`（显示积分）与 `ActualCredits`（实际积分）两行；
  - `-AsJson` 输出新增 `ActualCredits` 字段，原 `Credits` 字段含义不变。
- 新增 `-FullSessionId` 开关：列表显示完整会话编号，codex / claude / workbuddy 三数据源生效；不带时保持缩略显示。

### Changed（变更）

- 详情视图（`-s` / `-c`）的 token 子字段由纯缩进改为树形连接线前缀（`├─` / `└─`），末项为 `└─`。
- WorkBuddy 积分说明统一为「显示积分 / 实际积分」两个概念：显示积分为 WorkBuddy 界面口径，会话派发的子智能体消耗合并计入该会话名下；实际积分为该会话自身每次请求扣费逐条相加的总数，子智能体单独成行、各算各的。

### Fixed（修复）

- 修复详情视图 `CacheWriteTokens` 行数值右移两列、个位与其他行不对齐的问题。

## [1.5.1] - 2026-10-26

### Added（新增）

- 新增 WorkBuddy 会话的 Turns（轮次）与 Requests（请求数）统计：
  - `-s` / `-c` 详情视图与 `-AsJson` 输出恒含；
  - 列表新增 `-Turns` / `-Requests` 可选列开关（默认隐藏）。

### Changed（变更）

- WorkBuddy 自定义模型在列表与详情视图显示为 `BYOK:<模型名>`（原 `custom-local:<模型名>`）；`-AsJson` 输出保持原值。
- 详情视图（`-s` / `-c`）的 token 子字段缩进为 Tokens 的从属项，全部数字右对齐，Credits 与 Tokens 字段组相邻（三数据源同步）。
- 列表数字列宽按当前页内容自适应（WorkBuddy 的 Tokens / Credits / Turns / Requests 列与 codex / claude 的 Tokens 列）。

## [1.5.0] - 2026-10-19

### Added（新增）

- 新增 WorkBuddy 子智能体的状态派生，列表与详情可见其运行状态。

### Fixed（修复）

- 修复 WorkBuddy 子智能体的 Model 列恒为空的问题。
- 修复会话标题含 ① 等符号时列表各列错位的问题。

## [1.4.3] - 2026-10-10

### Changed（变更）

- 列表态的 SessionId 由完整编号改为缩略显示：前 2 个字符 + `**` + 后 6 个字符，占 10 个字符位。`-c` / `-s` 详情与 `-AsJson` 输出仍为完整编号。
- 列表态的 WorkspacePath 列加宽。
- `-s` 支持按 SessionId 子串模糊匹配：先按完整编号精确匹配，未命中则按子串匹配，命中多条时逐条输出详情。

### Fixed（修复）

- 修复工作区路径中混用 `\` 与 `/` 的问题，统一为 Windows 路径分隔符。

## [1.4.2] - 2026-10-08

### Fixed（修复）

- 修复 Codex 会话的中文标题与项目路径可能被改错的问题。
- 修复 WorkBuddy 列表在 Token 数据退化时不提示的问题。
- 修复 Claude 恢复命令在会话编号含空格或特殊符号时不可执行的问题。

### Changed（变更）

- Claude 恢复命令中的会话编号改为单引号包裹。

## [1.4.1] - 2026-09-21

### Changed（变更）

- WorkBuddy 会话标题改为多级回退取值：人工重命名 → AI 更新标题 → 会话库标题 → 首条用户消息。

### Fixed（修复）

- 修复子智能体会话标题显示为一串标识符的问题，改为显示会话标题。

## [1.4.0] - 2026-09-18

### Added（新增）

- WorkBuddy 列表新增 `Status` 列，展示会话状态（`completed` / `working` / `archived` / `error` 等，原样输出）；该列默认显示。
- 新增三个列表可选列开关：`-HideStatus` 关闭 `Status` 列，`-Tokens` / `-Credits` 分别打开对应的可选列。

### Changed（变更）

- WorkBuddy 列表默认隐藏 `Tokens` 与 `Credits` 两列。需要这两列时用 `-Tokens` / `-Credits` 打开。
- 三个可选列开关仅作用于 workbuddy 列表渲染；`-s` / `-c` 详情视图与 `-AsJson` 输出恒为全字段，不受影响；对 codex / claude 源无效（静默忽略）。

## [1.3.0] - 2026-09-17

### Added（新增）

- 新增 WorkBuddy 积分消耗（`Credits`）查询与统计展示：会话列表、`-c` / `-s` 详情与 `-AsJson` 输出均展示会话积分消耗合计，无积分数据以 `-`（JSON 为 `null`）表示。

## [1.2.1] - 2026-09-10

### Fixed（修复）

- 澄清 `-d` / `-WithinDays` 非法值的报错文案（2026-09-10）：原「…，收到「abc」。」的双层中文引号易被误读为标记或指令，改为「…；本次输入：abc。」；并为关键字补充中文释义（`week` 本周周一起、`month` 本月 1 号起），同时把「天数 < 1」一支的措辞与「非法值」一支统一。仅影响提示文案，参数行为与退出码（exit 1）不变。

## [1.2.0] - 2026-09-09

### Added（新增）

- 新增通用选项 `-d` / `-WithinDays <N|Nd|关键字>`（2026-09-09）：按会话「最后活动时间（LastActivity）」筛选，如「今日活动的会话」。三数据源（codex / claude / workbuddy）均可用，作用于列表视图（默认列表、`-c`、`-AsJson`），对 `-s` 单会话详情视图不适用。
  - 口径：`today` = 今日（自然日 00:00 起）；`yesterday` = 昨日；`week` = 本周（自然周，本周一 00:00 起，周一为一周之首）；`month` = 本月（自然月，1 号 00:00 起）；数字 `7`/`7d`/`N`/`Nd` = 滚动近 N 天。时间窗口均按本地时间计算。
  - 与既有筛选正交：与路径/`-g`、`-q`/`-t` 检索、`-Type`、`-SortBy`、`-Limit` 组合使用；筛选在排序与条数截断之前执行。
  - 容错：非数字/关键字、小于 1 的天数统一中文报错并 exit 1；空结果走既有人话兜底并回显时间筛选条件。
  - 边界：LastActivity 为「时间未知」（MinValue 哨兵）的会话一律不命中。
- 新增本地测试覆盖（`tests/` 不随开源发布）：按运行当天动态生成自然日/周/月边界锚点会话，断言 today / yesterday / week / month / 滚动 N 的包含与排除，及非法输入的 exit 1 与中文报错。

## [1.1.2] - 2026-09-07

### Fixed（修复）

- 采纳外部贡献者 [@liyangbing](https://github.com/liyangbing) 的路径匹配修复（社区 [PR #1](https://github.com/iuuunlyk/AgentSessionQuery/pull/1)，pull request，拉取请求）：`-IncludeSubdirectories` 过滤原硬编码 Windows 反斜杠 `\`，改为以 `[System.IO.Path]::DirectorySeparatorChar` 对当前工作区与会话工作区路径做平台无关归一化（兼容 `AltDirectorySeparatorChar`），使 `-r` 目录分隔符处理更健壮。**注意**：asq 仍仅面向 Windows 设计（见 README「开发者说明」），本 PR 属防御性加固，不表示已支持 macOS / Linux。

### Changed（变更）

- 版本号改为单一真源：新增 `$ScriptVersion` 变量（当前 `v1.1.2`），`asq -h` 帮助文本的 `-v` 说明与 `-v` / `-Version` 输出均引用该变量；发版时仅改一处即可，消除此前三处硬编码版本字面易遗漏的问题。`asq -v` 现输出 `v1.1.2`。
- 明确运行平台定向（Windows）：README 新增「操作系统」环境要求、「开发者说明」节与「已知限制」条目，明确 asq 仅面向 Windows 设计，macOS / Linux 不在支持范围；[PR #1](https://github.com/iuuunlyk/AgentSessionQuery/pull/1)（pull request，拉取请求）的路径分隔符归一化属防御性加固，不表示已支持上述平台。

## [1.1.0] - 2026-09-03

### Changed（变更）

- 重构 `asq -h` 帮助文本与来源/条数错误提示（2026-09-03）：帮助顶部新增用法概要行 `asq <codex|claude|workbuddy> [选项]` 并点明「来源是唯一必填项」，正文按「查询来源 → 通用选项 → 来源专属选项」分节、示例精简；缺失/非法来源与条数非数字的错误提示改为带正确写法与 `asq -h` 指引的文案（替换原「详见 帮助查看参数使用介绍」的生硬措辞）。`-h` / `-?` / `--help` 行为不变，仍显示同一套总帮助。
- Claude 查询链路输出字段 `ModelId` 统一为 `Model`（2026-09-03）：列表列名、`-c` / `-s` 详情标签与 `-AsJson` 键名均改为 `Model`，与 codex / workbuddy 两数据源列名一致（值为每会话最后实际跑的真实模型，含义不变）。
- `-SortBy` 取值收敛为 `LastActivity` / `WorkspacePath` 两值（2026-09-03）：移除历史别名 `time` / `path` / `cwd`（曾用旧值的调用需改用规范名），`-o` 短参数与默认值（LastActivity）不变。

### Removed（移除）

- 退役三个旧子命令 `codex-sessions` / `claude-sessions` / `workbuddy-sessions` 及其 wrapper 脚本 `codex-sessions.ps1` / `claude-sessions.ps1` / `workbuddy-sessions.ps1`（2026-09-03）：`session-profile-aliases.ps1` 仅注册统一命令 `asq`，查询一律使用 `asq codex|claude|workbuddy [选项]`（来源位置参数）或 `asq -Source <来源> [选项]`。

### Fixed（修复）

- 修正 `asq.ps1` 头部版本注释：由 `v0.2.4` 改为 `v1.0.0`，与 `--version` / `-v` 实际输出一致（v1.0.0 起 `--version` 即输出 `v1.0.0`）。属注释修正，不影响运行行为与版本输出。

## [1.0.0] - 2026-09-01

### Added（新增）

- 首次对公开发布 AgentsSessionQuery（asq）统一会话查询工具套件：整合 `codex-sessions` / `claude-sessions` / `workbuddy-sessions` 三条命令，并提供统一入口 `asq`（Agents Sessions Query）。
- 三条命令均支持：列表与模糊检索（`-q` / `-t`）、模型展示、可恢复命令（`-c` / `-s`）、脚本化 JSON 输出（`-AsJson`）、Token 统计（6 字段，与 token-monitor / tokscale 口径对齐）与三态数据源检测（未安装 / 已装未用 / 已用）。
- 统一命令 `asq`：以 `-Source codex|claude|workbuddy` 或来源位置参数（如 `asq codex -g`）查询；`-v` / `-Version` 显示版本号。
- `session-profile-aliases.ps1`：将三条命令注册为 PowerShell Profile 同名函数，新开终端即可直接使用。

[1.3.0]: https://github.com/iuuunlyk/AgentSessionQuery/releases/tag/v1.3.0
[1.2.1]: https://github.com/iuuunlyk/AgentSessionQuery/releases/tag/v1.2.1
[1.2.0]: https://github.com/iuuunlyk/AgentSessionQuery/releases/tag/v1.2.0
[1.1.2]: https://github.com/iuuunlyk/AgentSessionQuery/releases/tag/v1.1.2
[1.1.0]: https://github.com/iuuunlyk/AgentSessionQuery/releases/tag/v1.1.0
[1.0.0]: https://github.com/iuuunlyk/AgentSessionQuery/releases/tag/v1.0.0
