package kimi

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/kettumeta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/mirameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/orcameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/t3meta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/index"
	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
	_ "modernc.org/sqlite"
)

type Adapter struct {
	mode string // "" (CLI + Desktop) | model.SourceKimi (CLI/hosted) | model.SourceKimiDesktop (Desktop)
}

func New() *Adapter            { return &Adapter{} }
func NewCLIOnly() *Adapter     { return &Adapter{mode: model.SourceKimi} }
func NewDesktopOnly() *Adapter { return &Adapter{mode: model.SourceKimiDesktop} }

func (a *Adapter) Name() string {
	if a.mode == model.SourceKimiDesktop {
		return model.SourceKimiDesktop
	}
	return model.SourceKimi
}

func (a *Adapter) Label() string {
	if a.mode == model.SourceKimiDesktop {
		return "Kimi Desktop"
	}
	return "Kimi Code"
}

var reMetaPrefix = regexp.MustCompile(`(?is)^(\s*<(?:meta|git-context)\b[^>]*/>\s*)+`)

func psSingleQuote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

func buildResumeCommand(sessionID, workspacePath string) string {
	quotedID := psSingleQuote(sessionID)
	if strings.TrimSpace(workspacePath) != "" {
		quotedPath := psSingleQuote(workspacePath)
		return "Set-Location -LiteralPath " + quotedPath + "; kimi -S " + quotedID
	}
	return "kimi -S " + quotedID
}

type flexTimeMS int64

func (f *flexTimeMS) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	if b[0] == '"' {
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return nil
		}
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
			if t, err := time.Parse(layout, s); err == nil {
				*f = flexTimeMS(t.UnixMilli())
				return nil
			}
		}
		return nil
	}
	var v int64
	if err := json.Unmarshal(b, &v); err == nil {
		*f = flexTimeMS(v)
		return nil
	}
	var fv float64
	if err := json.Unmarshal(b, &fv); err == nil {
		*f = flexTimeMS(int64(fv))
		return nil
	}
	return nil
}

type kimiState struct {
	ID             string     `json:"id"`
	Cwd            string     `json:"cwd"`
	WorkDir        string     `json:"workDir"`
	Title          string     `json:"title"`
	LastPrompt     string     `json:"lastPrompt"`
	LastTurnReason string     `json:"lastTurnReason"`
	CreatedAtMS    flexTimeMS `json:"createdAt"`
	UpdatedAtMS    flexTimeMS `json:"updatedAt"`
	Custom         struct {
		SessionKind     string `json:"sessionKind"`
		ConversationKey string `json:"conversationKey"`
		WorkspacePath   string `json:"workspacePath"`
	} `json:"custom"`
}

type cachedKimiWire struct {
	Model       string               `json:"model"`
	Tokens      model.TokenBreakdown `json:"tokens"`
	Requests    int64                `json:"requests"`
	Turns       int64                `json:"turns"`
	EndedTurns  int64                `json:"ended_turns"`
	FirstPrompt string               `json:"first_prompt"`
	LastReason  string               `json:"last_reason"`
	LastTimeMS  int64                `json:"last_time_ms"`
}

type kimiRootSpec struct {
	isDesktop  bool
	kimiHome   string
	daimonDir  string
	desktopDir string
}

type desktopConvMeta struct {
	ConversationKey string
	KernelType      string
	KernelSessionID string
	WorkspacePath   string
	Title           string
	TitleStatus     string
	FirstUserText   string
	ModelAlias      string
	UpdatedAtMS     int64
}

type desktopMeta struct {
	hasDB    bool
	byConvID map[string]desktopConvMeta
	statuses map[string]string
	titles   map[string]string
}

func resolveAppDataDir(home string) string {
	if v := strings.TrimSpace(os.Getenv("APPDATA")); v != "" {
		return v
	}
	if cfg, err := os.UserConfigDir(); err == nil && cfg != "" {
		return cfg
	}
	return filepath.Join(home, "AppData", "Roaming")
}

func isDir(p string) bool {
	if p == "" {
		return false
	}
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func discoverRoots(rootOverride, mode string) ([]kimiRootSpec, string) {
	if strings.TrimSpace(rootOverride) != "" {
		abs, err := filepath.Abs(rootOverride)
		if err != nil {
			abs = rootOverride
		}
		if !isDir(abs) {
			return nil, abs
		}

		// Detect Kimi Desktop root layouts in -RootPath (full kimi-desktop dir, daimon dir, or kimi-code/home dir)
		if homeInDesktop := filepath.Join(abs, "daimon-share", "daimon", "runtime", "kimi-code", "home"); isDir(homeInDesktop) {
			return []kimiRootSpec{{
				isDesktop:  true,
				kimiHome:   homeInDesktop,
				daimonDir:  filepath.Join(abs, "daimon-share", "daimon"),
				desktopDir: abs,
			}}, abs
		}
		if homeInDaimon := filepath.Join(abs, "runtime", "kimi-code", "home"); isDir(homeInDaimon) {
			var desktopDir string
			candDesktop := filepath.Dir(filepath.Dir(abs))
			if isDir(filepath.Join(candDesktop, "kimi-agent")) {
				desktopDir = candDesktop
			}
			return []kimiRootSpec{{
				isDesktop:  true,
				kimiHome:   homeInDaimon,
				daimonDir:  abs,
				desktopDir: desktopDir,
			}}, abs
		}

		low := strings.ToLower(abs)
		if mode == model.SourceKimiDesktop || strings.Contains(low, "kimi-desktop") || strings.Contains(low, "daimon") {
			return []kimiRootSpec{{
				isDesktop: true,
				kimiHome:  abs,
			}}, abs
		}
		return []kimiRootSpec{{
			isDesktop: false,
			kimiHome:  abs,
		}}, abs
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil, ""
	}
	appData := resolveAppDataDir(home)
	cliDefault := filepath.Join(home, ".kimi-code")
	desktopBase := filepath.Join(appData, "kimi-desktop")
	daimonDefault := filepath.Join(desktopBase, "daimon-share", "daimon")
	desktopHomeDefault := filepath.Join(daimonDefault, "runtime", "kimi-code", "home")

	var roots []kimiRootSpec
	if mode == "" || mode == model.SourceKimi {
		if isDir(cliDefault) {
			roots = append(roots, kimiRootSpec{
				isDesktop: false,
				kimiHome:  cliDefault,
			})
		}
	}
	if mode == "" || mode == model.SourceKimiDesktop {
		if isDir(desktopHomeDefault) {
			roots = append(roots, kimiRootSpec{
				isDesktop:  true,
				kimiHome:   desktopHomeDefault,
				daimonDir:  daimonDefault,
				desktopDir: desktopBase,
			})
		}
	}

	defaultDir := cliDefault
	if mode == model.SourceKimiDesktop {
		defaultDir = desktopHomeDefault
	} else if len(roots) > 0 {
		defaultDir = roots[0].kimiHome
	}
	return roots, defaultDir
}

func loadStringMapJSON(path string) map[string]string {
	out := make(map[string]string)
	raw, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	_ = json.Unmarshal(raw, &out)
	return out
}

func loadDesktopMeta(spec kimiRootSpec) desktopMeta {
	meta := desktopMeta{
		byConvID: make(map[string]desktopConvMeta),
		statuses: make(map[string]string),
		titles:   make(map[string]string),
	}
	if !spec.isDesktop {
		return meta
	}

	if spec.desktopDir != "" {
		meta.statuses = loadStringMapJSON(filepath.Join(spec.desktopDir, "kimi-agent", "conversation-statuses.json"))
		meta.titles = loadStringMapJSON(filepath.Join(spec.desktopDir, "kimi-agent", "conversation-titles.json"))
	}

	if spec.daimonDir == "" {
		return meta
	}
	dbPath := filepath.Join(spec.daimonDir, "agents", "main", "sessions", "hosted-logical", "conversations.sqlite")
	if fi, err := os.Stat(dbPath); err != nil || fi.IsDir() {
		return meta
	}

	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)", filepath.ToSlash(dbPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return meta
	}
	defer db.Close()

	rows, err := db.Query(`
		SELECT
			COALESCE(conversation_key, ''),
			COALESCE(kernel_type, ''),
			COALESCE(kernel_session_id, ''),
			COALESCE(workspace_path, ''),
			COALESCE(title, ''),
			COALESCE(title_status, ''),
			COALESCE(first_user_text, ''),
			COALESCE(extra_json, ''),
			COALESCE(updated_at_ms, 0)
		FROM conversations
	`)
	if err != nil {
		return meta
	}
	defer rows.Close()

	meta.hasDB = true
	for rows.Next() {
		var m desktopConvMeta
		var extraJSON string
		if err := rows.Scan(
			&m.ConversationKey,
			&m.KernelType,
			&m.KernelSessionID,
			&m.WorkspacePath,
			&m.Title,
			&m.TitleStatus,
			&m.FirstUserText,
			&extraJSON,
			&m.UpdatedAtMS,
		); err != nil {
			continue
		}
		if strings.TrimSpace(extraJSON) != "" {
			var extra struct {
				RuntimePreferences struct {
					ModelAlias string `json:"modelAlias"`
				} `json:"runtimePreferences"`
			}
			if err := json.Unmarshal([]byte(extraJSON), &extra); err == nil {
				m.ModelAlias = strings.TrimSpace(extra.RuntimePreferences.ModelAlias)
			}
		}
		ksid := strings.ToLower(strings.TrimSpace(m.KernelSessionID))
		if ksid != "" {
			meta.byConvID[ksid] = m
		}
	}
	return meta
}

func loadDeletedIndex(rootPath string) map[string]bool {
	out := make(map[string]bool)
	idxPath := filepath.Join(rootPath, "session_index.jsonl")
	_ = adapter.ScanLines(idxPath, func(line []byte) {
		var row struct {
			SessionID string `json:"sessionId"`
			Deleted   bool   `json:"deleted"`
		}
		if err := json.Unmarshal(line, &row); err == nil && strings.TrimSpace(row.SessionID) != "" {
			out[strings.ToLower(strings.TrimSpace(row.SessionID))] = row.Deleted
		}
	})
	return out
}

func cleanSingleLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func cleanKimiPromptText(raw string) string {
	trimmed := reMetaPrefix.ReplaceAllString(strings.TrimSpace(raw), "")
	return cleanSingleLine(trimmed)
}

func isKimiActivityEventType(t string) bool {
	switch t {
	case "turn.prompt", "context.append_message", "context.append_loop_event",
		"usage.record", "token_counting.measured", "token_counting.turn_recorded",
		"turn.ended", "prompt.completed":
		return true
	default:
		return false
	}
}

func isKimiCarryContextText(s string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(s)), "the saved chat history below provides context")
}

func normalizeKimiStatus(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "canceled":
		return "cancelled"
	case "success":
		return "completed"
	default:
		return s
	}
}

func parseWireFile(path string) cachedKimiWire {
	var res cachedKimiWire
	_ = adapter.ScanLines(path, func(line []byte) {
		if len(bytes.TrimSpace(line)) == 0 {
			return
		}
		var ev struct {
			Type       string `json:"type"`
			Time       int64  `json:"time"`
			Model      string `json:"model"`
			ModelAlias string `json:"modelAlias"`
			ReplyModel string `json:"replyModel"`
			Reason     string `json:"reason"`
			Prompt     string `json:"prompt"`
			Text       string `json:"text"`
			Input      []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"input"`
			Usage map[string]any `json:"usage"`
		}
		if err := json.Unmarshal(line, &ev); err != nil {
			return
		}
		if ev.Time > res.LastTimeMS && isKimiActivityEventType(ev.Type) {
			res.LastTimeMS = ev.Time
		}

		switch ev.Type {
		case "profile.bind":
			if m := strings.TrimSpace(ev.ModelAlias); m != "" && res.Model == "" {
				res.Model = m
			}
		case "turn.prompt":
			res.Turns++
			if res.FirstPrompt == "" {
				txt := strings.TrimSpace(ev.Prompt)
				if txt == "" {
					txt = strings.TrimSpace(ev.Text)
				}
				if txt == "" && len(ev.Input) > 0 {
					for _, item := range ev.Input {
						if t := strings.TrimSpace(item.Text); t != "" {
							txt = t
							if item.Type == "text" || item.Type == "" {
								break
							}
						}
					}
				}
				if cleaned := cleanKimiPromptText(txt); cleaned != "" && !isKimiCarryContextText(cleaned) {
					res.FirstPrompt = cleaned
				}
			}
		case "turn.ended":
			res.EndedTurns++
			if m := strings.TrimSpace(ev.ReplyModel); m != "" {
				res.Model = m
			}
			if r := strings.TrimSpace(ev.Reason); r != "" {
				res.LastReason = r
			}
		case "usage.record":
			if m := strings.TrimSpace(ev.Model); m != "" {
				res.Model = m
			}
			if ev.Usage != nil {
				inp, _ := adapter.FirstMapInt64(ev.Usage, "inputOther", "input_tokens", "inputTokens")
				outp, _ := adapter.FirstMapInt64(ev.Usage, "output", "output_tokens", "outputTokens")
				cr, _ := adapter.FirstMapInt64(ev.Usage, "inputCacheRead", "cache_read_input_tokens")
				cw, _ := adapter.FirstMapInt64(ev.Usage, "inputCacheCreation", "cache_creation_input_tokens")
				rs, _ := adapter.FirstMapInt64(ev.Usage, "reasoning", "reasoningTokens")
				if inp < 0 {
					inp = 0
				}
				if outp < 0 {
					outp = 0
				}
				if cr < 0 {
					cr = 0
				}
				if cw < 0 {
					cw = 0
				}
				if rs < 0 {
					rs = 0
				}
				stepTotal := inp + outp + cr + cw + rs
				if stepTotal > 0 {
					res.Tokens.Input += inp
					res.Tokens.Output += outp
					res.Tokens.CacheRead += cr
					res.Tokens.CacheWrite += cw
					res.Tokens.Reasoning += rs
					res.Tokens.Total += stepTotal
					res.Requests++
				}
			}
		}
	})
	if res.Turns == 0 && res.EndedTurns > 0 {
		res.Turns = res.EndedTurns
	}
	return res
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func isPlaceholderDesktopTitle(t string) bool {
	low := strings.ToLower(strings.TrimSpace(t))
	return low == "" || low == "new conversation" || low == "new session"
}

func buildSubagentSessionID(parentID, subDirName string) string {
	subTag := subDirName
	if len(subTag) > 6 && strings.EqualFold(subTag[:6], "agent-") {
		subTag = subTag[6:]
	}
	parentHex := parentID
	for _, pref := range []string{"conv-", "session_"} {
		if len(parentHex) > len(pref) && strings.EqualFold(parentHex[:len(pref)], pref) {
			parentHex = parentHex[len(pref):]
			break
		}
	}
	return "agent-" + subTag + "-" + parentHex
}

func collectRoot(root kimiRootSpec, opts adapter.CollectOptions, t3Idx *t3meta.Index, orcaIdx *orcameta.Index, miraIdx *mirameta.Index, kettuIdx *kettumeta.Index) ([]model.Session, int, int) {
	sessionsRoot := filepath.Join(root.kimiHome, "sessions")
	if !isDir(sessionsRoot) {
		if opts.RootPath == "" {
			return nil, 0, 0
		}
		sessionsRoot = root.kimiHome
	}

	deletedMap := loadDeletedIndex(root.kimiHome)
	dmeta := loadDesktopMeta(root)

	cacheSource := model.SourceKimi
	if root.isDesktop {
		cacheSource = model.SourceKimiDesktop
	}
	cacheRootKey := strings.ToLower(root.kimiHome)

	var existingCache map[string]index.CachedEntry
	if opts.Cache != nil && !opts.NoCache {
		existingCache, _ = opts.Cache.LoadFileCache(cacheSource, cacheRootKey)
	}
	if existingCache == nil {
		existingCache = make(map[string]index.CachedEntry)
	}

	seenPaths := make(map[string]struct{})
	var upserts []index.FileCacheUpdate
	var records []model.Session
	var cacheHits, cacheUpdated int

	loadWire := func(wirePath string) (cachedKimiWire, os.FileInfo, bool) {
		fi, err := os.Stat(wirePath)
		if err != nil || fi.IsDir() {
			return cachedKimiWire{}, nil, false
		}
		normWire := model.NormalizeWindowsPath(wirePath)
		seenPaths[normWire] = struct{}{}
		mtimeNS := fi.ModTime().UnixNano()
		size := fi.Size()

		var wire cachedKimiWire
		if ce, ok := existingCache[normWire]; ok && ce.MtimeNS == mtimeNS && ce.Size == size {
			if err := json.Unmarshal(ce.PayloadJSON, &wire); err == nil {
				cacheHits++
				return wire, fi, true
			}
		}
		wire = parseWireFile(wirePath)
		if payload, err := index.MarshalPayload(wire); err == nil {
			upserts = append(upserts, index.FileCacheUpdate{
				FilePath: normWire, MtimeNS: mtimeNS, Size: size, PayloadJSON: payload,
			})
		}
		cacheUpdated++
		return wire, fi, true
	}

	_ = filepath.WalkDir(sessionsRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := strings.ToLower(d.Name())
			if name == ".index-cache" || name == ".index-dirty" || name == "tasks" || name == "file-history" || name == "notify" || name == "agents" || strings.HasPrefix(name, "ctitle-") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(d.Name(), "state.json") {
			return nil
		}

		rawState, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		var st kimiState
		if err := json.Unmarshal(rawState, &st); err != nil {
			return nil
		}
		sessionDir := filepath.Dir(path)
		dirName := filepath.Base(sessionDir)
		sid := strings.TrimSpace(st.ID)
		if sid == "" {
			sid = dirName
		}
		if sid == "" || strings.HasPrefix(strings.ToLower(sid), "ctitle-") || strings.EqualFold(strings.TrimSpace(st.Custom.SessionKind), "conversation-title") {
			return nil
		}
		if deletedMap[strings.ToLower(sid)] {
			return nil
		}

		dbMeta, inDB := dmeta.byConvID[strings.ToLower(sid)]
		if root.isDesktop && dmeta.hasDB && !inDB {
			return nil
		}

		wirePath := filepath.Join(sessionDir, "agents", "main", "wire.jsonl")
		transcriptPath := model.NormalizeWindowsPath(path)
		wire, _, hasWire := loadWire(wirePath)
		if hasWire {
			transcriptPath = model.NormalizeWindowsPath(wirePath)
		}

		wsRaw := firstNonEmpty(st.Cwd, st.WorkDir, st.Custom.WorkspacePath, dbMeta.WorkspacePath)
		wsPath := model.NormalizeWindowsPath(wsRaw)
		convKey := firstNonEmpty(st.Custom.ConversationKey, dbMeta.ConversationKey)

		var title string
		if root.isDesktop {
			if inDB && !isPlaceholderDesktopTitle(dbMeta.Title) {
				title = cleanSingleLine(dbMeta.Title)
			}
			if title == "" && convKey != "" {
				if t := cleanSingleLine(dmeta.titles[convKey]); !isPlaceholderDesktopTitle(t) {
					title = t
				}
			}
			if title == "" {
				if t := cleanKimiPromptText(st.Title); !isPlaceholderDesktopTitle(t) {
					title = t
				}
			}
			if title == "" {
				title = cleanKimiPromptText(dbMeta.FirstUserText)
			}
			if title == "" {
				title = wire.FirstPrompt
			}
			if title == "" {
				title = cleanKimiPromptText(st.LastPrompt)
			}
		} else {
			title = cleanKimiPromptText(st.Title)
			if isKimiCarryContextText(title) {
				title = ""
			}
			if title == "" {
				title = wire.FirstPrompt
			}
			if title == "" || isKimiCarryContextText(title) {
				title = cleanKimiPromptText(st.LastPrompt)
			}
		}

		hasTitle := title != ""
		nativeTitle := ""
		if !root.isDesktop && hasTitle {
			nativeTitle = title
		}
		if !hasTitle {
			title = "(无标题会话)"
		}

		status := normalizeKimiStatus(st.LastTurnReason)
		if status == "" {
			status = normalizeKimiStatus(wire.LastReason)
		}
		if status == "" && convKey != "" {
			status = normalizeKimiStatus(dmeta.statuses[convKey])
		}

		lastMS := int64(st.UpdatedAtMS)
		if wire.LastTimeMS > lastMS {
			lastMS = wire.LastTimeMS
		}
		if dbMeta.UpdatedAtMS > lastMS {
			lastMS = dbMeta.UpdatedAtMS
		}
		var lastActivity time.Time
		if lastMS > 0 {
			lastActivity = time.UnixMilli(lastMS).Local()
		} else if fi, err := os.Stat(path); err == nil {
			lastActivity = fi.ModTime().Local()
		}

		modelName := wire.Model
		if modelName == "" && dbMeta.ModelAlias != "" {
			modelName = dbMeta.ModelAlias
		}

		var src, adoptedFrom, resumeCmd string
		var orcaSID, orcaTitle, kettuSID, kettuTitle string
		var orcaActive, orcaRewound, kettuActive bool
		var orcaSegCount int
		var orcaSwitches []model.OrcaSwitchEvent
		if root.isDesktop {
			src = model.SourceKimiDesktop
			resumeCmd = ""
		} else {
			nativeWS := wsPath
			hm := adapter.ResolveHostedMeta(
				"kimi", sid, "", false,
				model.SourceKimi, model.SourceT3Kimi, model.SourceOrcaKimi, model.SourceMiraKimi,
				t3Idx, orcaIdx, miraIdx,
				model.SourceKettuKimi, kettuIdx,
			)
			src = hm.Source
			adoptedFrom = hm.AdoptedFrom
			orcaSID = hm.OrcaSessionID
			orcaTitle = hm.OrcaTitle
			orcaActive = hm.OrcaActive
			orcaRewound = hm.OrcaRewound
			orcaSegCount = hm.OrcaSegmentCount
			orcaSwitches = hm.OrcaSwitches
			kettuSID = hm.KettuSessionID
			kettuTitle = hm.KettuTitle
			kettuActive = hm.KettuActive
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
			if hm.Status == "running" || (status == "" && hm.Status != "") {
				status = hm.Status
			}
			resumeCmd = buildResumeCommand(sid, nativeWS)
		}

		records = append(records, model.Session{
			Source:           src,
			SessionID:        sid,
			Title:            title,
			NativeTitle:      nativeTitle,
			HasTitle:         hasTitle,
			WorkspacePath:    wsPath,
			LastActivity:     lastActivity,
			Model:            modelName,
			HasModel:         modelName != "",
			Status:           status,
			AdoptedFrom:      adoptedFrom,
			OrcaSessionID:    orcaSID,
			OrcaTitle:        orcaTitle,
			OrcaActive:       orcaActive,
			OrcaRewound:      orcaRewound,
			OrcaSegmentCount: orcaSegCount,
			OrcaSwitches:     orcaSwitches,
			KettuSessionID:   kettuSID,
			KettuTitle:       kettuTitle,
			KettuActive:      kettuActive,
			Tokens:           wire.Tokens,
			TokenSource:      "transcript",
			Requests:         wire.Requests,
			Turns:            wire.Turns,
			TranscriptPath:   transcriptPath,
			ResumeCommand:    resumeCmd,
		})

		// Collect non-main subagent wires under <sessionDir>/agents/<agent-N>/wire.jsonl
		agentsDir := filepath.Join(sessionDir, "agents")
		if agEntries, err := os.ReadDir(agentsDir); err == nil {
			for _, ag := range agEntries {
				if !ag.IsDir() || strings.EqualFold(ag.Name(), "main") {
					continue
				}
				subWirePath := filepath.Join(agentsDir, ag.Name(), "wire.jsonl")
				subWire, subInfo, ok := loadWire(subWirePath)
				if !ok {
					continue
				}
				if subWire.Tokens.Total == 0 && subWire.Turns == 0 && subWire.Requests == 0 {
					continue
				}
				subSID := buildSubagentSessionID(sid, ag.Name())
				subTitle := subWire.FirstPrompt
				if subTitle == "" {
					subTitle = "子智能体: " + ag.Name()
				}
				subModel := subWire.Model
				if subModel == "" {
					subModel = modelName
				}
				subStatus := normalizeKimiStatus(subWire.LastReason)
				var subActivity time.Time
				if subWire.LastTimeMS > 0 {
					subActivity = time.UnixMilli(subWire.LastTimeMS).Local()
				} else if subInfo != nil {
					subActivity = subInfo.ModTime().Local()
				}
				records = append(records, model.Session{
					Source:          src,
					SessionID:       subSID,
					IsSubagent:      true,
					ParentSessionID: sid,
					Title:           subTitle,
					HasTitle:        true,
					WorkspacePath:   wsPath,
					LastActivity:    subActivity,
					Model:           subModel,
					HasModel:        subModel != "",
					Status:          subStatus,
					AdoptedFrom:     adoptedFrom,
					Tokens:          subWire.Tokens,
					TokenSource:     "transcript",
					Requests:        subWire.Requests,
					Turns:           subWire.Turns,
					TranscriptPath:  model.NormalizeWindowsPath(subWirePath),
					ResumeCommand:   "",
				})
			}
		}

		return nil
	})

	if opts.Cache != nil && !opts.NoCache {
		var deletes []string
		for oldPath := range existingCache {
			if _, ok := seenPaths[oldPath]; !ok {
				deletes = append(deletes, oldPath)
			}
		}
		_ = opts.Cache.CommitFileCache(cacheSource, cacheRootKey, upserts, deletes)
	}

	return records, cacheHits, cacheUpdated
}

func (a *Adapter) Collect(opts adapter.CollectOptions) (adapter.CollectResult, error) {
	roots, defaultDir := discoverRoots(opts.RootPath, a.mode)
	health := model.SourceHealth{
		Source:  a.Name(),
		Label:   a.Label(),
		DataDir: defaultDir,
	}
	if len(roots) == 0 {
		return adapter.CollectResult{Health: health}, nil
	}
	health.Exists = true

	var t3Idx *t3meta.Index
	var orcaIdx *orcameta.Index
	var miraIdx *mirameta.Index
	var kettuIdx *kettumeta.Index
	needHostedMeta := a.mode != model.SourceKimiDesktop
	if needHostedMeta {
		metaHint := roots[0].kimiHome
		t3Idx = t3meta.Load(opts.RootPath == "", metaHint)
		orcaIdx = orcameta.Load(opts.RootPath == "", metaHint)
		miraIdx = mirameta.Load(opts.RootPath == "", metaHint)
		kettuIdx = kettumeta.Load(opts.RootPath == "", metaHint)
	}

	var allRecords []model.Session
	var totalHits, totalUpdated int
	for _, root := range roots {
		recs, hits, updated := collectRoot(root, opts, t3Idx, orcaIdx, miraIdx, kettuIdx)
		allRecords = append(allRecords, recs...)
		totalHits += hits
		totalUpdated += updated
	}

	health.RecordCount = len(allRecords)
	return adapter.CollectResult{
		Health:       health,
		Sessions:     allRecords,
		CacheHits:    totalHits,
		CacheUpdated: totalUpdated,
	}, nil
}
