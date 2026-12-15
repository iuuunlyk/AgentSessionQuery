# 版本登记表（VERSION_MAP）

记录本仓库对外公开产物中所有携带版本号的落位点；定版前逐项同步当前值并执行查漏命令，确认无旧版本号与 `+dev` 残留后再打 tag。

| 文件路径 | 位置说明 | 当前值 |
| --- | --- | --- |
| `internal/cli/args.go` | `const AppVersion`（`-v` / `-h` 及构建自动嵌入 PE 版本资源真源） | `v2.6.1` |
| `README.md` | 顶部当前版本说明及升级验证输出示例 | `v2.6.1` |
| `README.en.md` | 顶部当前版本说明及安装验证输出示例 | `v2.6.1` |
| `CHANGELOG.md` | 最新正式版本节标题 | `2.6.1` |

## 定版前查漏命令（仓库根目录执行）

```powershell
# 将 2\.6\.0 替换为上一发布版本号（点号转义）
git grep -nE '2\.6\.0|\+dev|-dev' -- ':!CHANGELOG.md' ':!docs/v*-release-notes.md' ':!docs/VERSION_MAP.md' ':!README.md' ':!README.en.md'
git grep -nE '2\.6\.0|\+dev|-dev' -- 'README.md' 'README.en.md'
```

判据：表内所有落位点已替换为新版本号，且公开源码与 `README.md` / `README.en.md` 中旧版本号与 `+dev` / `-dev` 残留归零（`README.md` 与 `README.en.md` 中指引历史回退 `v1.7.5` 标签的说明属白名单）。
