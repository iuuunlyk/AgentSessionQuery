package agy

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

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
	mode string // "" (all) | model.SourceAntigravity | model.SourceAgyDesktop | model.SourceT3Agy | model.SourceOrcaAgy | model.SourceMiraAgy
}

func New() *Adapter            { return &Adapter{} }
func NewNativeOnly() *Adapter  { return &Adapter{mode: model.SourceAntigravity} }
func NewDesktopOnly() *Adapter { return &Adapter{mode: model.SourceAgyDesktop} }
func NewT3Only() *Adapter      { return &Adapter{mode: model.SourceT3Agy} }
func NewOrcaOnly() *Adapter    { return &Adapter{mode: model.SourceOrcaAgy} }
func NewMiraOnly() *Adapter    { return &Adapter{mode: model.SourceMiraAgy} }

func (a *Adapter) Name() string {
	if a.mode != "" {
		return a.mode
	}
	return model.SourceAgy
}

func (a *Adapter) Label() string {
	switch a.mode {
	case model.SourceAntigravity:
		return "Antigravity"
	case model.SourceAgyDesktop:
		return "Antigravity Desktop"
	case model.SourceT3Agy:
		return "T3 Code (Antigravity)"
	case model.SourceOrcaAgy:
		return "Orca (Antigravity)"
	case model.SourceMiraAgy:
		return "Mira (Antigravity)"
	default:
		return "Antigravity (agy)"
	}
}

var reUserRequestBlock = regexp.MustCompile(`(?is)<user_request>\s*(.*?)\s*</user_request>`)

type agyRootSpec struct {
	rootDir string
	source  string // model.SourceAntigravity | model.SourceT3Agy
}

func isAgyRootDir(dir string) bool {
	if fi, err := os.Stat(filepath.Join(dir, "conversation_summaries.db")); err == nil && !fi.IsDir() {
		return true
	}
	if fi, err := os.Stat(filepath.Join(dir, "brain")); err == nil && fi.IsDir() {
		return true
	}
	return false
}

func appendOrcaAgySessionRoots(roots []agyRootSpec, seenRoot map[string]struct{}, baseDir string) []agyRootSpec {
	if strings.TrimSpace(baseDir) == "" {
		return roots
	}
	entries, err := os.ReadDir(baseDir)
	if err != nil {
		return roots
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		sub := filepath.Join(baseDir, e.Name())
		if !isAgyRootDir(sub) {
			continue
		}
		low := strings.ToLower(filepath.Clean(sub))
		if _, dup := seenRoot[low]; dup {
			continue
		}
		seenRoot[low] = struct{}{}
		roots = append(roots, agyRootSpec{rootDir: sub, source: model.SourceOrcaAgy})
	}
	return roots
}

func discoverRoots(rootOverride, mode string) []agyRootSpec {
	if strings.TrimSpace(rootOverride) != "" {
		abs, err := filepath.Abs(rootOverride)
		if err != nil {
			abs = rootOverride
		}
		low := strings.ToLower(abs)
		if strings.Contains(low, "agy-sessions") {
			if isAgyRootDir(abs) {
				return []agyRootSpec{{rootDir: abs, source: model.SourceOrcaAgy}}
			}
			var orcaRoots []agyRootSpec
			orcaRoots = appendOrcaAgySessionRoots(orcaRoots, make(map[string]struct{}), abs)
			if len(orcaRoots) > 0 {
				return orcaRoots
			}
			return []agyRootSpec{{rootDir: abs, source: model.SourceOrcaAgy}}
		}
		baseName := strings.ToLower(filepath.Base(abs))
		src := model.SourceAntigravity
		switch {
		case mode == model.SourceAgyDesktop:
			src = model.SourceAgyDesktop
		case strings.Contains(low, "antigravity-cli"):
			src = model.SourceAntigravity
		case strings.Contains(low, "antigravity-acp") || strings.Contains(low, `\.t3\userdata\providers\antigravity`):
			src = model.SourceT3Agy
		case baseName == "antigravity" || strings.Contains(low, "agy-desktop") || strings.Contains(low, "antigravity-desktop"):
			src = model.SourceAgyDesktop
		case mode != "":
			src = mode
		}
		return []agyRootSpec{{rootDir: abs, source: src}}
	}

	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	var roots []agyRootSpec
	seenRoot := make(map[string]struct{})

	if mode == "" || mode == model.SourceAntigravity || mode == model.SourceOrcaAgy || mode == model.SourceMiraAgy {
		cliRoot := filepath.Join(home, ".gemini", "antigravity-cli")
		if fi, err := os.Stat(cliRoot); err == nil && fi.IsDir() {
			seenRoot[strings.ToLower(filepath.Clean(cliRoot))] = struct{}{}
			roots = append(roots, agyRootSpec{rootDir: cliRoot, source: model.SourceAntigravity})
		}
	}

	if mode == "" || mode == model.SourceAgyDesktop {
		desktopRoot := filepath.Join(home, ".gemini", "antigravity")
		if fi, err := os.Stat(desktopRoot); err == nil && fi.IsDir() {
			low := strings.ToLower(filepath.Clean(desktopRoot))
			if _, dup := seenRoot[low]; !dup {
				seenRoot[low] = struct{}{}
				roots = append(roots, agyRootSpec{rootDir: desktopRoot, source: model.SourceAgyDesktop})
			}
		}
	}

	if mode == "" || mode == model.SourceOrcaAgy {
		if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
			roots = appendOrcaAgySessionRoots(roots, seenRoot, filepath.Join(appData, "orca", "agy-sessions"))
		}
		if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
			roots = appendOrcaAgySessionRoots(roots, seenRoot, filepath.Join(cfgDir, "orca", "agy-sessions"))
		}
		roots = appendOrcaAgySessionRoots(roots, seenRoot, filepath.Join(home, "AppData", "Roaming", "orca", "agy-sessions"))
	}

	if mode == "" || mode == model.SourceT3Agy {
		t3Base := filepath.Join(home, ".t3", "userdata", "providers", "antigravity")
		if entries, err := os.ReadDir(t3Base); err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				acpRoot := filepath.Join(t3Base, e.Name(), "antigravity-acp")
				if fi, err := os.Stat(acpRoot); err == nil && fi.IsDir() {
					roots = append(roots, agyRootSpec{rootDir: acpRoot, source: model.SourceT3Agy})
				}
			}
		}
	}
	return roots
}

func decodeWorkspaceURIs(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	var uris []string
	if err := json.Unmarshal([]byte(raw), &uris); err != nil || len(uris) == 0 {
		return ""
	}
	uStr := strings.TrimSpace(uris[0])
	if uStr == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(uStr), "file://") {
		if u, err := url.Parse(uStr); err == nil {
			p := u.Path
			if unesc, err := url.PathUnescape(p); err == nil {
				p = unesc
			}
			// On Windows file:///D:/foo -> /D:/foo -> D:\foo
			if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
				p = p[1:]
			}
			return model.NormalizeWindowsPath(p)
		}
	}
	return model.NormalizeWindowsPath(uStr)
}

func normalizeStatus(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	s = strings.TrimPrefix(s, "CASCADE_RUN_STATUS_")
	return strings.ToLower(s)
}

func parseAgyDateTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" || strings.HasPrefix(s, "0001-01-01") {
		return time.Time{}
	}
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999-07:00",
		"2006-01-02 15:04:05.999999999+00:00",
		"2006-01-02 15:04:05-07:00",
		"2006-01-02 15:04:05+00:00",
		"2006-01-02 15:04:05",
	}
	for _, layout := range layouts {
		if t, err := time.Parse(layout, s); err == nil {
			if t.Year() <= 1 {
				return time.Time{}
			}
			return t.Local()
		}
	}
	return time.Time{}
}

func truncateRunes(s string, maxRunes int) string {
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	return string([]rune(s)[:maxRunes])
}

func cleanFirstUserPrompt(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return ""
	}
	if m := reUserRequestBlock.FindStringSubmatch(raw); len(m) == 2 {
		raw = m[1]
	}
	s := strings.Join(strings.Fields(raw), " ")
	if strings.HasPrefix(s, "<t3_code_instructions>") || strings.HasPrefix(s, "<USER_REQUEST>") {
		return ""
	}
	return truncateRunes(s, 42)
}

type cachedAgyTranscript struct {
	Model          string               `json:"model"`
	FirstUser      string               `json:"first_user"`
	LastActivityMS int64                `json:"last_activity_ms"`
	Tokens         model.TokenBreakdown `json:"tokens"`
	Requests       int64                `json:"requests"`
	Turns          int64                `json:"turns"`
}

type agyTranscriptLine struct {
	Source           string `json:"source"`
	Type             string `json:"type"`
	CreatedAt        string `json:"created_at"`
	Model            string `json:"model"`
	Content          string `json:"content"`
	InputTokens      int64  `json:"input_tokens"`
	CacheReadTokens  int64  `json:"cache_read_tokens"`
	CacheWriteTokens int64  `json:"cache_write_tokens"`
	OutputTokens     int64  `json:"output_tokens"`
	ThinkingTokens   int64  `json:"thinking_tokens"`
	ReasoningTokens  int64  `json:"reasoning_tokens"`
}

func parseAgyTranscript(path string) cachedAgyTranscript {
	var res cachedAgyTranscript
	var lastTS time.Time

	_ = adapter.ScanLines(path, func(line []byte) {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 {
			return
		}
		var o agyTranscriptLine
		if err := json.Unmarshal(trimmed, &o); err != nil {
			return
		}
		if o.CreatedAt != "" {
			if t := parseAgyDateTime(o.CreatedAt); !t.IsZero() {
				if t.After(lastTS) {
					lastTS = t
				}
			}
		}
		if o.Model != "" && o.Model != "<synthetic>" {
			res.Model = o.Model
		}
		if o.Type == "USER_INPUT" || o.Source == "USER_EXPLICIT" {
			res.Turns++
			if res.FirstUser == "" && o.Content != "" {
				if cleaned := cleanFirstUserPrompt(o.Content); cleaned != "" {
					res.FirstUser = cleaned
				}
			}
		}

		inp := maxZero(o.InputTokens)
		outp := maxZero(o.OutputTokens)
		cr := maxZero(o.CacheReadTokens)
		cw := maxZero(o.CacheWriteTokens)
		rs := maxZero(o.ReasoningTokens)
		if o.ThinkingTokens > rs {
			rs = o.ThinkingTokens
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
	})

	if !lastTS.IsZero() {
		res.LastActivityMS = lastTS.UnixMilli()
	}
	return res
}

func maxZero(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}

type summaryRow struct {
	conversationID string
	title          string
	preview        string
	stepCount      int64
	lastModified   string
	workspaceURIs  string
	status         string
	parentID       string
	appDataDir     string
	rowSource      string
	projectID      string
}

func readSummariesDB(dbPath string) ([]summaryRow, error) {
	if _, err := os.Stat(dbPath); err != nil {
		return nil, nil
	}
	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)", filepath.ToSlash(dbPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	hasSourceCol := false
	hasProjectCol := false
	if infoRows, err := db.Query(`PRAGMA table_info(conversation_summaries)`); err == nil {
		for infoRows.Next() {
			var cid int
			var name, ctype string
			var notnull, pk int
			var dflt sql.NullString
			if err := infoRows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err == nil {
				switch strings.ToLower(strings.TrimSpace(name)) {
				case "source":
					hasSourceCol = true
				case "project_id":
					hasProjectCol = true
				}
			}
		}
		infoRows.Close()
	}

	sourceExpr := "''"
	if hasSourceCol {
		sourceExpr = "COALESCE(source, '')"
	}
	projectExpr := "''"
	if hasProjectCol {
		projectExpr = "COALESCE(project_id, '')"
	}

	query := fmt.Sprintf(`
		SELECT conversation_id, COALESCE(title, ''), COALESCE(preview, ''),
		       COALESCE(step_count, 0), COALESCE(CAST(last_modified_time AS TEXT), ''),
		       COALESCE(workspace_uris, ''), COALESCE(status, ''),
		       COALESCE(parent_conversation_id, ''), COALESCE(app_data_dir, ''),
		       %s, %s
		FROM conversation_summaries
	`, sourceExpr, projectExpr)

	rows, err := db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []summaryRow
	for rows.Next() {
		var r summaryRow
		if err := rows.Scan(
			&r.conversationID, &r.title, &r.preview,
			&r.stepCount, &r.lastModified,
			&r.workspaceURIs, &r.status,
			&r.parentID, &r.appDataDir,
			&r.rowSource, &r.projectID,
		); err != nil {
			continue
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (a *Adapter) Collect(opts adapter.CollectOptions) (adapter.CollectResult, error) {
	roots := discoverRoots(opts.RootPath, a.mode)
	defaultDir := opts.RootPath
	if defaultDir == "" {
		if home, err := os.UserHomeDir(); err == nil {
			cliDir := filepath.Join(home, ".gemini", "antigravity-cli")
			desktopDir := filepath.Join(home, ".gemini", "antigravity")
			t3Dir := filepath.Join(home, ".t3", "userdata", "providers", "antigravity")
			switch a.mode {
			case model.SourceAntigravity, model.SourceMiraAgy:
				defaultDir = cliDir
			case model.SourceAgyDesktop:
				defaultDir = desktopDir
			case model.SourceOrcaAgy:
				if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
					defaultDir = cliDir + " + " + filepath.Join(appData, "orca", "agy-sessions")
				} else {
					defaultDir = cliDir
				}
			case model.SourceT3Agy:
				defaultDir = t3Dir
			default:
				defaultDir = cliDir + " + " + desktopDir + " + " + t3Dir
			}
		}
	}
	health := model.SourceHealth{
		Source:  a.Name(),
		Label:   a.Label(),
		DataDir: defaultDir,
		Exists:  len(roots) > 0,
	}
	if len(roots) == 0 {
		return adapter.CollectResult{Health: health}, nil
	}

	var allSessions []model.Session
	var totalHits, totalUpdated int
	seenIdx := make(map[string]int)
	upsertSession := func(sess model.Session) {
		if idx, dup := seenIdx[sess.SessionID]; dup {
			prev := allSessions[idx]
			better := sess.LastActivity.After(prev.LastActivity) ||
				(sess.LastActivity.Equal(prev.LastActivity) && (sess.Tokens.Total > prev.Tokens.Total || sess.Requests > prev.Requests))
			if better {
				if sess.OrcaSessionID == "" && prev.OrcaSessionID != "" {
					sess.OrcaSessionID = prev.OrcaSessionID
					sess.OrcaTitle = prev.OrcaTitle
					sess.OrcaActive = prev.OrcaActive
					sess.OrcaRewound = prev.OrcaRewound
					sess.OrcaSegmentCount = prev.OrcaSegmentCount
					sess.OrcaSwitches = prev.OrcaSwitches
				}
				if sess.KettuSessionID == "" && prev.KettuSessionID != "" {
					sess.KettuSessionID = prev.KettuSessionID
					sess.KettuTitle = prev.KettuTitle
					sess.KettuActive = prev.KettuActive
				}
				allSessions[idx] = sess
			} else {
				changed := false
				if prev.OrcaSessionID == "" && sess.OrcaSessionID != "" {
					prev.OrcaSessionID = sess.OrcaSessionID
					prev.OrcaTitle = sess.OrcaTitle
					prev.OrcaActive = sess.OrcaActive
					prev.OrcaRewound = sess.OrcaRewound
					prev.OrcaSegmentCount = sess.OrcaSegmentCount
					prev.OrcaSwitches = sess.OrcaSwitches
					changed = true
				}
				if prev.KettuSessionID == "" && sess.KettuSessionID != "" {
					prev.KettuSessionID = sess.KettuSessionID
					prev.KettuTitle = sess.KettuTitle
					prev.KettuActive = sess.KettuActive
					changed = true
				}
				if changed {
					allSessions[idx] = prev
				}
			}
			return
		}
		seenIdx[sess.SessionID] = len(allSessions)
		allSessions = append(allSessions, sess)
	}

	kettuIdx := kettumeta.Load(opts.RootPath == "", opts.RootPath)
	for _, root := range roots {
		rootKey := strings.ToLower(root.rootDir)
		var existingCache map[string]index.CachedEntry
		if opts.Cache != nil && !opts.NoCache {
			existingCache, _ = opts.Cache.LoadFileCache(model.SourceAgy, rootKey)
		}
		if existingCache == nil {
			existingCache = make(map[string]index.CachedEntry)
		}

		// Map brain/<id>/.system_generated/logs/transcript.jsonl
		brainDir := filepath.Join(root.rootDir, "brain")
		transcriptMap := make(map[string]string)
		if entries, err := os.ReadDir(brainDir); err == nil {
			for _, e := range entries {
				if !e.IsDir() {
					continue
				}
				tp := filepath.Join(brainDir, e.Name(), ".system_generated", "logs", "transcript.jsonl")
				if fi, err := os.Stat(tp); err == nil && !fi.IsDir() {
					transcriptMap[e.Name()] = tp
				}
			}
		}

		// Map conversations/<id>.* for desktop local-entity verification (filters CLI mirrors)
		localConvIDs := make(map[string]struct{})
		if root.source == model.SourceAgyDesktop {
			convDir := filepath.Join(root.rootDir, "conversations")
			if entries, err := os.ReadDir(convDir); err == nil {
				for _, e := range entries {
					name := e.Name()
					if ext := filepath.Ext(name); ext != "" {
						name = strings.TrimSuffix(name, ext)
					}
					if name != "" {
						localConvIDs[name] = struct{}{}
					}
				}
			}
		}

		seenPaths := make(map[string]struct{})
		var upserts []index.FileCacheUpdate

		loadTranscript := func(cid string) (*cachedAgyTranscript, string, time.Time) {
			tp, ok := transcriptMap[cid]
			if !ok {
				return nil, "", time.Time{}
			}
			fi, err := os.Stat(tp)
			if err != nil {
				return nil, "", time.Time{}
			}
			normPath := model.NormalizeWindowsPath(tp)
			seenPaths[normPath] = struct{}{}
			mtimeNS := fi.ModTime().UnixNano()
			size := fi.Size()

			if ce, ok := existingCache[normPath]; ok && ce.MtimeNS == mtimeNS && ce.Size == size {
				var tr cachedAgyTranscript
				if err := json.Unmarshal(ce.PayloadJSON, &tr); err == nil {
					totalHits++
					return &tr, normPath, fi.ModTime().Local()
				}
			}
			tr := parseAgyTranscript(tp)
			if payload, err := index.MarshalPayload(tr); err == nil {
				upserts = append(upserts, index.FileCacheUpdate{
					FilePath: normPath, MtimeNS: mtimeNS, Size: size, PayloadJSON: payload,
				})
			}
			totalUpdated++
			return &tr, normPath, fi.ModTime().Local()
		}

		dbPath := filepath.Join(root.rootDir, "conversation_summaries.db")
		summaries, _ := readSummariesDB(dbPath)
		inDB := make(map[string]struct{}, len(summaries))

		var t3Idx *t3meta.Index
		if root.source == model.SourceT3Agy {
			t3Idx = t3meta.Load(opts.RootPath == "", root.rootDir)
		}
		var orcaIdx *orcameta.Index
		var miraIdx *mirameta.Index
		if root.source == model.SourceAntigravity || root.source == model.SourceOrcaAgy {
			orcaIdx = orcameta.Load(opts.RootPath == "", root.rootDir)
			miraIdx = mirameta.Load(opts.RootPath == "", root.rootDir)
		}

		for _, s := range summaries {
			inDB[s.conversationID] = struct{}{}
			tr, normTrPath, fileMod := loadTranscript(s.conversationID)

			// For Antigravity Desktop (~/.gemini/antigravity), skip CLI conversations mirrored into the desktop summary DB.
			if root.source == model.SourceAgyDesktop {
				if strings.EqualFold(strings.TrimSpace(s.rowSource), "CORTEX_TRAJECTORY_SOURCE_CLI") {
					continue
				}
				if strings.EqualFold(strings.TrimSpace(s.appDataDir), "antigravity-cli") {
					continue
				}
				if strings.EqualFold(strings.TrimSpace(s.projectID), "default-cli-project") && tr == nil {
					if _, hasLocalConv := localConvIDs[s.conversationID]; !hasLocalConv {
						continue
					}
				}
			}

			// Filter out empty probe sessions (step_count == 0 and no transcript)
			if s.stepCount == 0 && tr == nil {
				continue
			}

			src := root.source
			if strings.EqualFold(s.appDataDir, "antigravity-acp") {
				src = model.SourceT3Agy
			} else if strings.EqualFold(s.appDataDir, "antigravity-cli") && root.source != model.SourceOrcaAgy && root.source != model.SourceAgyDesktop {
				src = model.SourceAntigravity
			}

			nativeTitle := strings.TrimSpace(s.title)
			if nativeTitle == "" {
				prev := strings.TrimSpace(s.preview)
				if prev != "" && !strings.HasPrefix(prev, "<t3_code_instructions>") && !strings.HasPrefix(prev, "<USER_REQUEST>") {
					nativeTitle = truncateRunes(prev, 42)
				}
			}
			if nativeTitle == "" && tr != nil && tr.FirstUser != "" {
				nativeTitle = tr.FirstUser
			}

			wsPath := decodeWorkspaceURIs(s.workspaceURIs)
			title := ""
			fallbackTitle := ""
			status := normalizeStatus(s.status)
			adoptedFrom := ""
			var orcaSID, orcaTitle string
			var orcaActive, orcaRewound bool
			var orcaSegCount int
			var orcaSwitches []model.OrcaSwitchEvent
			var kettuSID, kettuTitle string
			var kettuActive bool

			if src == model.SourceT3Agy && t3Idx != nil {
				if tTitle := t3Idx.LookupTitle("antigravity", s.conversationID); tTitle != "" {
					title = tTitle
				}
			} else if (src == model.SourceAntigravity || src == model.SourceOrcaAgy) && (orcaIdx != nil || miraIdx != nil || kettuIdx != nil) {
				hm := adapter.ResolveHostedMeta(
					"antigravity", s.conversationID, s.parentID, s.parentID != "",
					src, model.SourceT3Agy, model.SourceOrcaAgy, model.SourceMiraAgy,
					nil, orcaIdx, miraIdx,
					model.SourceKettuAgy, kettuIdx,
				)
				if hm.Matched {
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
					}
					fallbackTitle = hm.FallbackTitle
					if hm.Workdir != "" && (hm.HostName == model.HostKettu || wsPath == "") {
						wsPath = model.NormalizeWindowsPath(hm.Workdir)
					}
					if hm.Status == "running" || (status == "" && hm.Status != "") {
						status = hm.Status
					}
				}
			}

			if a.mode != "" && src != a.mode {
				continue
			}

			if title == "" {
				title = nativeTitle
			}
			if title == "" {
				title = fallbackTitle
			}
			if title == "" {
				title = "(无标题会话)"
			}
			if s.parentID != "" {
				nativeTitle = ""
			}

			lastAct := parseAgyDateTime(s.lastModified)
			if tr != nil && tr.LastActivityMS > 0 {
				tTr := time.UnixMilli(tr.LastActivityMS).Local()
				if lastAct.IsZero() || tTr.After(lastAct) {
					lastAct = tTr
				}
			}
			if lastAct.IsZero() && !fileMod.IsZero() {
				lastAct = fileMod
			}

			var tokens model.TokenBreakdown
			var modelName string
			var reqs, turns int64
			if tr != nil {
				tokens = tr.Tokens
				modelName = tr.Model
				reqs = tr.Requests
				turns = tr.Turns
			}

			upsertSession(model.Session{
				Source:           src,
				SessionID:        s.conversationID,
				IsSubagent:       s.parentID != "",
				ParentSessionID:  s.parentID,
				Title:            title,
				NativeTitle:      nativeTitle,
				HasTitle:         true,
				WorkspacePath:    wsPath,
				LastActivity:     lastAct,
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
				Tokens:           tokens,
				TokenSource:      "transcript",
				Requests:         reqs,
				Turns:            turns,
				TranscriptPath:   normTrPath,
			})
		}

		// Also include any brain/<id>/transcript.jsonl missing from summaries DB (e.g. newly started session)
		for cid := range transcriptMap {
			if _, ok := inDB[cid]; ok {
				continue
			}
			tr, normTrPath, fileMod := loadTranscript(cid)
			if tr == nil || (tr.Tokens.Total == 0 && tr.Turns == 0) {
				continue
			}
			src := root.source
			nativeTitle := tr.FirstUser
			title := ""
			fallbackTitle := ""
			wsPath := ""
			status := ""
			adoptedFrom := ""
			var orcaSID, orcaTitle string
			var orcaActive, orcaRewound bool
			var orcaSegCount int
			var orcaSwitches []model.OrcaSwitchEvent
			var kettuSID, kettuTitle string
			var kettuActive bool
			if src == model.SourceT3Agy && t3Idx != nil {
				title = t3Idx.LookupTitle("antigravity", cid)
			} else if (src == model.SourceAntigravity || src == model.SourceOrcaAgy) && (orcaIdx != nil || miraIdx != nil || kettuIdx != nil) {
				hm := adapter.ResolveHostedMeta(
					"antigravity", cid, "", false,
					src, model.SourceT3Agy, model.SourceOrcaAgy, model.SourceMiraAgy,
					nil, orcaIdx, miraIdx,
					model.SourceKettuAgy, kettuIdx,
				)
				if hm.Matched {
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
					title = hm.Title
					fallbackTitle = hm.FallbackTitle
					if hm.Workdir != "" {
						wsPath = model.NormalizeWindowsPath(hm.Workdir)
					}
					status = hm.Status
				}
			}
			if a.mode != "" && src != a.mode {
				continue
			}
			if title == "" {
				title = nativeTitle
			}
			if title == "" {
				title = fallbackTitle
			}
			if title == "" {
				title = "(无标题会话)"
			}
			lastAct := fileMod
			if tr.LastActivityMS > 0 {
				lastAct = time.UnixMilli(tr.LastActivityMS).Local()
			}
			upsertSession(model.Session{
				Source:           src,
				SessionID:        cid,
				Title:            title,
				NativeTitle:      nativeTitle,
				HasTitle:         true,
				WorkspacePath:    wsPath,
				LastActivity:     lastAct,
				Model:            tr.Model,
				HasModel:         tr.Model != "",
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
				Tokens:           tr.Tokens,
				TokenSource:      "transcript",
				Requests:         tr.Requests,
				Turns:            tr.Turns,
				TranscriptPath:   normTrPath,
			})
		}

		if opts.Cache != nil && !opts.NoCache {
			var deletes []string
			for oldPath := range existingCache {
				if _, ok := seenPaths[oldPath]; !ok {
					deletes = append(deletes, oldPath)
				}
			}
			_ = opts.Cache.CommitFileCache(model.SourceAgy, rootKey, upserts, deletes)
		}
	}

	health.RecordCount = len(allSessions)
	return adapter.CollectResult{
		Health:       health,
		Sessions:     allSessions,
		CacheHits:    totalHits,
		CacheUpdated: totalUpdated,
	}, nil
}
