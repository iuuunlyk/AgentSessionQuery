package workbuddy

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter"
	"github.com/iuuunlyk/AgentSessionQuery/internal/index"
	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
	_ "modernc.org/sqlite"
)

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string  { return model.SourceWorkBuddy }
func (a *Adapter) Label() string { return "WorkBuddy" }

var (
	internalTagBlockNames = []string{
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
	reTagAny  = regexp.MustCompile(`<[^>]{0,80}>`)
	reAgentID = regexp.MustCompile(`\[Agent ID: (agent-[0-9a-fA-F-]+)\]`)
)

// stripInternalBlocks removes known internal XML-like blocks (case-insensitive, dot-matches-newline),
// strips remaining short tags, and collapses whitespace (mirrors Python _wb_strip_internal).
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
	fields := strings.Fields(cur)
	return strings.Join(fields, " ")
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
	runes := []rune(s)
	return string(runes[:maxRunes])
}

func inputExclusive(u map[string]any, cacheRead, cacheWrite, reasoning, output int64) int64 {
	if raw, ok := u["cachedMissTokens"]; ok && raw != nil {
		if n, ok := adapter.AsInt64(raw); ok {
			if n < 0 {
				return 0
			}
			return n
		}
	}
	if raw, ok := u["cacheMissTokens"]; ok && raw != nil {
		if n, ok := adapter.AsInt64(raw); ok {
			if n < 0 {
				return 0
			}
			return n
		}
	}
	inputVal, _ := adapter.FirstMapInt64(u, "input_tokens", "inputTokens", "prompt_tokens")
	if inputVal < 0 {
		inputVal = 0
	}
	total, hasTotal := adapter.FirstMapInt64(u, "total_tokens", "totalTokens")
	if !hasTotal {
		return inputVal
	}
	inclusiveTotal := inputVal + output
	exclusiveTotal := inclusiveTotal + cacheRead + cacheWrite + reasoning
	if cacheRead > 0 && total == inclusiveTotal && inclusiveTotal != exclusiveTotal {
		v := inputVal - cacheRead
		if v < 0 {
			return 0
		}
		return v
	}
	return inputVal
}

func buddyToBreakdown(u map[string]any) *model.TokenBreakdown {
	cacheRead := adapter.FirstMapPositiveInt64(u,
		"cache_read_input_tokens", "cacheReadInputTokens",
		"cacheTokens", "prompt_cache_hit_tokens", "cached_tokens",
	)
	output, _ := adapter.FirstMapInt64(u, "output_tokens", "outputTokens", "completion_tokens")
	if output < 0 {
		output = 0
	}
	cacheWrite := adapter.FirstMapPositiveInt64(u,
		"cache_creation_input_tokens", "cacheCreationInputTokens",
		"cachedWriteTokens", "prompt_cache_write_tokens",
	)
	reasoning, _ := adapter.FirstMapInt64(u, "completion_thinking_tokens", "completionThinkingTokens", "reasoningTokens")
	if reasoning < 0 {
		reasoning = 0
	}
	inputVal := inputExclusive(u, cacheRead, cacheWrite, reasoning, output)
	total := inputVal + output + cacheRead + cacheWrite + reasoning
	if total <= 0 {
		return nil
	}
	return &model.TokenBreakdown{
		Total:      total,
		Input:      inputVal,
		Output:     output,
		CacheRead:  cacheRead,
		CacheWrite: cacheWrite,
		Reasoning:  reasoning,
	}
}

// cachedTranscript stores every fact derivable from one WorkBuddy JSONL file in ONE single pass.
type cachedTranscript struct {
	AITitle       string               `json:"ai_title"`
	FirstUser     string               `json:"first_user"`
	FirstModel    string               `json:"first_model"`
	Tokens        model.TokenBreakdown `json:"tokens"`
	Requests      int64                `json:"requests"`
	Turns         int64                `json:"turns"`
	ActualCredits float64              `json:"actual_credits"`
	AgentResults  map[string]string    `json:"agent_results,omitempty"`
}

func parseWorkBuddyTranscript(path, sessionID string) cachedTranscript {
	var res cachedTranscript
	keyedIndices := make(map[string]int)
	var messages []model.TokenBreakdown
	currentTurn := 0
	turnsWithRequests := make(map[int]struct{})
	var actualCredits float64

	_ = adapter.ScanLines(path, func(line []byte) {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			return
		}
		var o map[string]any
		if err := json.Unmarshal(trimmed, &o); err != nil || o == nil {
			return
		}

		// 1) ActualCredits accumulated BEFORE any type/status filter or dedup (exact v1.6.0+ rule)
		pd, _ := o["providerData"].(map[string]any)
		if pd != nil {
			if ru, ok := pd["rawUsage"].(map[string]any); ok && ru != nil {
				if rawCred, ok := ru["credit"]; ok && rawCred != nil {
					if f, ok := adapter.AsFloat64(rawCred); ok {
						actualCredits += f
					}
				}
			}
		}

		// 2) FirstModel for synthetic subagents (same fallback priority as v1.6.1)
		if res.FirstModel == "" {
			var m string
			if pd != nil {
				for _, k := range []string{"requestModelId", "model", "requestModelName"} {
					if v, ok := pd[k].(string); ok && v != "" {
						m = v
						break
					}
				}
			}
			if m == "" {
				if v, ok := o["model"].(string); ok && v != "" {
					m = v
				}
			}
			if m == "" {
				if msg, ok := o["message"].(map[string]any); ok && msg != nil {
					if v, ok := msg["model"].(string); ok && v != "" {
						m = v
					}
				}
			}
			if m != "" {
				res.FirstModel = m
			}
		}

		ltype, _ := o["type"].(string)
		role, _ := o["role"].(string)

		// 3) ai-title (last wins)
		if ltype == "ai-title" {
			if v, ok := o["aiTitle"].(string); ok && strings.TrimSpace(v) != "" {
				res.AITitle = strings.TrimSpace(v)
			}
			return
		}

		// 4) Parent Agent tool results for subagent status derivation
		if ltype == "function_call_result" {
			if name, _ := o["name"].(string); name == "Agent" {
				var outText string
				switch outVal := o["output"].(type) {
				case map[string]any:
					outText, _ = outVal["text"].(string)
				case string:
					outText = outVal
				}
				if outText != "" && strings.Contains(outText, "[Agent ID:") {
					statusStr, _ := o["status"].(string)
					for _, m := range reAgentID.FindAllStringSubmatch(outText, -1) {
						if len(m) >= 2 {
							if res.AgentResults == nil {
								res.AgentResults = make(map[string]string)
							}
							res.AgentResults[m[1]] = statusStr
						}
					}
				}
			}
		}

		// 5) First user message (for title fallback) & turn boundary detection
		if role == "user" {
			ut := stripInternalBlocks(extractContentText(o["content"]))
			if res.FirstUser == "" && ut != "" && !strings.HasPrefix(ut, "<") {
				res.FirstUser = truncateRunes(ut, 42)
			}
			if ltype == "message" {
				if ut != "" && !strings.HasPrefix(ut, "<") {
					currentTurn++
				}
				return
			}
		}

		// 6) Token extraction: assistant message or function_call with completed/nil status
		isAssistant := (ltype == "message" && role == "assistant")
		isFC := (ltype == "function_call")
		if !isAssistant && !isFC {
			return
		}
		if rawStatus, hasStatus := o["status"]; hasStatus && rawStatus != nil {
			if st, ok := rawStatus.(string); ok && st != "completed" {
				return
			}
		}

		var u map[string]any
		if msg, ok := o["message"].(map[string]any); ok && msg != nil {
			if mu, ok := msg["usage"].(map[string]any); ok && len(mu) > 0 {
				u = mu
			}
		}
		if u == nil && pd != nil {
			if pu, ok := pd["usage"].(map[string]any); ok && len(pu) > 0 {
				u = pu
			} else if ru, ok := pd["rawUsage"].(map[string]any); ok && len(ru) > 0 {
				u = ru
			}
		}
		if u == nil {
			return
		}

		tokens := buddyToBreakdown(u)
		if tokens == nil {
			return
		}

		var dedupKey string
		if pd != nil {
			if mid, ok := pd["messageId"]; ok && mid != nil && fmt.Sprint(mid) != "" {
				dedupKey = "workbuddy:" + sessionID + ":" + fmt.Sprint(mid)
			} else if tid, ok := pd["traceId"]; ok && tid != nil && fmt.Sprint(tid) != "" {
				dedupKey = "workbuddy:" + sessionID + ":" + fmt.Sprint(tid)
			}
		}
		if dedupKey == "" {
			if oid, ok := o["id"]; ok && oid != nil && fmt.Sprint(oid) != "" {
				dedupKey = "workbuddy:" + sessionID + ":" + fmt.Sprint(oid)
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
	res.Requests = int64(len(messages))
	res.Turns = int64(len(turnsWithRequests))
	res.ActualCredits = math.Round(actualCredits*100) / 100
	return res
}

func resolveTitle(customTitle, dbTitle string, tr *cachedTranscript) string {
	if s := strings.TrimSpace(customTitle); s != "" {
		return s
	}
	if tr != nil && strings.TrimSpace(tr.AITitle) != "" {
		return strings.TrimSpace(tr.AITitle)
	}
	if s := strings.TrimSpace(dbTitle); s != "" {
		return s
	}
	if tr != nil && tr.FirstUser != "" {
		return tr.FirstUser
	}
	return "(无标题会话)"
}

func parseCreditJSON(raw string) *float64 {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(raw), &m); err != nil || len(m) == 0 {
		return nil
	}
	var sum float64
	for _, v := range m {
		if f, ok := adapter.AsFloat64(v); ok {
			sum += f
		}
	}
	rounded := math.Round(sum*100) / 100
	return &rounded
}

type wbFileEntry struct {
	path    string
	mtimeNS int64
	mtimeMS int64
	size    int64
}

type dbSessionRow struct {
	id                     string
	title                  string
	customTitle            string
	cwd                    string
	modelName              sql.NullString
	lastActivityAt         sql.NullInt64
	updatedAt              sql.NullInt64
	createdAt              sql.NullInt64
	mode                   string
	sourceMode             string
	permissionMode         string
	status                 string
	isBackgroundAutomation int
	isPlayground           int
	deletedAt              sql.NullInt64
	usedFallback           int64
	creditJSON             string
}

func (a *Adapter) Collect(opts adapter.CollectOptions) (adapter.CollectResult, error) {
	dbPath := opts.DbPath
	if dbPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return adapter.CollectResult{}, err
		}
		dbPath = filepath.Join(home, ".workbuddy", "workbuddy.db")
	}
	absDB, err := filepath.Abs(dbPath)
	if err == nil {
		dbPath = absDB
	}
	dbDir := filepath.Dir(dbPath)

	health := model.SourceHealth{
		Source:  model.SourceWorkBuddy,
		Label:   a.Label(),
		DataDir: dbDir,
	}
	if _, err := os.Stat(dbPath); err != nil {
		if _, dirErr := os.Stat(dbDir); dirErr == nil {
			health.Exists = true
		}
		return adapter.CollectResult{Health: health}, nil
	}
	health.Exists = true

	// Determine projects root: <dbDir>/projects first, fallback ~/.workbuddy/projects
	projectsDir := filepath.Join(dbDir, "projects")
	if fi, err := os.Stat(projectsDir); err != nil || !fi.IsDir() {
		if home, err := os.UserHomeDir(); err == nil {
			projectsDir = filepath.Join(home, ".workbuddy", "projects")
		}
	}

	sessionFiles := make(map[string]wbFileEntry)
	if fi, err := os.Stat(projectsDir); err == nil && fi.IsDir() {
		_ = filepath.WalkDir(projectsDir, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() {
				return nil
			}
			name := d.Name()
			if !strings.HasSuffix(name, ".jsonl") {
				return nil
			}
			sid := name[:len(name)-6]
			if _, exists := sessionFiles[sid]; exists {
				return nil
			}
			info, err := d.Info()
			if err != nil {
				return nil
			}
			sessionFiles[sid] = wbFileEntry{
				path:    path,
				mtimeNS: info.ModTime().UnixNano(),
				mtimeMS: info.ModTime().UnixMilli(),
				size:    info.Size(),
			}
			return nil
		})
	}

	// Open workbuddy.db strictly read-only
	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)", filepath.ToSlash(dbPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return adapter.CollectResult{Health: health}, fmt.Errorf("打开 WorkBuddy 数据库失败: %w", err)
	}
	defer db.Close()

	rows, err := db.Query(`
		SELECT s.id, COALESCE(s.title, ''), COALESCE(s.custom_title, ''), COALESCE(s.cwd, ''), s.model,
		       s.last_activity_at, s.updated_at, s.created_at,
		       COALESCE(s.mode, ''), COALESCE(s.source_mode, ''), COALESCE(s.permission_mode, ''), COALESCE(s.status, ''),
		       COALESCE(s.is_background_automation, 0), COALESCE(s.is_playground, 0), s.deleted_at,
		       COALESCE(su.used, 0), COALESCE(su.credit_json, '')
		FROM sessions s
		LEFT JOIN session_usage su ON su.session_id = s.id
	`)
	if err != nil {
		return adapter.CollectResult{Health: health}, fmt.Errorf("读取 WorkBuddy 会话表失败: %w", err)
	}
	defer rows.Close()

	var dbRows []dbSessionRow
	for rows.Next() {
		var r dbSessionRow
		if err := rows.Scan(
			&r.id, &r.title, &r.customTitle, &r.cwd, &r.modelName,
			&r.lastActivityAt, &r.updatedAt, &r.createdAt,
			&r.mode, &r.sourceMode, &r.permissionMode, &r.status,
			&r.isBackgroundAutomation, &r.isPlayground, &r.deletedAt,
			&r.usedFallback, &r.creditJSON,
		); err != nil {
			return adapter.CollectResult{Health: health}, fmt.Errorf("扫描 WorkBuddy 会话行失败: %w", err)
		}
		dbRows = append(dbRows, r)
	}
	if err := rows.Err(); err != nil {
		return adapter.CollectResult{Health: health}, err
	}

	// Load incremental file cache for all WorkBuddy transcripts
	rootKey := strings.ToLower(projectsDir)
	var existingCache map[string]index.CachedEntry
	if opts.Cache != nil && !opts.NoCache {
		existingCache, _ = opts.Cache.LoadFileCache(model.SourceWorkBuddy, rootKey)
	}
	if existingCache == nil {
		existingCache = make(map[string]index.CachedEntry)
	}

	parsedTranscripts := make(map[string]*cachedTranscript, len(sessionFiles))
	seenPaths := make(map[string]struct{}, len(sessionFiles))
	var upserts []index.FileCacheUpdate
	var cacheHits, cacheUpdated int

	// Pre-populate cache hits and collect misses so cold/incremental parsing runs in parallel across CPU cores.
	type parseJob struct {
		sid      string
		fe       wbFileEntry
		normPath string
	}
	var jobs []parseJob
	for sid, fe := range sessionFiles {
		normPath := model.NormalizeWindowsPath(fe.path)
		seenPaths[normPath] = struct{}{}
		if ce, ok := existingCache[normPath]; ok && ce.MtimeNS == fe.mtimeNS && ce.Size == fe.size {
			var tr cachedTranscript
			if err := json.Unmarshal(ce.PayloadJSON, &tr); err == nil {
				cacheHits++
				parsedTranscripts[sid] = &tr
				continue
			}
		}
		jobs = append(jobs, parseJob{sid: sid, fe: fe, normPath: normPath})
	}

	if len(jobs) > 0 {
		workers := runtime.NumCPU()
		if workers < 2 {
			workers = 2
		}
		if workers > len(jobs) {
			workers = len(jobs)
		}
		jobCh := make(chan parseJob, len(jobs))
		for _, j := range jobs {
			jobCh <- j
		}
		close(jobCh)

		var mu sync.Mutex
		var wg sync.WaitGroup
		for w := 0; w < workers; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for j := range jobCh {
					tr := parseWorkBuddyTranscript(j.fe.path, j.sid)
					payload, _ := index.MarshalPayload(tr)
					mu.Lock()
					trCopy := tr
					parsedTranscripts[j.sid] = &trCopy
					if len(payload) > 0 {
						upserts = append(upserts, index.FileCacheUpdate{
							FilePath: j.normPath, MtimeNS: j.fe.mtimeNS, Size: j.fe.size, PayloadJSON: payload,
						})
					}
					cacheUpdated++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
	}

	getTranscript := func(sid string) (*cachedTranscript, *wbFileEntry) {
		fe, ok := sessionFiles[sid]
		if !ok {
			return nil, nil
		}
		return parsedTranscripts[sid], &fe
	}

	// Build DB sessions
	dbIDs := make(map[string]struct{}, len(dbRows))
	dbStatusMap := make(map[string]string, len(dbRows))
	sessions := make([]model.Session, 0, len(dbRows)+len(sessionFiles))

	for _, r := range dbRows {
		dbIDs[r.id] = struct{}{}
		isDeleted := r.deletedAt.Valid
		tr, fe := getTranscript(r.id)

		var tokens model.TokenBreakdown
		var requests, turns int64
		var acredits *float64
		if tr != nil {
			tokens = tr.Tokens
			requests = tr.Requests
			turns = tr.Turns
			ac := tr.ActualCredits
			acredits = &ac
		}

		title := resolveTitle(r.customTitle, r.title, tr)
		tokenSource := "transcript"
		if isDeleted {
			if tokens.Total == 0 {
				continue
			}
			if title == "" {
				title = r.id
			}
			title = title + " [已软删除]"
		} else {
			if tokens.Total == 0 && r.usedFallback > 0 {
				tokens.Total = r.usedFallback
				tokenSource = "used_fallback"
			}
		}

		// Record included DB session status for subagent derivation (matches PowerShell rows map)
		dbStatusMap[r.id] = r.status

		var lastActivity time.Time
		var tsMS int64
		switch {
		case r.lastActivityAt.Valid && r.lastActivityAt.Int64 != 0:
			tsMS = r.lastActivityAt.Int64
		case r.updatedAt.Valid && r.updatedAt.Int64 != 0:
			tsMS = r.updatedAt.Int64
		case r.createdAt.Valid && r.createdAt.Int64 != 0:
			tsMS = r.createdAt.Int64
		}
		if tsMS != 0 {
			lastActivity = time.UnixMilli(tsMS).Local()
		}

		sessType := "空间"
		if r.isPlayground == 1 || r.isBackgroundAutomation == 1 {
			sessType = "任务"
		}

		var trPath string
		if fe != nil {
			trPath = model.NormalizeWindowsPath(fe.path)
		}

		sessions = append(sessions, model.Session{
			Source:         model.SourceWorkBuddy,
			SessionID:      r.id,
			Type:           sessType,
			Title:          title,
			HasTitle:       true,
			WorkspacePath:  model.NormalizeWindowsPath(r.cwd),
			Model:          r.modelName.String,
			HasModel:       r.modelName.Valid,
			Tokens:         tokens,
			TokenSource:    tokenSource,
			Credits:        parseCreditJSON(r.creditJSON),
			ActualCredits:  acredits,
			Requests:       requests,
			Turns:          turns,
			LastActivity:   lastActivity,
			Mode:           r.mode,
			SourceMode:     r.sourceMode,
			PermissionMode: r.permissionMode,
			Status:         r.status,
			IsDeleted:      isDeleted,
			TranscriptPath: trPath,
		})
	}

	// Derive subagent status helper (reusing already-cached parent transcripts!)
	deriveSubagentStatus := func(sid, jp string) (status string, parentSID string) {
		subDir := filepath.Dir(jp)
		if filepath.Base(subDir) != "subagents" {
			return "", ""
		}
		parentSID = filepath.Base(filepath.Dir(subDir))
		if parentSID == "" {
			return "", ""
		}
		if ptr, _ := getTranscript(parentSID); ptr != nil && ptr.AgentResults != nil {
			if st, found := ptr.AgentResults[sid]; found {
				if st == "completed" {
					return "completed", parentSID
				}
				return "error", parentSID
			}
		}
		pstatus, hasParentDB := dbStatusMap[parentSID]
		if !hasParentDB {
			return "", parentSID
		}
		if pstatus == "working" {
			return "working", parentSID
		}
		return "completed", parentSID
	}

	// Build synthetic (non-DB) sessions such as agent-* subagents
	for sid, fe := range sessionFiles {
		if _, inDB := dbIDs[sid]; inDB {
			continue
		}
		tr, _ := getTranscript(sid)
		if tr == nil || tr.Tokens.Total == 0 {
			continue
		}
		isAgent := strings.HasPrefix(sid, "agent-")
		synLabel := sid
		if isAgent {
			synLabel = "子智能体: " + sid
		}
		resolved := resolveTitle("", "", tr)
		if resolved == "(无标题会话)" {
			resolved = synLabel
		}
		status, parentSID := deriveSubagentStatus(sid, fe.path)
		ac := tr.ActualCredits
		sessType := "空间"
		if isAgent {
			sessType = "任务"
		}

		sessions = append(sessions, model.Session{
			Source:          model.SourceWorkBuddy,
			SessionID:       sid,
			IsSubagent:      isAgent,
			IsSynthetic:     true,
			ParentSessionID: parentSID,
			Type:            sessType,
			Title:           resolved,
			HasTitle:        true,
			WorkspacePath:   model.NormalizeWindowsPath(filepath.Clean(filepath.Dir(fe.path))),
			Model:           tr.FirstModel,
			HasModel:        true,
			Tokens:          tr.Tokens,
			TokenSource:     "transcript",
			Credits:         nil,
			ActualCredits:   &ac,
			Requests:        tr.Requests,
			Turns:           tr.Turns,
			LastActivity:    time.UnixMilli(fe.mtimeMS).Local(),
			Status:          status,
			TranscriptPath:  model.NormalizeWindowsPath(fe.path),
		})
	}

	if opts.Cache != nil && !opts.NoCache {
		var deletes []string
		for oldPath := range existingCache {
			if _, ok := seenPaths[oldPath]; !ok {
				deletes = append(deletes, oldPath)
			}
		}
		_ = opts.Cache.CommitFileCache(model.SourceWorkBuddy, rootKey, upserts, deletes)
	}

	health.RecordCount = len(sessions)
	return adapter.CollectResult{
		Health:       health,
		Sessions:     sessions,
		CacheHits:    cacheHits,
		CacheUpdated: cacheUpdated,
	}, nil
}
