package claude

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/iuuunlyk/AgentSessionQuery/configs"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/kettumeta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/mirameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/orcameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/t3meta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/index"
	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
)

type Adapter struct {
	aliases map[string]string
}

func New() *Adapter {
	return &Adapter{aliases: configs.LoadModelAliases()}
}

func (a *Adapter) Name() string  { return model.SourceClaude }
func (a *Adapter) Label() string { return "Claude Code" }

func (a *Adapter) canonicalModel(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	if mapped, ok := a.aliases[strings.ToLower(raw)]; ok {
		return mapped
	}
	return raw
}

func configuredRoutingModel() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	candidates := []string{
		filepath.Join(home, ".claude", "settings.json"),
		filepath.Join(home, ".claude.json"),
	}
	for _, p := range candidates {
		raw, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var cfg struct {
			Model string `json:"model"`
		}
		if err := json.Unmarshal(raw, &cfg); err == nil && strings.TrimSpace(cfg.Model) != "" {
			return cfg.Model
		}
	}
	return ""
}

func psSingleQuote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

func buildResumeCommand(sessionID, workspacePath string) string {
	quotedID := psSingleQuote(sessionID)
	if strings.TrimSpace(workspacePath) != "" {
		quotedPath := psSingleQuote(workspacePath)
		return "Set-Location -LiteralPath " + quotedPath + "; claude --resume " + quotedID + " --dangerously-skip-permissions"
	}
	return "claude --resume " + quotedID + " --dangerously-skip-permissions"
}

type claudeLine struct {
	Type         string         `json:"type"`
	IsMeta       bool           `json:"isMeta"`
	Timestamp    string         `json:"timestamp"`
	Cwd          string         `json:"cwd"`
	GitBranch    *string        `json:"gitBranch"`
	Mode         *string        `json:"mode"`
	MessageCount *int64         `json:"messageCount"`
	CustomTitle  string         `json:"customTitle"`
	RequestID    string         `json:"requestId"`
	Usage        map[string]any `json:"usage"`
	Message      *struct {
		ID      string         `json:"id"`
		Model   string         `json:"model"`
		Content any            `json:"content"`
		Usage   map[string]any `json:"usage"`
	} `json:"message"`
}

type cachedClaudeFile struct {
	SessionID      string               `json:"sid"`
	Title          string               `json:"title"`
	HasTitle       bool                 `json:"has_title"`
	WorkspacePath  string               `json:"cwd"`
	GitBranch      string               `json:"git_branch"`
	HasGitBranch   bool                 `json:"has_git_branch"`
	Mode           string               `json:"mode"`
	HasMode        bool                 `json:"has_mode"`
	MessageCount   *int64               `json:"msg_count"`
	LastActivityMS int64                `json:"last_activity_ms"`
	HasActivity    bool                 `json:"has_activity"`
	RawModel       string               `json:"raw_model"`
	Tokens         model.TokenBreakdown `json:"tokens"`
	Requests       int64                `json:"requests"`
	Turns          int64                `json:"turns"`
}

type claudeDedupBucket struct {
	input      int64
	output     int64
	cacheRead  int64
	cacheWrite int64
}

func isHumanUserTurn(content any) bool {
	switch c := content.(type) {
	case string:
		return strings.TrimSpace(c) != ""
	case []any:
		for _, item := range c {
			if m, ok := item.(map[string]any); ok {
				if t, _ := m["type"].(string); t != "tool_result" {
					return true
				}
			} else if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				return true
			}
		}
	}
	return false
}

func parseClaudeTranscript(path, sessionID string, fileModTime time.Time) cachedClaudeFile {
	res := cachedClaudeFile{SessionID: sessionID}
	var lastTS string
	var lastModel string
	var aggInput, aggOutput, aggCacheRead, aggCacheWrite int64
	var unkeyedRequests, userTurns int64
	dedup := make(map[string]*claudeDedupBucket)

	_ = adapter.ScanLines(path, func(line []byte) {
		if len(bytes.TrimSpace(line)) == 0 {
			return
		}
		var o claudeLine
		if err := json.Unmarshal(line, &o); err != nil {
			return
		}

		if o.Timestamp != "" {
			lastTS = o.Timestamp
		}
		if o.Cwd != "" {
			res.WorkspacePath = model.NormalizeWindowsPath(o.Cwd)
		}
		if o.GitBranch != nil {
			res.GitBranch = *o.GitBranch
			res.HasGitBranch = true
		}
		if o.MessageCount != nil {
			v := *o.MessageCount
			res.MessageCount = &v
		}
		if o.Type == "custom-title" && o.CustomTitle != "" {
			res.Title = o.CustomTitle
			res.HasTitle = true
		}
		if !res.HasMode && o.Type == "mode" && o.Mode != nil && *o.Mode != "" {
			res.Mode = *o.Mode
			res.HasMode = true
		}

		if o.Message != nil && o.Message.Model != "" && o.Message.Model != "<synthetic>" {
			lastModel = o.Message.Model
		}

		if o.Type == "user" && !o.IsMeta && o.Message != nil && isHumanUserTurn(o.Message.Content) {
			userTurns++
		}

		if o.Type == "assistant" {
			var usage map[string]any
			if o.Message != nil && len(o.Message.Usage) > 0 {
				usage = o.Message.Usage
			} else if len(o.Usage) > 0 {
				usage = o.Usage
			}
			if usage != nil {
				var msgID string
				if o.Message != nil {
					msgID = o.Message.ID
				}
				var dedupKey string
				if msgID != "" && o.RequestID != "" {
					dedupKey = msgID + ":" + o.RequestID
				} else if msgID != "" {
					dedupKey = "message:" + msgID
				}

				fi, _ := adapter.FirstMapInt64(usage, "input_tokens", "inputTokens", "prompt_tokens", "promptTokenCount")
				fo, _ := adapter.FirstMapInt64(usage, "output_tokens", "outputTokens", "completion_tokens", "candidatesTokenCount")
				fc, _ := adapter.FirstMapInt64(usage, "cache_read_input_tokens", "cacheReadInputTokens", "cacheTokens", "prompt_cache_hit_tokens", "cachedContentTokenCount")
				fw, _ := adapter.FirstMapInt64(usage, "cache_creation_input_tokens", "cachedWriteTokens", "prompt_cache_write_tokens")
				if fi < 0 {
					fi = 0
				}
				if fo < 0 {
					fo = 0
				}
				if fc < 0 {
					fc = 0
				}
				if fw < 0 {
					fw = 0
				}

				if dedupKey != "" {
					if d, ok := dedup[dedupKey]; ok {
						if fi > d.input {
							d.input = fi
						}
						if fo > d.output {
							d.output = fo
						}
						if fc > d.cacheRead {
							d.cacheRead = fc
						}
						if fw > d.cacheWrite {
							d.cacheWrite = fw
						}
					} else {
						dedup[dedupKey] = &claudeDedupBucket{
							input: fi, output: fo, cacheRead: fc, cacheWrite: fw,
						}
					}
				} else {
					aggInput += fi
					aggOutput += fo
					aggCacheRead += fc
					aggCacheWrite += fw
					unkeyedRequests++
				}
			}
		}
	})

	for _, d := range dedup {
		aggInput += d.input
		aggOutput += d.output
		aggCacheRead += d.cacheRead
		aggCacheWrite += d.cacheWrite
	}

	res.RawModel = lastModel
	res.Tokens = model.TokenBreakdown{
		Total:      aggInput + aggOutput + aggCacheRead + aggCacheWrite,
		Input:      aggInput,
		Output:     aggOutput,
		CacheRead:  aggCacheRead,
		CacheWrite: aggCacheWrite,
		Reasoning:  0,
	}
	res.Requests = int64(len(dedup)) + unkeyedRequests
	res.Turns = userTurns

	var lastActivity time.Time
	if lastTS != "" {
		if t, err := time.Parse(time.RFC3339Nano, lastTS); err == nil {
			lastActivity = t.UTC().Local()
		} else if t, err := time.Parse(time.RFC3339, lastTS); err == nil {
			lastActivity = t.UTC().Local()
		}
	}
	if lastActivity.IsZero() && !fileModTime.IsZero() {
		lastActivity = fileModTime.Local()
	}
	if !lastActivity.IsZero() {
		res.LastActivityMS = lastActivity.UnixMilli()
		res.HasActivity = true
	}

	return res
}

func (a *Adapter) Collect(opts adapter.CollectOptions) (adapter.CollectResult, error) {
	rootPath := opts.RootPath
	if rootPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return adapter.CollectResult{}, err
		}
		rootPath = filepath.Join(home, ".claude")
	}
	absRoot, err := filepath.Abs(rootPath)
	if err == nil {
		rootPath = absRoot
	}

	health := model.SourceHealth{
		Source:  model.SourceClaude,
		Label:   a.Label(),
		DataDir: rootPath,
	}
	if _, err := os.Stat(rootPath); err != nil {
		return adapter.CollectResult{Health: health}, nil
	}
	health.Exists = true

	projectsRoot := filepath.Join(rootPath, "projects")
	if _, err := os.Stat(projectsRoot); err != nil {
		return adapter.CollectResult{Health: health}, nil
	}

	routingName := configuredRoutingModel()
	t3Idx := t3meta.Load(opts.RootPath == "", rootPath)
	orcaIdx := orcameta.Load(opts.RootPath == "", rootPath)
	miraIdx := mirameta.Load(opts.RootPath == "", rootPath)
	kettuIdx := kettumeta.Load(opts.RootPath == "", rootPath)

	var existingCache map[string]index.CachedEntry
	if opts.Cache != nil && !opts.NoCache {
		existingCache, _ = opts.Cache.LoadFileCache(model.SourceClaude, strings.ToLower(rootPath))
	}
	if existingCache == nil {
		existingCache = make(map[string]index.CachedEntry)
	}

	seenPaths := make(map[string]struct{})
	var upserts []index.FileCacheUpdate
	var records []model.Session
	var cacheHits, cacheUpdated int

	_ = filepath.WalkDir(projectsRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasSuffix(strings.ToLower(name), ".jsonl") || strings.EqualFold(name, "journal.jsonl") {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		baseName := name[:len(name)-6]
		isAgent := strings.HasPrefix(baseName, "agent-")
		normPath := model.NormalizeWindowsPath(path)
		mtimeNS := info.ModTime().UnixNano()
		size := info.Size()
		seenPaths[normPath] = struct{}{}

		var parsed cachedClaudeFile
		if ce, ok := existingCache[normPath]; ok && ce.MtimeNS == mtimeNS && ce.Size == size {
			if err := json.Unmarshal(ce.PayloadJSON, &parsed); err == nil && parsed.SessionID != "" {
				cacheHits++
			} else {
				parsed = parseClaudeTranscript(path, baseName, info.ModTime())
				if payload, err := index.MarshalPayload(parsed); err == nil {
					upserts = append(upserts, index.FileCacheUpdate{
						FilePath: normPath, MtimeNS: mtimeNS, Size: size, PayloadJSON: payload,
					})
				}
				cacheUpdated++
			}
		} else {
			parsed = parseClaudeTranscript(path, baseName, info.ModTime())
			if payload, err := index.MarshalPayload(parsed); err == nil {
				upserts = append(upserts, index.FileCacheUpdate{
					FilePath: normPath, MtimeNS: mtimeNS, Size: size, PayloadJSON: payload,
				})
			}
			cacheUpdated++
		}

		title := parsed.Title
		hasTitle := parsed.HasTitle
		var resumeCmd string
		var parentID string

		if isAgent {
			agentType := ""
			metaPath := filepath.Join(filepath.Dir(path), baseName+".meta.json")
			if raw, err := os.ReadFile(metaPath); err == nil {
				var mj struct {
					AgentType string `json:"agentType"`
				}
				if err := json.Unmarshal(raw, &mj); err == nil && mj.AgentType != "" {
					agentType = mj.AgentType
				}
			}
			label := agentType
			if label == "" {
				label = "claude-code-subagent"
			}
			shortID := strings.TrimPrefix(baseName, "agent-")
			if len(shortID) > 8 {
				shortID = shortID[:8]
			}
			title = "子智能体: " + label + " (" + shortID + ")"
			hasTitle = true
			// Parent session ID if stored inside <parent>/subagents/agent-*.jsonl
			if strings.EqualFold(filepath.Base(filepath.Dir(path)), "subagents") {
				parentID = filepath.Base(filepath.Dir(filepath.Dir(path)))
			}
		} else {
			resumeCmd = buildResumeCommand(baseName, parsed.WorkspacePath)
		}

		var lastActivity time.Time
		if parsed.HasActivity {
			lastActivity = time.UnixMilli(parsed.LastActivityMS).Local()
		}

		nativeTitle := ""
		if !isAgent && hasTitle {
			nativeTitle = title
		}
		wsPath := parsed.WorkspacePath
		hm := adapter.ResolveHostedMeta(
			"claude", baseName, parentID, isAgent,
			model.SourceClaude, model.SourceT3Claude, model.SourceOrcaClaude, model.SourceMiraClaude,
			t3Idx, orcaIdx, miraIdx,
			model.SourceKettuClaude, kettuIdx,
		)
		src := hm.Source
		status := ""
		if !isAgent {
			if hm.Title != "" {
				title = hm.Title
				hasTitle = true
			} else if !hasTitle && hm.FallbackTitle != "" {
				title = hm.FallbackTitle
				hasTitle = true
			}
			if hm.Workdir != "" && (hm.HostName == model.HostKettu || wsPath == "") {
				wsPath = model.NormalizeWindowsPath(hm.Workdir)
			}
			if hm.Status != "" {
				status = hm.Status
			}
		}

		canonicalMod := a.canonicalModel(parsed.RawModel)
		records = append(records, model.Session{
			Source:           src,
			SessionID:        baseName,
			IsSubagent:       isAgent,
			ParentSessionID:  parentID,
			Title:            title,
			NativeTitle:      nativeTitle,
			HasTitle:         hasTitle,
			WorkspacePath:    wsPath,
			RoutingName:      routingName,
			GitBranch:        parsed.GitBranch,
			HasGitBranch:     parsed.HasGitBranch,
			Mode:             parsed.Mode,
			HasMode:          parsed.HasMode,
			LastActivity:     lastActivity,
			MessageCount:     parsed.MessageCount,
			Model:            canonicalMod,
			HasModel:         canonicalMod != "",
			Status:           status,
			AdoptedFrom:      hm.AdoptedFrom,
			OrcaSessionID:    hm.OrcaSessionID,
			OrcaTitle:        hm.OrcaTitle,
			OrcaActive:       hm.OrcaActive,
			OrcaRewound:      hm.OrcaRewound,
			OrcaSegmentCount: hm.OrcaSegmentCount,
			OrcaSwitches:     hm.OrcaSwitches,
			KettuSessionID:   hm.KettuSessionID,
			KettuTitle:       hm.KettuTitle,
			KettuActive:      hm.KettuActive,
			Tokens:           parsed.Tokens,
			TokenSource:      "transcript",
			Requests:         parsed.Requests,
			Turns:            parsed.Turns,
			TranscriptPath:   normPath,
			ResumeCommand:    resumeCmd,
		})
		return nil
	})

	if opts.Cache != nil && !opts.NoCache {
		var deletes []string
		for oldPath := range existingCache {
			if _, ok := seenPaths[oldPath]; !ok {
				deletes = append(deletes, oldPath)
			}
		}
		_ = opts.Cache.CommitFileCache(model.SourceClaude, strings.ToLower(rootPath), upserts, deletes)
	}

	health.RecordCount = len(records)
	return adapter.CollectResult{
		Health:       health,
		Sessions:     records,
		CacheHits:    cacheHits,
		CacheUpdated: cacheUpdated,
	}, nil
}
