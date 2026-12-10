package gemini

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter"
	"github.com/iuuunlyk/AgentSessionQuery/internal/index"
	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
)

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string  { return model.SourceGemini }
func (a *Adapter) Label() string { return "Gemini CLI" }

func loadProjectsMap(rootPath string) map[string]string {
	slugToPath := make(map[string]string)
	pj := filepath.Join(rootPath, "projects.json")
	raw, err := os.ReadFile(pj)
	if err != nil {
		return slugToPath
	}
	var obj struct {
		Projects map[string]string `json:"projects"`
	}
	if err := json.Unmarshal(raw, &obj); err == nil {
		for ws, slug := range obj.Projects {
			if slug != "" && ws != "" {
				slugToPath[strings.ToLower(slug)] = model.NormalizeWindowsPath(ws)
			}
		}
	}
	return slugToPath
}

func resolveProjectWorkspace(projDir string, slugMap map[string]string) string {
	pr := filepath.Join(projDir, ".project_root")
	if raw, err := os.ReadFile(pr); err == nil {
		if s := strings.TrimSpace(string(raw)); s != "" {
			return model.NormalizeWindowsPath(s)
		}
	}
	slug := strings.ToLower(filepath.Base(projDir))
	if ws, ok := slugMap[slug]; ok {
		return ws
	}
	return ""
}

func extractGeminiContentText(content any) string {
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
				}
			case string:
				if it != "" {
					parts = append(parts, it)
				}
			}
		}
		return strings.Join(parts, " ")
	case map[string]any:
		if t, ok := c["text"].(string); ok {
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

type geminiSessionFile struct {
	SessionID   string `json:"sessionId"`
	StartTime   string `json:"startTime"`
	LastUpdated string `json:"lastUpdated"`
	Kind        string `json:"kind"`
	Summary     string `json:"summary"`
	Messages    []struct {
		Type    string `json:"type"`
		Content any    `json:"content"`
		Model   string `json:"model"`
		Tokens  *struct {
			Input    int64 `json:"input"`
			Output   int64 `json:"output"`
			Cached   int64 `json:"cached"`
			Thoughts int64 `json:"thoughts"`
			Tool     int64 `json:"tool"`
			Total    int64 `json:"total"`
		} `json:"tokens"`
	} `json:"messages"`
}

type cachedGeminiSession struct {
	SessionID      string               `json:"sid"`
	Title          string               `json:"title"`
	Model          string               `json:"model"`
	IsSubagent     bool                 `json:"is_subagent"`
	LastActivityMS int64                `json:"last_activity_ms"`
	Tokens         model.TokenBreakdown `json:"tokens"`
	Requests       int64                `json:"requests"`
	Turns          int64                `json:"turns"`
}

func parseGeminiTime(raw string) time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.Local()
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.Local()
	}
	return time.Time{}
}

func parseGeminiSessionFile(path string, fileMod time.Time) (cachedGeminiSession, bool) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return cachedGeminiSession{}, false
	}
	var obj geminiSessionFile
	if err := json.Unmarshal(raw, &obj); err != nil {
		return cachedGeminiSession{}, false
	}

	sid := strings.TrimSpace(obj.SessionID)
	if sid == "" {
		base := filepath.Base(path)
		sid = strings.TrimSuffix(base, ".json")
	}

	var firstUser string
	var lastModel string
	var tokens model.TokenBreakdown
	var requests, turns int64

	for _, m := range obj.Messages {
		if m.Type == "user" {
			turns++
			if firstUser == "" {
				txt := strings.Join(strings.Fields(extractGeminiContentText(m.Content)), " ")
				if txt != "" {
					firstUser = truncateRunes(txt, 42)
				}
			}
		}
		if m.Model != "" && m.Model != "<synthetic>" {
			lastModel = m.Model
		}
		if m.Tokens != nil {
			rawInput := maxZero(m.Tokens.Input)
			rawCached := maxZero(m.Tokens.Cached)
			outp := maxZero(m.Tokens.Output) + maxZero(m.Tokens.Tool)
			reason := maxZero(m.Tokens.Thoughts)

			// In Gemini CLI session JSON, input includes cached (verified: input + output + thoughts == total).
			cacheRead := rawCached
			if rawInput < cacheRead {
				cacheRead = rawInput
			}
			inputExcl := rawInput - cacheRead
			if inputExcl < 0 {
				inputExcl = 0
			}
			stepTotal := inputExcl + outp + cacheRead + reason
			if stepTotal > 0 {
				tokens.Input += inputExcl
				tokens.Output += outp
				tokens.CacheRead += cacheRead
				tokens.Reasoning += reason
				tokens.Total += stepTotal
				requests++
			}
		}
	}

	title := strings.TrimSpace(obj.Summary)
	if title == "" {
		title = firstUser
	}
	if title == "" {
		title = "(无标题会话)"
	}

	lastAct := parseGeminiTime(obj.LastUpdated)
	if lastAct.IsZero() {
		lastAct = parseGeminiTime(obj.StartTime)
	}
	if lastAct.IsZero() {
		lastAct = fileMod.Local()
	}

	isSub := obj.Kind != "" && !strings.EqualFold(obj.Kind, "main")

	return cachedGeminiSession{
		SessionID:      sid,
		Title:          title,
		Model:          lastModel,
		IsSubagent:     isSub,
		LastActivityMS: lastAct.UnixMilli(),
		Tokens:         tokens,
		Requests:       requests,
		Turns:          turns,
	}, true
}

func maxZero(v int64) int64 {
	if v < 0 {
		return 0
	}
	return v
}

func (a *Adapter) Collect(opts adapter.CollectOptions) (adapter.CollectResult, error) {
	rootPath := opts.RootPath
	if rootPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return adapter.CollectResult{}, err
		}
		rootPath = filepath.Join(home, ".gemini")
	}
	absRoot, err := filepath.Abs(rootPath)
	if err == nil {
		rootPath = absRoot
	}

	health := model.SourceHealth{
		Source:  model.SourceGemini,
		Label:   a.Label(),
		DataDir: rootPath,
	}
	if _, err := os.Stat(rootPath); err != nil {
		return adapter.CollectResult{Health: health}, nil
	}
	health.Exists = true

	tmpDir := filepath.Join(rootPath, "tmp")
	if fi, err := os.Stat(tmpDir); err != nil || !fi.IsDir() {
		return adapter.CollectResult{Health: health}, nil
	}

	slugMap := loadProjectsMap(rootPath)
	rootKey := strings.ToLower(rootPath)

	var existingCache map[string]index.CachedEntry
	if opts.Cache != nil && !opts.NoCache {
		existingCache, _ = opts.Cache.LoadFileCache(model.SourceGemini, rootKey)
	}
	if existingCache == nil {
		existingCache = make(map[string]index.CachedEntry)
	}

	seenPaths := make(map[string]struct{})
	var upserts []index.FileCacheUpdate
	var sessions []model.Session
	var cacheHits, cacheUpdated int

	_ = filepath.WalkDir(tmpDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		name := d.Name()
		if !strings.HasPrefix(name, "session-") || !strings.HasSuffix(strings.ToLower(name), ".json") {
			return nil
		}
		parent := filepath.Dir(path)
		if !strings.EqualFold(filepath.Base(parent), "chats") {
			return nil
		}
		projDir := filepath.Dir(parent)
		info, err := d.Info()
		if err != nil {
			return nil
		}

		normPath := model.NormalizeWindowsPath(path)
		seenPaths[normPath] = struct{}{}
		mtimeNS := info.ModTime().UnixNano()
		size := info.Size()

		var parsed cachedGeminiSession
		ok := false
		if ce, found := existingCache[normPath]; found && ce.MtimeNS == mtimeNS && ce.Size == size {
			if err := json.Unmarshal(ce.PayloadJSON, &parsed); err == nil && parsed.SessionID != "" {
				cacheHits++
				ok = true
			}
		}
		if !ok {
			parsed, ok = parseGeminiSessionFile(path, info.ModTime())
			if !ok {
				return nil
			}
			if payload, err := index.MarshalPayload(parsed); err == nil {
				upserts = append(upserts, index.FileCacheUpdate{
					FilePath: normPath, MtimeNS: mtimeNS, Size: size, PayloadJSON: payload,
				})
			}
			cacheUpdated++
		}

		wsPath := resolveProjectWorkspace(projDir, slugMap)
		sessions = append(sessions, model.Session{
			Source:         model.SourceGemini,
			SessionID:      parsed.SessionID,
			IsSubagent:     parsed.IsSubagent,
			Title:          parsed.Title,
			NativeTitle:    nativeGeminiTitle(parsed),
			HasTitle:       true,
			WorkspacePath:  wsPath,
			LastActivity:   time.UnixMilli(parsed.LastActivityMS).Local(),
			Model:          parsed.Model,
			HasModel:       parsed.Model != "",
			Tokens:         parsed.Tokens,
			TokenSource:    "transcript",
			Requests:       parsed.Requests,
			Turns:          parsed.Turns,
			TranscriptPath: normPath,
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
		_ = opts.Cache.CommitFileCache(model.SourceGemini, rootKey, upserts, deletes)
	}

	health.RecordCount = len(sessions)
	return adapter.CollectResult{
		Health:       health,
		Sessions:     sessions,
		CacheHits:    cacheHits,
		CacheUpdated: cacheUpdated,
	}, nil
}

func nativeGeminiTitle(p cachedGeminiSession) string {
	if p.IsSubagent || p.Title == "" || p.Title == "(无标题会话)" {
		return ""
	}
	return p.Title
}
