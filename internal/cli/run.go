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

	// Resolve source adapters dynamically from orthogonal (Engines x Hosts) intersection
	allowedSources := make(map[string]bool)
	engineSet := toStringSet(opts.Engines)
	hostSet := toStringSet(opts.Hosts)
	for _, cs := range model.AllConcreteSources {
		if engineSet[model.SourceEngine(cs)] && hostSet[model.SourceHost(cs)] {
			allowedSources[cs] = true
		}
	}

	var targetAdapters []adapter.Adapter
	if allowedSources[model.SourceCodex] || allowedSources[model.SourceT3Codex] || allowedSources[model.SourceOrcaCodex] || allowedSources[model.SourceMiraCodex] || allowedSources[model.SourceKettuCodex] {
		targetAdapters = append(targetAdapters, codex.New())
	}
	if allowedSources[model.SourceClaude] || allowedSources[model.SourceT3Claude] || allowedSources[model.SourceOrcaClaude] || allowedSources[model.SourceMiraClaude] || allowedSources[model.SourceKettuClaude] {
		targetAdapters = append(targetAdapters, claude.New())
	}
	if allowedSources[model.SourceWorkBuddy] {
		targetAdapters = append(targetAdapters, workbuddy.New())
	}
	if allowedSources[model.SourceCodeBuddy] || allowedSources[model.SourceT3CB] || allowedSources[model.SourceOrcaCB] || allowedSources[model.SourceKettuCB] {
		targetAdapters = append(targetAdapters, codebuddy.New())
	}
	{
		wantNat := allowedSources[model.SourceAntigravity]
		wantDesktop := allowedSources[model.SourceAgyDesktop]
		wantT3 := allowedSources[model.SourceT3Agy]
		wantOrca := allowedSources[model.SourceOrcaAgy]
		wantMira := allowedSources[model.SourceMiraAgy]
		wantKettu := allowedSources[model.SourceKettuAgy]
		switch {
		case wantNat && !wantDesktop && !wantT3 && !wantOrca && !wantMira && !wantKettu:
			targetAdapters = append(targetAdapters, agy.NewNativeOnly())
		case !wantNat && wantDesktop && !wantT3 && !wantOrca && !wantMira && !wantKettu:
			targetAdapters = append(targetAdapters, agy.NewDesktopOnly())
		case !wantNat && !wantDesktop && wantT3 && !wantOrca && !wantMira && !wantKettu:
			targetAdapters = append(targetAdapters, agy.NewT3Only())
		case !wantNat && !wantDesktop && !wantT3 && wantOrca && !wantMira && !wantKettu && strings.TrimSpace(opts.SessionID) == "":
			targetAdapters = append(targetAdapters, agy.NewOrcaOnly())
		case !wantNat && !wantDesktop && !wantT3 && !wantOrca && wantMira && !wantKettu:
			targetAdapters = append(targetAdapters, agy.NewMiraOnly())
		case wantNat || wantDesktop || wantT3 || wantOrca || wantMira || wantKettu:
			targetAdapters = append(targetAdapters, agy.New())
		}
	}
	{
		wantCLI := allowedSources[model.SourceKimi] || allowedSources[model.SourceT3Kimi] || allowedSources[model.SourceOrcaKimi] || allowedSources[model.SourceMiraKimi] || allowedSources[model.SourceKettuKimi]
		wantDesktop := allowedSources[model.SourceKimiDesktop]
		switch {
		case wantCLI && !wantDesktop:
			targetAdapters = append(targetAdapters, kimi.NewCLIOnly())
		case !wantCLI && wantDesktop:
			targetAdapters = append(targetAdapters, kimi.NewDesktopOnly())
		case wantCLI && wantDesktop:
			targetAdapters = append(targetAdapters, kimi.New())
		}
	}
	if allowedSources[model.SourceGemini] {
		targetAdapters = append(targetAdapters, gemini.New())
	}

	var sourceFilter func(string) bool
	if len(allowedSources) < len(model.AllConcreteSources) {
		sourceFilter = func(s string) bool { return allowedSources[s] }
	}
	emptyTargetLabel := resolveEmptyTargetLabel(opts)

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
		for _, s := range r.res.Sessions {
			if sourceFilter != nil && !sourceFilter(s.Source) {
				if !(strings.TrimSpace(opts.SessionID) != "" && hostSet[model.HostOrca] && s.OrcaSessionID != "") {
					if !(strings.TrimSpace(opts.SessionID) != "" && hostSet[model.HostKettu] && s.KettuSessionID != "") {
						continue
					}
				}
			}
			s.Engine = model.SessionEngine(s)
			s.Host = model.SessionHost(s)
			allSessions = append(allSessions, s)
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
		Engines:               opts.Engines,
		Hosts:                 opts.Hosts,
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

	// Single-session detail view (-s): supports underlying SessionId AND OrcaSessionId logical chain lookup!
	if strings.TrimSpace(opts.SessionID) != "" {
		if len(qres.Sessions) == 0 {
			if kchains := BuildKettuChains(allSessions, opts.SessionID); len(kchains) > 0 {
				if opts.AsJson {
					if err := RenderKettuChainsJSON(stdout, kchains); err != nil {
						fmt.Fprintln(stderr, err.Error())
						return 1
					}
					return 0
				}
				RenderKettuChains(stdout, kchains, opts.FullSessionID)
				return 0
			}
			chains := BuildOrcaChains(allSessions, opts.SessionID)
			if len(chains) > 0 {
				if opts.AsJson {
					if err := RenderOrcaChainsJSON(stdout, chains); err != nil {
						fmt.Fprintln(stderr, err.Error())
						return 1
					}
					return 0
				}
				RenderOrcaChains(stdout, chains, opts.FullSessionID)
				return 0
			}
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
		showSrc := opts.Source == model.SourceAll || opts.Source == model.SourceSh || opts.Source == model.SourceApp || opts.Source == model.SourceT3 || opts.Source == model.SourceOrca || opts.Source == model.SourceMira || opts.Source == model.SourceKettu
		for _, s := range qres.Sessions {
			writeDetailItem(stdout, s, showSrc, opts.NativeTitle)
		}
		writeDetailDivider(stdout)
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
		showSrc := opts.Source == model.SourceAll || opts.Source == model.SourceSh || opts.Source == model.SourceApp || opts.Source == model.SourceT3 || opts.Source == model.SourceOrca || opts.Source == model.SourceMira || opts.Source == model.SourceKettu
		for _, s := range qres.Sessions {
			writeDetailItem(stdout, s, showSrc, opts.NativeTitle)
		}
		writeDetailDivider(stdout)
		writeResultCount(stdout, len(qres.Sessions), qres.MatchedCount)
		writeTokenFallbackWarning(stdout, qres.TokenFallbackWarning)
		return 0
	}

	RenderTable(stdout, opts, qres.Sessions, searchScope, hasAnyQuery)
	writeResultCount(stdout, len(qres.Sessions), qres.MatchedCount)
	if !model.IsWorkBuddyFamily(opts.Source) || opts.Tokens || strings.EqualFold(opts.SortBy, "tokens") {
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
