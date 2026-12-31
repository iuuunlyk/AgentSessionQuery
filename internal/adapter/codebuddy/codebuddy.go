package codebuddy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/kettumeta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/orcameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/t3meta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/index"
	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
)

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string  { return model.SourceCodeBuddy }
func (a *Adapter) Label() string { return "CodeBuddy" }

var (
	internalTagBlockNames = []string{
		"t3_code_instructions",
		"runtime_info",
		"system-reminder",
		"user_info",
		"additional_data",
		"memory_and_skills_reminder",
		"current_time",
		"user-context",
		"connector-status",
		"identity_context",
		"project_context",
		"project_guidance",
		"user_custom_instructions",
	}
	reTagAny    = regexp.MustCompile(`<[^>]{0,80}>`)
	reRenamedTo = regexp.MustCompile(`Session renamed to:\s*([^\r\n<]+)`)
)

func stripInternalBlocks(text string) string {
	if text == "" {
		return ""
	}
	cur := text
	for {
		next := stripBlocksOnce(cur)
		if next == cur {
			break
		}
		cur = next
	}
	cur = reTagAny.ReplaceAllString(cur, " ")
	return strings.Join(strings.Fields(cur), " ")
}

func stripBlocksOnce(s string) string {
	low := strings.ToLower(s)
	var b strings.Builder
	b.Grow(len(s))
	i := 0
	changed := false

	for i < len(s) {
		lt := strings.IndexByte(low[i:], '<')
		if lt < 0 {
			b.WriteString(s[i:])
			break
		}
		b.WriteString(s[i : i+lt])
		pos := i + lt
		matched := false
		for _, tag := range internalTagBlockNames {
			if strings.HasPrefix(low[pos+1:], tag) {
				afterName := pos + 1 + len(tag)
				if afterName < len(s) && (s[afterName] == '>' || s[afterName] == ' ' || s[afterName] == '\t' || s[afterName] == '\r' || s[afterName] == '\n') {
					openEnd := strings.IndexByte(low[afterName:], '>')
					if openEnd >= 0 {
						closeTag := "</" + tag + ">"
						searchStart := afterName + openEnd + 1
						closeIdx := strings.Index(low[searchStart:], closeTag)
						if closeIdx >= 0 {
							b.WriteByte(' ')
							i = searchStart + closeIdx + len(closeTag)
							matched = true
							changed = true
							break
						}
					}
				}
			}
		}
		if !matched {
			b.WriteByte(s[pos])
			i = pos + 1
		}
	}
	if !changed {
		return s
	}
	return b.String()
}

func extractContentText(content any) string {
	switch c := content.(type) {
	case string:
		return c
	case []any:
		var parts []string
		for _, item := range c {
			switch it := item.(type) {
			case map[string]any:
				if t, ok := it["text"].(string); ok && t != "" {
					parts = append(parts, t)
				} else if t, ok := it["content"].(string); ok && t != "" {
					parts = append(parts, t)
				}
			case string:
				parts = append(parts, it)
			}
		}
		return strings.Join(parts, " ")
	case map[string]any:
		if t, ok := c["text"].(string); ok && t != "" {
			return t
		}
		if t, ok := c["content"].(string); ok && t != "" {
			return t
		}
	}
	return ""
}

func truncateRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	return string([]rune(s)[:maxRunes])
}

func parseTimestampMS(v any) (int64, bool) {
	if v == nil {
		return 0, false
	}
	if n, ok := adapter.AsInt64(v); ok && n > 0 {
		if n < 1_000_000_000_000 {
			return n * 1000, true
		}
		return n, true
	}
	if s, ok := v.(string); ok {
		s = strings.TrimSpace(s)
		if s == "" {
			return 0, false
		}
		if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
			return t.UnixMilli(), true
		}
		if t, err := time.Parse(time.RFC3339, s); err == nil {
			return t.UnixMilli(), true
		}
	}
	return 0, false
}

func nestedDetailPositive(u map[string]any, outerKey string, innerKeys ...string) int64 {
	raw, ok := u[outerKey]
	if !ok || raw == nil {
		return 0
	}
	switch v := raw.(type) {
	case map[string]any:
		return adapter.FirstMapPositiveInt64(v, innerKeys...)
	case []any:
		var sum int64
		for _, elem := range v {
			if m, ok := elem.(map[string]any); ok {
				if n := adapter.FirstMapPositiveInt64(m, innerKeys...); n > 0 {
					sum += n
				}
			}
		}
		return sum
	}
	return 0
}

func usageToBreakdown(u map[string]any) *model.TokenBreakdown {
	if len(u) == 0 {
		return nil
	}

	cacheRead := adapter.FirstMapPositiveInt64(u,
		"cache_read_input_tokens", "cacheReadInputTokens",
		"prompt_cache_hit_tokens", "cacheTokens", "cached_tokens",
	)
	if cacheRead == 0 {
		cacheRead = nestedDetailPositive(u, "prompt_tokens_details", "cached_tokens", "cache_read_input_tokens")
	}
	if cacheRead == 0 {
		cacheRead = nestedDetailPositive(u, "inputTokensDetails", "cached_tokens", "cachedTokens")
	}

	cacheWrite := adapter.FirstMapPositiveInt64(u,
		"cache_creation_input_tokens", "cacheCreationInputTokens",
		"prompt_cache_write_tokens", "cachedWriteTokens",
	)

	reasoning := adapter.FirstMapPositiveInt64(u,
		"completion_thinking_tokens", "completionThinkingTokens",
		"reasoning_tokens", "reasoningTokens",
	)
	if reasoning == 0 {
		reasoning = nestedDetailPositive(u, "completion_tokens_details", "reasoning_tokens", "thinking_tokens")
	}
	if reasoning == 0 {
		reasoning = nestedDetailPositive(u, "outputTokensDetails", "reasoning_tokens", "reasoningTokens")
	}

	rawInput, _ := adapter.FirstMapInt64(u, "prompt_tokens", "input_tokens", "inputTokens")
	if rawInput < 0 {
		rawInput = 0
	}
	rawOutput, _ := adapter.FirstMapInt64(u, "completion_tokens", "output_tokens", "outputTokens")
	if rawOutput < 0 {
		rawOutput = 0
	}
	rawTotal, hasTotal := adapter.FirstMapInt64(u, "total_tokens", "totalTokens")

	// Input exclusive of cache_read
	inputVal := rawInput
	if miss, ok := adapter.FirstMapInt64(u, "prompt_cache_miss_tokens", "cachedMissTokens", "cacheMissTokens"); ok && miss >= 0 {
		inputVal = miss
	} else if hasTotal && cacheRead > 0 && rawTotal == rawInput+rawOutput && rawInput >= cacheRead {
		inputVal = rawInput - cacheRead
	}

	// Output exclusive of reasoning when completion_tokens already includes reasoning_tokens
	outputVal := rawOutput
	if hasTotal && reasoning > 0 && rawTotal == rawInput+rawOutput && rawOutput >= reasoning {
		outputVal = rawOutput - reasoning
	}

	total := inputVal + outputVal + cacheRead + cacheWrite + reasoning
	if total <= 0 {
		return nil
	}
	return &model.TokenBreakdown{
		Total:      total,
		Input:      inputVal,
		Output:     outputVal,
		CacheRead:  cacheRead,
		CacheWrite: cacheWrite,
		Reasoning:  reasoning,
	}
}

func psSingleQuote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

func buildResumeCommand(sessionID, workspacePath string) string {
	quotedID := psSingleQuote(sessionID)
	if strings.TrimSpace(workspacePath) != "" {
		return "Set-Location -LiteralPath " + psSingleQuote(workspacePath) + "; codebuddy --resume " + quotedID
	}
	return "codebuddy --resume " + quotedID
}

type cachedCodeBuddyFile struct {
	SessionID      string               `json:"sid"`
	Meaningful     bool                 `json:"meaningful"`
	CustomTitle    string               `json:"custom_title,omitempty"`
	AITitle        string               `json:"ai_title,omitempty"`
	FirstUser      string               `json:"first_user,omitempty"`
	Summary        string               `json:"summary,omitempty"`
	WorkspacePath  string               `json:"cwd,omitempty"`
	Model          string               `json:"model,omitempty"`
	Status         string               `json:"status,omitempty"`
	LastActivityMS int64                `json:"last_activity_ms"`
	HasActivity    bool                 `json:"has_activity"`
	Tokens         model.TokenBreakdown `json:"tokens"`
	Requests       int64                `json:"requests"`
	Turns          int64                `json:"turns"`
	Credits        float64              `json:"credits"`
	HasCredits     bool                 `json:"has_credits"`
}

func parseCodeBuddyTranscript(path, fallbackSID string, fileModTime time.Time) cachedCodeBuddyFile {
	res := cachedCodeBuddyFile{SessionID: fallbackSID}
	keyedIndices := make(map[string]int)
	var messages []model.TokenBreakdown
	currentTurn := 0
	turnsWithRequests := make(map[int]struct{})
	var creditsSum float64
	var lastTSMS int64

	_ = adapter.ScanLines(path, func(line []byte) {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			return
		}
		var o map[string]any
		if err := json.Unmarshal(trimmed, &o); err != nil || o == nil {
			return
		}

		// Check /rename marker in decoded message content
		if contentText := extractContentText(o["content"]); strings.Contains(contentText, "Session renamed to:") {
			if m := reRenamedTo.FindStringSubmatch(contentText); len(m) == 2 {
				if name := strings.TrimSpace(m[1]); name != "" {
					res.CustomTitle = name
					res.Meaningful = true
				}
			}
		} else if msg, ok := o["message"].(map[string]any); ok && msg != nil {
			if mt := extractContentText(msg["content"]); strings.Contains(mt, "Session renamed to:") {
				if m := reRenamedTo.FindStringSubmatch(mt); len(m) == 2 {
					if name := strings.TrimSpace(m[1]); name != "" {
						res.CustomTitle = name
						res.Meaningful = true
					}
				}
			}
		}

		if sid, ok := o["sessionId"].(string); ok && strings.TrimSpace(sid) != "" {
			res.SessionID = strings.TrimSpace(sid)
		}
		if cwd, ok := o["cwd"].(string); ok && strings.TrimSpace(cwd) != "" {
			res.WorkspacePath = model.NormalizeWindowsPath(strings.TrimSpace(cwd))
		}
		if ts, ok := parseTimestampMS(o["timestamp"]); ok && ts > lastTSMS {
			lastTSMS = ts
		}

		pd, _ := o["providerData"].(map[string]any)
		// Accumulate credits from rawUsage.credit (same rule as WorkBuddy)
		if pd != nil {
			if ru, ok := pd["rawUsage"].(map[string]any); ok && ru != nil {
				if rawCred, exists := ru["credit"]; exists && rawCred != nil {
					if f, ok := adapter.AsFloat64(rawCred); ok {
						creditsSum += f
						res.HasCredits = true
					}
				}
			}
		}

		// Extract model (last non-empty wins)
		var lineModel string
		if pd != nil {
			for _, k := range []string{"model", "requestModelId", "requestModelName"} {
				if v, ok := pd[k].(string); ok && strings.TrimSpace(v) != "" && v != "<synthetic>" {
					lineModel = strings.TrimSpace(v)
					break
				}
			}
		}
		if lineModel == "" {
			if msg, ok := o["message"].(map[string]any); ok && msg != nil {
				if v, ok := msg["model"].(string); ok && strings.TrimSpace(v) != "" && v != "<synthetic>" {
					lineModel = strings.TrimSpace(v)
				}
			}
		}
		if lineModel == "" {
			if v, ok := o["model"].(string); ok && strings.TrimSpace(v) != "" && v != "<synthetic>" {
				lineModel = strings.TrimSpace(v)
			}
		}
		if lineModel != "" {
			res.Model = lineModel
		}

		ltype, _ := o["type"].(string)
		role, _ := o["role"].(string)

		switch ltype {
		case "custom-title":
			if v, ok := o["customTitle"].(string); ok && strings.TrimSpace(v) != "" {
				res.CustomTitle = strings.TrimSpace(v)
				res.Meaningful = true
			}
			return
		case "ai-title":
			if v, ok := o["aiTitle"].(string); ok && strings.TrimSpace(v) != "" {
				res.AITitle = strings.TrimSpace(v)
				res.Meaningful = true
			}
			return
		case "summary":
			if v, ok := o["summary"].(string); ok {
				cleaned := stripInternalBlocks(v)
				if cleaned != "" {
					res.Summary = truncateRunes(cleaned, 48)
					res.Meaningful = true
				}
			}
			return
		}

		if role == "user" || ltype == "user" {
			res.Meaningful = true
			ut := stripInternalBlocks(extractContentText(o["content"]))
			if ut == "" {
				if msg, ok := o["message"].(map[string]any); ok && msg != nil {
					ut = stripInternalBlocks(extractContentText(msg["content"]))
				}
			}
			if res.FirstUser == "" && ut != "" && !strings.HasPrefix(ut, "<") {
				res.FirstUser = truncateRunes(ut, 42)
			}
			if ltype == "message" || ltype == "user" {
				if ut != "" && !strings.HasPrefix(ut, "<") {
					currentTurn++
				}
				return
			}
		}

		isAssistant := (ltype == "message" && role == "assistant") || ltype == "assistant"
		isFC := (ltype == "function_call")
		if !isAssistant && !isFC {
			return
		}
		res.Meaningful = true

		if st, ok := o["status"].(string); ok && strings.TrimSpace(st) != "" {
			if isAssistant {
				res.Status = strings.ToLower(strings.TrimSpace(st))
			}
			if st != "completed" {
				return
			}
		}

		// Prefer providerData.rawUsage (most complete: cache miss/hit + thinking tokens),
		// falling back to providerData.usage and message.usage.
		var u map[string]any
		if pd != nil {
			if ru, ok := pd["rawUsage"].(map[string]any); ok && len(ru) > 0 {
				u = ru
			} else if pu, ok := pd["usage"].(map[string]any); ok && len(pu) > 0 {
				u = pu
			}
		}
		if u == nil {
			if msg, ok := o["message"].(map[string]any); ok && msg != nil {
				if mu, ok := msg["usage"].(map[string]any); ok && len(mu) > 0 {
					u = mu
				}
			}
		}
		if u == nil {
			return
		}

		tokens := usageToBreakdown(u)
		if tokens == nil {
			return
		}

		var dedupKey string
		if pd != nil {
			if mid, ok := pd["messageId"]; ok && mid != nil && fmt.Sprint(mid) != "" {
				dedupKey = "cb:" + res.SessionID + ":" + fmt.Sprint(mid)
			} else if tid, ok := pd["traceId"]; ok && tid != nil && fmt.Sprint(tid) != "" {
				dedupKey = "cb:" + res.SessionID + ":" + fmt.Sprint(tid)
			}
		}
		if dedupKey == "" {
			if oid, ok := o["id"]; ok && oid != nil && fmt.Sprint(oid) != "" {
				dedupKey = "cb:" + res.SessionID + ":" + fmt.Sprint(oid)
			}
		}

		if dedupKey != "" {
			if idx, exists := keyedIndices[dedupKey]; exists {
				if tokens.Total >= messages[idx].Total {
					messages[idx] = *tokens
				}
				return
			}
			keyedIndices[dedupKey] = len(messages)
		}
		messages = append(messages, *tokens)
		turnsWithRequests[currentTurn] = struct{}{}
	})

	var total, inp, outp, cr, cw, rs int64
	for _, t := range messages {
		total += t.Total
		inp += t.Input
		outp += t.Output
		cr += t.CacheRead
		cw += t.CacheWrite
		rs += t.Reasoning
	}
	res.Tokens = model.TokenBreakdown{
		Total:      total,
		Input:      inp,
		Output:     outp,
		CacheRead:  cr,
		CacheWrite: cw,
		Reasoning:  rs,
	}
	if total > 0 {
		res.Meaningful = true
	}
	res.Requests = int64(len(messages))
	res.Turns = int64(len(turnsWithRequests))
	if res.HasCredits {
		res.Credits = math.Round(creditsSum*100) / 100
	}

	if lastTSMS > 0 {
		res.LastActivityMS = lastTSMS
		res.HasActivity = true
	} else if !fileModTime.IsZero() {
		res.LastActivityMS = fileModTime.Local().UnixMilli()
		res.HasActivity = true
	}
	return res
}

func readProjectStorageRoot(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, "storage.json"))
	if err != nil {
		return ""
	}
	var st struct {
		RootPath string `json:"editor.rootPath"`
	}
	if err := json.Unmarshal(raw, &st); err == nil && strings.TrimSpace(st.RootPath) != "" {
		return model.NormalizeWindowsPath(strings.TrimSpace(st.RootPath))
	}
	return ""
}

func resolveTitle(p cachedCodeBuddyFile, isSubagent bool, baseName string) (string, bool) {
	if p.CustomTitle != "" {
		return p.CustomTitle, true
	}
	if p.AITitle != "" {
		return p.AITitle, true
	}
	if p.FirstUser != "" {
		return p.FirstUser, true
	}
	if p.Summary != "" {
		return p.Summary, true
	}
	if isSubagent {
		shortID := strings.TrimPrefix(baseName, "agent-")
		if len(shortID) > 8 {
			shortID = shortID[:8]
		}
		return "子智能体: codebuddy (" + shortID + ")", true
	}
	return "(无标题会话)", false
}

func (a *Adapter) Collect(opts adapter.CollectOptions) (adapter.CollectResult, error) {
	rootPath := opts.RootPath
	if rootPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return adapter.CollectResult{}, err
		}
		rootPath = filepath.Join(home, ".codebuddy")
	}
	if abs, err := filepath.Abs(rootPath); err == nil {
		rootPath = abs
	}

	health := model.SourceHealth{
		Source:  model.SourceCodeBuddy,
		Label:   a.Label(),
		DataDir: rootPath,
	}
	if _, err := os.Stat(rootPath); err != nil {
		return adapter.CollectResult{Health: health}, nil
	}
	health.Exists = true

	scanRoot := filepath.Join(rootPath, "projects")
	if _, err := os.Stat(scanRoot); err != nil {
		if opts.RootPath == "" {
			return adapter.CollectResult{Health: health}, nil
		}
		scanRoot = rootPath
	}

	// Load T3 Code & Orca metadata dynamically (isolated when -RootPath is set)
	t3Idx := t3meta.Load(opts.RootPath == "", rootPath)
	orcaIdx := orcameta.Load(opts.RootPath == "", rootPath)
	kettuIdx := kettumeta.Load(opts.RootPath == "", rootPath)

	var existingCache map[string]index.CachedEntry
	if opts.Cache != nil && !opts.NoCache {
		existingCache, _ = opts.Cache.LoadFileCache(model.SourceCodeBuddy, strings.ToLower(rootPath))
	}
	if existingCache == nil {
		existingCache = make(map[string]index.CachedEntry)
	}

	seenPaths := make(map[string]struct{})
	var upserts []index.FileCacheUpdate
	var records []model.Session
	var cacheHits, cacheUpdated int

	_ = filepath.WalkDir(scanRoot, func(path string, d fs.DirEntry, walkErr error) error {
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
		normPath := model.NormalizeWindowsPath(path)
		mtimeNS := info.ModTime().UnixNano()
		size := info.Size()
		seenPaths[normPath] = struct{}{}

		var parsed cachedCodeBuddyFile
		if ce, ok := existingCache[normPath]; ok && ce.MtimeNS == mtimeNS && ce.Size == size {
			if err := json.Unmarshal(ce.PayloadJSON, &parsed); err == nil && parsed.SessionID != "" {
				cacheHits++
			} else {
				parsed = parseCodeBuddyTranscript(path, baseName, info.ModTime())
				if payload, err := index.MarshalPayload(parsed); err == nil {
					upserts = append(upserts, index.FileCacheUpdate{
						FilePath: normPath, MtimeNS: mtimeNS, Size: size, PayloadJSON: payload,
					})
				}
				cacheUpdated++
			}
		} else {
			parsed = parseCodeBuddyTranscript(path, baseName, info.ModTime())
			if payload, err := index.MarshalPayload(parsed); err == nil {
				upserts = append(upserts, index.FileCacheUpdate{
					FilePath: normPath, MtimeNS: mtimeNS, Size: size, PayloadJSON: payload,
				})
			}
			cacheUpdated++
		}

		// Filter empty session-meta-only probe files
		if !parsed.Meaningful {
			return nil
		}

		parentDir := filepath.Dir(path)
		isSubagent := strings.HasPrefix(baseName, "agent-") || strings.EqualFold(filepath.Base(parentDir), "subagents")
		var parentID string
		if strings.EqualFold(filepath.Base(parentDir), "subagents") {
			parentID = filepath.Base(filepath.Dir(parentDir))
		}

		wsPath := parsed.WorkspacePath
		if wsPath == "" {
			wsPath = readProjectStorageRoot(parentDir)
		}
		nativeWS := wsPath

		sid := parsed.SessionID
		if sid == "" {
			sid = baseName
		}

		title, hasTitle := resolveTitle(parsed, isSubagent, baseName)
		nativeTitle := ""
		if !isSubagent && hasTitle && title != "(无标题会话)" {
			nativeTitle = title
		}
		hm := adapter.ResolveHostedMeta(
			"codebuddy", sid, parentID, isSubagent,
			model.SourceCodeBuddy, model.SourceT3CB, model.SourceOrcaCB, "",
			t3Idx, orcaIdx, nil,
			model.SourceKettuCB, kettuIdx,
		)
		src := hm.Source
		status := parsed.Status
		if !isSubagent {
			if hm.Title != "" {
				title = hm.Title
				hasTitle = true
			}
			if hm.Workdir != "" && (hm.HostName == model.HostKettu || wsPath == "") {
				wsPath = model.NormalizeWindowsPath(hm.Workdir)
			}
			if hm.Status == "running" || (status == "" && hm.Status != "") {
				status = hm.Status
			}
		}

		var resumeCmd string
		if !isSubagent {
			resumeCmd = buildResumeCommand(sid, nativeWS)
		}

		var lastActivity time.Time
		if parsed.HasActivity {
			lastActivity = time.UnixMilli(parsed.LastActivityMS).Local()
		}

		var creditsPtr, actualCreditsPtr *float64
		if parsed.HasCredits {
			c1 := parsed.Credits
			c2 := parsed.Credits
			creditsPtr = &c1
			actualCreditsPtr = &c2
		}

		records = append(records, model.Session{
			Source:           src,
			SessionID:        sid,
			IsSubagent:       isSubagent,
			ParentSessionID:  parentID,
			Title:            title,
			NativeTitle:      nativeTitle,
			HasTitle:         hasTitle,
			WorkspacePath:    wsPath,
			LastActivity:     lastActivity,
			Model:            parsed.Model,
			HasModel:         parsed.Model != "",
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
			Credits:          creditsPtr,
			ActualCredits:    actualCreditsPtr,
			Requests:         parsed.Requests,
			Turns:            parsed.Turns,
			TranscriptPath:   normPath,
			ResumeCommand:    resumeCmd,
		})
		return nil
	})

	var deletes []string
	for oldPath := range existingCache {
		if _, ok := seenPaths[oldPath]; !ok {
			deletes = append(deletes, oldPath)
		}
	}
	if opts.Cache != nil && !opts.NoCache {
		_ = opts.Cache.CommitFileCache(model.SourceCodeBuddy, strings.ToLower(rootPath), upserts, deletes)
	}

	health.RecordCount = len(records)
	return adapter.CollectResult{
		Sessions:     records,
		Health:       health,
		CacheHits:    cacheHits,
		CacheUpdated: cacheUpdated,
	}, nil
}
