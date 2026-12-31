package kettumeta

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

// SessionInfo holds Kettu desktop metadata associated with a native provider session segment.
type SessionInfo struct {
	Provider         string // Canonical provider: antigravity | claude | codex | kimi | codebuddy | gemini
	NativeSessionID  string // Raw native session ID recorded in sessions.json
	KettuSessionID   string // Kettu logical session UUID (sessions[].id)
	Title            string // Kettu sidebar title (customTitle preferred over title)
	Workdir          string // Kettu projectPath
	Status           string // "running" when listed in running-sessions.json; "" otherwise
	UpdatedAtMS      int64
	Adopted          bool // True when importInfo.tier == "replica" (context carried into a new native session)
	IsCurrentSegment bool // True for main acpSessionId segment; false for earlier[].acpSessionId segment
}

// Index maps canonical provider -> normalized native session ID -> SessionInfo.
type Index struct {
	byProvider map[string]map[string]SessionInfo
}

func canonicalProvider(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	switch low {
	case "antigravity", "agy":
		return "antigravity"
	case "claude", "claude-code", "claudeagent", "claude-agent":
		return "claude"
	case "codex":
		return "codex"
	case "kimi", "kimi-code", "kimi_code", "kimicode":
		return "kimi"
	case "codebuddy", "code-buddy":
		return "codebuddy"
	case "gemini":
		return "gemini"
	default:
		return low
	}
}

func normalizeNativeID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if strings.HasPrefix(s, "session_") {
		s = s[len("session_"):]
	}
	return s
}

// Lookup returns the Kettu session metadata for a given provider and native session ID.
func (idx *Index) Lookup(provider, sessionID string) (SessionInfo, bool) {
	if idx == nil || sessionID == "" {
		return SessionInfo{}, false
	}
	pMap, ok := idx.byProvider[canonicalProvider(provider)]
	if !ok {
		return SessionInfo{}, false
	}
	info, ok := pMap[normalizeNativeID(sessionID)]
	return info, ok
}

// IsEmpty returns true if no Kettu native segments were indexed.
func (idx *Index) IsEmpty() bool {
	if idx == nil {
		return true
	}
	for _, m := range idx.byProvider {
		if len(m) > 0 {
			return false
		}
	}
	return true
}

func findStateDir(useDefaultFallback bool, hintPaths ...string) string {
	var cands []string
	seen := make(map[string]struct{})
	addCand := func(p string) {
		if strings.TrimSpace(p) == "" {
			return
		}
		clean := filepath.Clean(p)
		low := strings.ToLower(clean)
		if _, dup := seen[low]; dup {
			return
		}
		seen[low] = struct{}{}
		cands = append(cands, clean)
	}

	if useDefaultFallback {
		if envDir := strings.TrimSpace(os.Getenv("KETTU_STATE_DIR")); envDir != "" {
			addCand(envDir)
		}
		if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
			addCand(filepath.Join(appData, "Kettu", "state"))
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			addCand(filepath.Join(home, "AppData", "Roaming", "Kettu", "state"))
		}
	}

	for _, hint := range hintPaths {
		h := strings.TrimSpace(hint)
		if h == "" {
			continue
		}
		cur := h
		for depth := 0; depth <= 5; depth++ {
			addCand(cur)
			addCand(filepath.Join(cur, "state"))
			addCand(filepath.Join(cur, "Kettu", "state"))
			addCand(filepath.Join(cur, "kettu", "state"))
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}

	for _, dir := range cands {
		p := filepath.Join(dir, "sessions.json")
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return dir
		}
	}
	return ""
}

type rawImportInfo struct {
	Tier            string `json:"tier"`
	SourceHarness   string `json:"sourceHarness"`
	SourceSessionID string `json:"sourceSessionId"`
}

type rawEarlierSegment struct {
	AgentID      string `json:"agentId"`
	ACPSessionID string `json:"acpSessionId"`
}

type rawKettuSession struct {
	ID           string              `json:"id"`
	AgentID      string              `json:"agentId"`
	ACPSessionID string              `json:"acpSessionId"`
	ProjectPath  string              `json:"projectPath"`
	Title        string              `json:"title"`
	CustomTitle  string              `json:"customTitle"`
	CreatedAt    int64               `json:"createdAt"`
	UpdatedAt    int64               `json:"updatedAt"`
	UserTurnAt   int64               `json:"userTurnAt"`
	Imported     bool                `json:"imported"`
	ImportInfo   *rawImportInfo      `json:"importInfo"`
	Earlier      []rawEarlierSegment `json:"earlier"`
}

type rawSessionsFile struct {
	Sessions []rawKettuSession `json:"sessions"`
}

type rawRunningFile struct {
	Sessions []struct {
		SessionID string `json:"sessionId"`
	} `json:"sessions"`
}

// Load reads Kettu's sessions.json and running-sessions.json in strict read-only mode.
// Only native segments with a non-empty acpSessionId are indexed; unmaterialized imported
// replicas (empty acpSessionId) never create standalone records here. threads.db is never read.
// When useDefaultFallback is false, only hintPaths (and their ancestors) are searched so
// fixture tests using -RootPath stay strictly isolated from the host machine's Kettu data.
func Load(useDefaultFallback bool, hintPaths ...string) *Index {
	idx := &Index{byProvider: make(map[string]map[string]SessionInfo)}
	stateDir := findStateDir(useDefaultFallback, hintPaths...)
	if stateDir == "" {
		return idx
	}

	runningSet := make(map[string]bool)
	if rawRun, err := os.ReadFile(filepath.Join(stateDir, "running-sessions.json")); err == nil {
		var rf rawRunningFile
		if err := json.Unmarshal(rawRun, &rf); err == nil {
			for _, rs := range rf.Sessions {
				id := strings.ToLower(strings.TrimSpace(rs.SessionID))
				if id != "" {
					runningSet[id] = true
				}
			}
		}
	}

	raw, err := os.ReadFile(filepath.Join(stateDir, "sessions.json"))
	if err != nil {
		return idx
	}
	var sessions []rawKettuSession
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) > 0 && trimmed[0] == '[' {
		if err := json.Unmarshal(trimmed, &sessions); err != nil {
			return idx
		}
	} else {
		var sf rawSessionsFile
		if err := json.Unmarshal(trimmed, &sf); err != nil {
			return idx
		}
		sessions = sf.Sessions
	}

	var fallbackMS int64
	if fi, err := os.Stat(filepath.Join(stateDir, "sessions.json")); err == nil {
		fallbackMS = fi.ModTime().UnixMilli()
	}

	put := func(info SessionInfo, isCurrent bool) {
		if info.KettuSessionID == "" || info.Provider == "" || normalizeNativeID(info.NativeSessionID) == "" {
			return
		}
		pMap, ok := idx.byProvider[info.Provider]
		if !ok {
			pMap = make(map[string]SessionInfo)
			idx.byProvider[info.Provider] = pMap
		}
		key := normalizeNativeID(info.NativeSessionID)
		if existing, exists := pMap[key]; exists {
			if !isCurrent {
				return
			}
			if existing.IsCurrentSegment {
				exRun := existing.Status == "running"
				inRun := info.Status == "running"
				if exRun && !inRun {
					return
				}
				if exRun == inRun && existing.UpdatedAtMS > info.UpdatedAtMS {
					return
				}
			}
		}
		pMap[key] = info
	}

	for _, s := range sessions {
		kettuID := strings.TrimSpace(s.ID)
		if kettuID == "" {
			continue
		}
		title := strings.TrimSpace(s.CustomTitle)
		if title == "" {
			title = strings.TrimSpace(s.Title)
		}
		workdir := strings.TrimSpace(s.ProjectPath)
		status := ""
		if runningSet[strings.ToLower(kettuID)] {
			status = "running"
		}
		updatedMS := s.UpdatedAtMSOrCreated()
		if updatedMS == 0 {
			updatedMS = fallbackMS
		}
		adopted := s.ImportInfo != nil && strings.EqualFold(strings.TrimSpace(s.ImportInfo.Tier), "replica")

		// Passive bulk-imported native links (imported=true, tier != replica) are only Kettu
		// sidebar history links unless the user actually started a turn in Kettu (userTurnAt > 0)
		// or the session is currently running in Kettu. Skip them so Kettu's auto-import (or
		// background ACP attach) never steals Source attribution away from Orca/Mira/sh.
		if s.Imported && !adopted && s.UserTurnAt <= 0 && status != "running" {
			continue
		}

		// Earlier native segments first (non-clobbering if another session claims them as current).
		for _, ear := range s.Earlier {
			if strings.TrimSpace(ear.ACPSessionID) == "" {
				continue
			}
			prov := canonicalProvider(ear.AgentID)
			if prov == "" {
				continue
			}
			put(SessionInfo{
				Provider:         prov,
				NativeSessionID:  strings.TrimSpace(ear.ACPSessionID),
				KettuSessionID:   kettuID,
				Title:            title,
				Workdir:          workdir,
				Status:           status,
				UpdatedAtMS:      updatedMS,
				Adopted:          adopted,
				IsCurrentSegment: false,
			}, false)
		}

		// Current native segment (highest authority for this Kettu logical session).
		if strings.TrimSpace(s.ACPSessionID) != "" {
			prov := canonicalProvider(s.AgentID)
			if prov != "" {
				put(SessionInfo{
					Provider:         prov,
					NativeSessionID:  strings.TrimSpace(s.ACPSessionID),
					KettuSessionID:   kettuID,
					Title:            title,
					Workdir:          workdir,
					Status:           status,
					UpdatedAtMS:      updatedMS,
					Adopted:          adopted,
					IsCurrentSegment: true,
				}, true)
			}
		}
	}
	return idx
}

func (s rawKettuSession) UpdatedAtMSOrCreated() int64 {
	m := s.UpdatedAt
	if s.UserTurnAt > m {
		m = s.UserTurnAt
	}
	if s.CreatedAt > m {
		m = s.CreatedAt
	}
	return m
}
