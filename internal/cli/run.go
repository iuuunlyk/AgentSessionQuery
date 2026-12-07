package cli

import (
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/agy"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/claude"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/codebuddy"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/codex"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/gemini"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/kimi"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/workbuddy"
	"github.com/iuuunlyk/AgentSessionQuery/internal/index"
	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
)

// Run executes the CLI command and returns the process exit code.
func Run(rawArgs []string, stdout, stderr io.Writer) int {
	startTime := time.Now()
	showElapsed := false
	defer func() {
		if showElapsed {
			writeElapsed(stdout, time.Since(startTime))
		}
	}()

	opts, err := ParseArgs(rawArgs, startTime)
	if err != nil {
		fmt.Fprintln(stdout, err.Error())
		return 1
	}

	if opts.Help {
		fmt.Fprint(stdout, HelpText())
		return 0
	}
	if opts.Version {
		fmt.Fprintf(stdout, "asq %s\n", AppVersion)
		return 0
	}

	if opts.Subcommand == "cache" {
		return runCacheCommand(opts, stdout, stderr)
	}

	// Parameter validation passed -> enable elapsed footer for screen views
	showElapsed = !opts.AsJson

	// Open derived SQLite cache unless --no-cache
	var cacheStore *index.Store
	if !opts.NoCache {
		if s, err := index.Open(opts.CachePath); err == nil {
			cacheStore = s
			defer cacheStore.Close()
		}
	}

	// Resolve source adapters
	var targetAdapters []adapter.Adapter
	var sourceFilter func(string) bool
	var emptyTargetLabel string
	switch opts.Source {
	case model.SourceCodex:
		targetAdapters = []adapter.Adapter{codex.New()}
	case model.SourceClaude:
		targetAdapters = []adapter.Adapter{claude.New()}
	case model.SourceWorkBuddy:
		targetAdapters = []adapter.Adapter{workbuddy.New()}
	case model.SourceCodeBuddy:
		targetAdapters = []adapter.Adapter{codebuddy.New()}
	case model.SourceAgy:
		targetAdapters = []adapter.Adapter{agy.New()}
	case model.SourceAntigravity:
		targetAdapters = []adapter.Adapter{agy.NewNativeOnly()}
		sourceFilter = func(s string) bool { return s == model.SourceAntigravity }
		emptyTargetLabel = "Antigravity"
	case model.SourceT3Agy:
		targetAdapters = []adapter.Adapter{agy.NewT3Only()}
		sourceFilter = func(s string) bool { return s == model.SourceT3Agy }
		emptyTargetLabel = "T3 Code (Antigravity)"
	case model.SourceT3Claude:
		targetAdapters = []adapter.Adapter{claude.New()}
		sourceFilter = func(s string) bool { return s == model.SourceT3Claude }
		emptyTargetLabel = "T3 Code (Claude)"
	case model.SourceT3Codex:
		targetAdapters = []adapter.Adapter{codex.New()}
		sourceFilter = func(s string) bool { return s == model.SourceT3Codex }
		emptyTargetLabel = "T3 Code (Codex)"
	case model.SourceT3CB:
		targetAdapters = []adapter.Adapter{codebuddy.New()}
		sourceFilter = func(s string) bool { return s == model.SourceT3CB }
		emptyTargetLabel = "T3 Code (CodeBuddy)"
	case model.SourceT3Kimi:
		targetAdapters = []adapter.Adapter{kimi.NewCLIOnly()}
		sourceFilter = func(s string) bool { return s == model.SourceT3Kimi }
		emptyTargetLabel = "T3 Code (Kimi)"
	case model.SourceT3:
		targetAdapters = []adapter.Adapter{agy.NewT3Only(), claude.New(), codex.New(), codebuddy.New(), kimi.NewCLIOnly()}
		sourceFilter = model.IsT3Source
		emptyTargetLabel = "T3 Code"
	case model.SourceOrcaAgy:
		targetAdapters = []adapter.Adapter{agy.NewOrcaOnly()}
		sourceFilter = func(s string) bool { return s == model.SourceOrcaAgy }
		emptyTargetLabel = "Orca (Antigravity)"
	case model.SourceOrcaClaude:
		targetAdapters = []adapter.Adapter{claude.New()}
		sourceFilter = func(s string) bool { return s == model.SourceOrcaClaude }
		emptyTargetLabel = "Orca (Claude)"
	case model.SourceOrcaCodex:
		targetAdapters = []adapter.Adapter{codex.New()}
		sourceFilter = func(s string) bool { return s == model.SourceOrcaCodex }
		emptyTargetLabel = "Orca (Codex)"
	case model.SourceOrcaCB:
		targetAdapters = []adapter.Adapter{codebuddy.New()}
		sourceFilter = func(s string) bool { return s == model.SourceOrcaCB }
		emptyTargetLabel = "Orca (CodeBuddy)"
	case model.SourceOrcaKimi:
		targetAdapters = []adapter.Adapter{kimi.NewCLIOnly()}
		sourceFilter = func(s string) bool { return s == model.SourceOrcaKimi }
		emptyTargetLabel = "Orca (Kimi)"
	case model.SourceOrca:
		targetAdapters = []adapter.Adapter{agy.NewOrcaOnly(), claude.New(), codex.New(), codebuddy.New(), kimi.NewCLIOnly()}
		sourceFilter = model.IsOrcaSource
		emptyTargetLabel = "Orca"
	case model.SourceKimi:
		targetAdapters = []adapter.Adapter{kimi.New()}
	case model.SourceKimiDesktop:
		targetAdapters = []adapter.Adapter{kimi.NewDesktopOnly()}
		sourceFilter = func(s string) bool { return s == model.SourceKimiDesktop }
		emptyTargetLabel = "Kimi Desktop"
	case model.SourceGemini:
		targetAdapters = []adapter.Adapter{gemini.New()}
	case model.SourceAll:
		targetAdapters = []adapter.Adapter{codex.New(), claude.New(), workbuddy.New(), codebuddy.New(), agy.New(), kimi.New(), gemini.New()}
	}

	// Collect concurrently across sources (1 source = direct; multi-source = parallel goroutines)
	type collectOut struct {
		res adapter.CollectResult
		err error
	}
	results := make([]collectOut, len(targetAdapters))
	if len(targetAdapters) == 1 {
		res, err := targetAdapters[0].Collect(adapter.CollectOptions{
			RootPath: opts.RootPath,
			DbPath:   opts.DbPath,
			Cache:    cacheStore,
			NoCache:  opts.NoCache,
		})
		results[0] = collectOut{res: res, err: err}
	} else {
		var wg sync.WaitGroup
		for i, adp := range targetAdapters {
			wg.Add(1)
			go func(idx int, a adapter.Adapter) {
				defer wg.Done()
				res, err := a.Collect(adapter.CollectOptions{
					Cache:   cacheStore,
					NoCache: opts.NoCache,
				})
				results[idx] = collectOut{res: res, err: err}
			}(i, adp)
		}
		wg.Wait()
	}

	var allSessions []model.Session
	var anyExists bool
	for _, r := range results {
		if r.err != nil {
			if len(targetAdapters) == 1 {
				fmt.Fprintln(stderr, r.err.Error())
				return 1
			}
			continue
		}
		if r.res.Health.Exists {
			anyExists = true
		}
		if sourceFilter != nil {
			for _, s := range r.res.Sessions {
				if sourceFilter(s.Source) {
					allSessions = append(allSessions, s)
				}
			}
		} else {
			allSessions = append(allSessions, r.res.Sessions...)
		}
	}

	// Three-state source detection (exit 0 on missing or empty data dir)
	if len(allSessions) == 0 {
		if len(targetAdapters) == 1 {
			h := results[0].res.Health
			label := h.Label
			if emptyTargetLabel != "" {
				label = emptyTargetLabel
			}
			if !h.Exists {
				fmt.Fprintf(stdout, "未检测到 %s 数据目录（%s），可能未安装或数据位于其他路径（可用 -RootPath/-DbPath 指定）。\n", label, h.DataDir)
			} else {
				fmt.Fprintf(stdout, "已检测到 %s 数据目录（%s），但未检索到任何 session 记录（可能尚未产生会话）。\n", label, h.DataDir)
			}
		} else {
			if !anyExists {
				if emptyTargetLabel != "" {
					fmt.Fprintf(stdout, "未检测到任何已安装的 %s 数据目录。\n", emptyTargetLabel)
				} else {
					fmt.Fprintln(stdout, "未检测到任何已安装的本地会话数据目录。")
				}
			} else {
				if emptyTargetLabel != "" {
					fmt.Fprintf(stdout, "已检测到本地数据目录，但未检索到任何 %s session 记录。\n", emptyTargetLabel)
				} else {
					fmt.Fprintln(stdout, "已检测到本地数据目录，但未检索到任何 session 记录。")
				}
			}
		}
		return 0
	}

	// Resolve workspace path cleanly
	currentWS := opts.WorkspacePath
	if abs, err := filepath.Abs(currentWS); err == nil {
		currentWS = abs
	}
	currentWS = strings.TrimRight(model.NormalizeWindowsPath(currentWS), `\`)

	screenCap := ScreenLimit
	if opts.AsJson {
		screenCap = 0
	}

	spec := model.QuerySpec{
		Sources:               []string{opts.Source},
		Global:                opts.Global,
		IncludeSubdirectories: opts.IncludeSubdirectories,
		WorkspacePath:         currentWS,
		Query:                 opts.SessionIDLike,
		TitleLike:             opts.TitleLike,
		SessionID:             opts.SessionID,
		TypeFilter:            opts.TypeFilter,
		WithinStart:           opts.WithinStart,
		WithinEnd:             opts.WithinEnd,
		MainOnly:              opts.MainOnly,
		SortBy:                opts.SortBy,
		Limit:                 opts.Limit,
		NoCache:               opts.NoCache,
	}

	qres := index.FilterAndSort(allSessions, spec, screenCap)

	// Single-session detail view (-s): now supported for ALL sources including Codex & all!
	if strings.TrimSpace(opts.SessionID) != "" {
		if len(qres.Sessions) == 0 {
			fmt.Fprintf(stdout, "未找到会话: %s\n", opts.SessionID)
			writeTokenFallbackWarning(stdout, qres.TokenFallbackWarning)
			return 0
		}
		if opts.AsJson {
			if err := RenderJSON(stdout, opts.Source, qres.Sessions); err != nil {
				fmt.Fprintln(stderr, err.Error())
				return 1
			}
			if qres.TokenFallbackWarning {
				writeTokenFallbackWarning(stderr, true)
			}
			return 0
		}
		for _, s := range qres.Sessions {
			writeDetailItem(stdout, s, opts.Source == model.SourceAll || opts.Source == model.SourceT3 || opts.Source == model.SourceOrca)
		}
		fmt.Fprintln(stdout, strings.Repeat("-", 80))
		writeTokenFallbackWarning(stdout, qres.TokenFallbackWarning)
		return 0
	}

	searchScope := fmt.Sprintf("当前路径: %s", currentWS)
	if opts.Global {
		searchScope = "全局"
	} else if opts.IncludeSubdirectories {
		searchScope = fmt.Sprintf("当前路径及子目录: %s", currentWS)
	}

	hasQuery := strings.TrimSpace(opts.SessionIDLike) != ""
	hasTitle := strings.TrimSpace(opts.TitleLike) != ""
	hasType := strings.TrimSpace(opts.TypeFilter) != ""
	hasWithin := opts.WithinStart != nil || opts.WithinEnd != nil
	hasAnyQuery := hasQuery || hasTitle || hasType || hasWithin || opts.MainOnly

	// JSON export channel
	if opts.AsJson {
		if err := RenderJSON(stdout, opts.Source, qres.Sessions); err != nil {
			fmt.Fprintln(stderr, err.Error())
			return 1
		}
		if qres.TokenFallbackWarning {
			writeTokenFallbackWarning(stderr, true)
		}
		return 0
	}

	// Empty match message
	if len(qres.Sessions) == 0 {
		if hasAnyQuery || opts.ShowCommands || !opts.Global {
			fmt.Fprintf(stdout, "检索范围: %s\n", searchScope)
			fmt.Fprintln(stdout, "未匹配到 session。")
			if hasQuery {
				fmt.Fprintf(stdout, "检索词: %s\n", opts.SessionIDLike)
			}
			if hasTitle {
				fmt.Fprintf(stdout, "标题检索词: %s\n", opts.TitleLike)
			}
			if hasType {
				fmt.Fprintf(stdout, "类型筛选: %s\n", opts.TypeFilter)
			}
			if hasWithin {
				fmt.Fprintf(stdout, "时间筛选: 最后活动时间在 %s\n", opts.WithinDaysRaw)
			}
			if hasQuery || hasTitle {
				if opts.Global {
					fmt.Fprintln(stdout, "建议：尝试缩短关键词，或改用更稳定的 Title 片段。")
				} else {
					fmt.Fprintln(stdout, "建议：尝试缩短关键词，或加 -g 在全局 session 中检索。")
				}
			} else if hasWithin {
				fmt.Fprintln(stdout, "建议：放宽时间范围（如 -d week / -d month）；当前路径下无结果时可加 -g 在全局 session 中检索。")
			} else if !opts.Global {
				fmt.Fprintln(stdout, "建议：当前路径下无历史会话，可加 -g 查看全局会话或 -r 包含子目录。")
			}
		}
		writeTokenFallbackWarning(stdout, qres.TokenFallbackWarning)
		return 0
	}

	// Top result count banner
	writeResultCount(stdout, len(qres.Sessions), qres.MatchedCount)

	if opts.ShowCommands {
		if hasAnyQuery {
			fmt.Fprintf(stdout, "检索范围: %s\n", searchScope)
		}
		for _, s := range qres.Sessions {
			writeDetailItem(stdout, s, opts.Source == model.SourceAll || opts.Source == model.SourceT3 || opts.Source == model.SourceOrca)
		}
		fmt.Fprintln(stdout, strings.Repeat("-", 80))
		writeResultCount(stdout, len(qres.Sessions), qres.MatchedCount)
		writeTokenFallbackWarning(stdout, qres.TokenFallbackWarning)
		return 0
	}

	RenderTable(stdout, opts, qres.Sessions, searchScope, hasAnyQuery)
	writeResultCount(stdout, len(qres.Sessions), qres.MatchedCount)
	if opts.Source != model.SourceWorkBuddy || opts.Tokens || strings.EqualFold(opts.SortBy, "tokens") {
		writeTokenFallbackWarning(stdout, qres.TokenFallbackWarning)
	}
	return 0
}

func runCacheCommand(opts *Options, stdout, stderr io.Writer) int {
	store, err := index.Open(opts.CachePath)
	if err != nil {
		fmt.Fprintf(stderr, "打开本地索引缓存失败：%v\n", err)
		return 1
	}
	defer store.Close()

	switch opts.CacheOp {
	case "rebuild", "clear":
		if err := store.Clear(); err != nil {
			fmt.Fprintf(stderr, "清空本地索引缓存失败：%v\n", err)
			return 1
		}
		if opts.CacheOp == "clear" {
			fmt.Fprintf(stdout, "已清空本地索引缓存：%s\n", store.Path())
			return 0
		}
		// Rebuild across all 3 default sources immediately
		t0 := time.Now()
		adapters := []adapter.Adapter{codex.New(), claude.New(), workbuddy.New(), codebuddy.New(), agy.New(), kimi.New(), gemini.New()}
		totalFiles := 0
		for _, adp := range adapters {
			res, err := adp.Collect(adapter.CollectOptions{Cache: store})
			if err != nil {
				fmt.Fprintf(stdout, "  %-10s 失败: %v\n", adp.Name(), err)
				continue
			}
			totalFiles += res.CacheUpdated
			fmt.Fprintf(stdout, "  %-10s 已索引 %d 条会话（解析 %d 个文件）\n", adp.Name(), len(res.Sessions), res.CacheUpdated)
		}
		fmt.Fprintf(stdout, "缓存重建完成（共解析 %d 个文件，耗时 %.3f秒）：%s\n", totalFiles, time.Since(t0).Seconds(), store.Path())
		return 0
	default: // status
		rows, dbSize, err := store.Status()
		if err != nil {
			fmt.Fprintf(stderr, "读取缓存状态失败：%v\n", err)
			return 1
		}
		fmt.Fprintf(stdout, "缓存路径: %s\n", store.Path())
		fmt.Fprintf(stdout, "文件大小: %.1f KB\n", float64(dbSize)/1024.0)
		if len(rows) == 0 {
			fmt.Fprintln(stdout, "缓存记录: 0（尚未建立索引，首次查询或运行 asq cache rebuild 将自动构建）")
			return 0
		}
		for _, r := range rows {
			fmt.Fprintf(stdout, "  %-10s %5d 个文件  更新于 %s  (%s)\n", r.Source, r.FileCount, r.UpdatedAt.Format("2006-01-02 15:04:05"), r.RootKey)
		}
		return 0
	}
}
