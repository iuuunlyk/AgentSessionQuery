package mirameta

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// SessionInfo holds Mira desktop metadata associated with a managed provider session ID.
type SessionInfo struct {
	Provider      string
	SessionID     string
	Title         string // Custom UI override title from plugin-index (empty if not overridden)
	FallbackTitle string // Truncated prompt title from record.json (used only when native title is absent)
	Workdir       string // Real project working directory from record.json/plugin-index
	Status        string // "running" | "idle" | "completed" | "failed" | "cancelled"
	UpdatedAtMS   int64
}

// Index maps canonical provider name -> lowercased native session ID -> SessionInfo.
type Index struct {
	byProvider map[string]map[string]SessionInfo
}

func canonicalProvider(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	switch low {
	case "antigravity", "agy":
		return "antigravity"
	case "claude", "claudeagent", "claude-agent", "claude_agent":
		return "claude"
	case "codex":
		return "codex"
	case "kimi", "kimi-code", "kimi_code", "kimicode":
		return "kimi"
	default:
		if strings.Contains(low, "kimi") {
			return "kimi"
		}
		return low
	}
}

// Lookup returns the Mira session metadata for a given provider and native session ID.
func (idx *Index) Lookup(provider, sessionID string) (SessionInfo, bool) {
	if idx == nil || sessionID == "" {
		return SessionInfo{}, false
	}
	pMap, ok := idx.byProvider[canonicalProvider(provider)]
	if !ok {
		return SessionInfo{}, false
	}
	info, ok := pMap[strings.ToLower(strings.TrimSpace(sessionID))]
	return info, ok
}

// IsEmpty returns true if no Mira-managed sessions were indexed.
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

func findMiraRoot(useDefaultFallback bool, hintPaths ...string) string {
	var candRoots []string
	seen := make(map[string]struct{})
	addCand := func(p string) {
		if p == "" {
			return
		}
		clean := filepath.Clean(p)
		low := strings.ToLower(clean)
		if _, dup := seen[low]; dup {
			return
		}
		seen[low] = struct{}{}
		candRoots = append(candRoots, clean)
	}

	for _, hint := range hintPaths {
		h := strings.TrimSpace(hint)
		if h == "" {
			continue
		}
		cur := h
		for depth := 0; depth <= 5; depth++ {
			addCand(filepath.Join(cur, ".mirasim"))
			addCand(filepath.Join(cur, "mirasim"))
			addCand(filepath.Join(cur, "mira"))
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}

	if useDefaultFallback {
		if qHome := strings.TrimSpace(os.Getenv("MIRASIM_HOME")); qHome != "" {
			addCand(qHome)
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			addCand(filepath.Join(home, ".mirasim"))
		}
	}

	for _, r := range candRoots {
		sessDir := filepath.Join(r, "sessions")
		if fi, err := os.Stat(sessDir); err == nil && fi.IsDir() {
			return r
		}
	}
	return ""
}

type rawPluginIndex struct {
	Workdirs map[string]string `json:"workdirs"`
	Titles   map[string]string `json:"titles"`
}

func loadPluginOverrides(miraRoot string) (titles map[string]string, workdirs map[string]string) {
	titles = make(map[string]string)
	workdirs = make(map[string]string)
	piDir := filepath.Join(miraRoot, "plugin-index")
	entries, err := os.ReadDir(piDir)
	if err != nil {
		return titles, workdirs
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".json") {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(piDir, e.Name()))
		if err != nil {
			continue
		}
		var pi rawPluginIndex
		if err := json.Unmarshal(raw, &pi); err != nil {
			continue
		}
		for k, v := range pi.Titles {
			if val := strings.TrimSpace(v); val != "" {
				titles[strings.ToLower(strings.TrimSpace(k))] = val
			}
		}
		for k, v := range pi.Workdirs {
			if val := strings.TrimSpace(v); val != "" {
				workdirs[strings.ToLower(strings.TrimSpace(k))] = val
			}
		}
	}
	return titles, workdirs
}

type rawRecord struct {
	Agent        string `json:"agent"`
	SessionID    string `json:"sessionId"`
	Workdir      string `json:"workdir"`
	CreatedAt    string `json:"createdAt"`
	UpdatedAt    string `json:"updatedAt"`
	Title        string `json:"title"`
	RunState     string `json:"runState"`
	RunPid       int    `json:"runPid"`
	RunStartedAt int64  `json:"runStartedAt"`
	RunOwnerBoot string `json:"runOwnerBoot"`
}

type rawRunOwner struct {
	Pid    int    `json:"pid"`
	Boot   string `json:"boot"`
	BeatAt int64  `json:"beatAt"`
}

func isOwnerAlive(miraRoot string, pid int, ownerBoot string) bool {
	if pid <= 0 {
		return true
	}
	ownersDir := filepath.Join(miraRoot, "run-owners")
	fi, err := os.Stat(ownersDir)
	if err != nil || !fi.IsDir() {
		// Minimal test fixture without run-owners directory: trust record.json runState.
		return true
	}
	raw, err := os.ReadFile(filepath.Join(ownersDir, strconv.Itoa(pid)+".json"))
	if err != nil {
		return false
	}
	var owner rawRunOwner
	if err := json.Unmarshal(raw, &owner); err != nil {
		return false
	}
	if ownerBoot != "" && owner.Boot != "" && owner.Boot != ownerBoot {
		return false
	}
	return true
}

func resolveMiraStatus(miraRoot string, rec *rawRecord) string {
	st := strings.ToLower(strings.TrimSpace(rec.RunState))
	switch st {
	case "running", "active", "open":
		if !isOwnerAlive(miraRoot, rec.RunPid, rec.RunOwnerBoot) {
			return "idle"
		}
		return "running"
	case "completed", "done", "settled", "success":
		return "completed"
	case "cancelled", "canceled", "aborted":
		return "cancelled"
	case "failed", "error":
		return "failed"
	case "idle":
		return "idle"
	default:
		return st
	}
}

func parseMiraTimeMS(raw string) int64 {
	s := strings.TrimSpace(raw)
	if s == "" {
		return 0
	}
	for _, layout := range []string{time.RFC3339Nano, time.RFC3339} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UnixMilli()
		}
	}
	return 0
}

// Load reads Mira's managed sessions under ~/.mirasim/sessions/<agent>/<sessionId>/record.json
// in strict read-only mode. Native-only sidebar entries in plugin-index without record.json are
// intentionally excluded so only genuinely Mira-managed sessions are attributed to Mira.
// When useDefaultFallback is false, only hintPaths (and their ancestors) are searched so
// fixture tests using -RootPath stay strictly isolated from the host machine's ~/.mirasim.
func Load(useDefaultFallback bool, hintPaths ...string) *Index {
	idx := &Index{byProvider: make(map[string]map[string]SessionInfo)}
	miraRoot := findMiraRoot(useDefaultFallback, hintPaths...)
	if miraRoot == "" {
		return idx
	}

	sessBase := filepath.Join(miraRoot, "sessions")
	agentDirs, err := os.ReadDir(sessBase)
	if err != nil {
		return idx
	}

	titleOverrides, workdirOverrides := loadPluginOverrides(miraRoot)

	for _, agDir := range agentDirs {
		if !agDir.IsDir() {
			continue
		}
		agentPath := filepath.Join(sessBase, agDir.Name())
		sidDirs, err := os.ReadDir(agentPath)
		if err != nil {
			continue
		}
		for _, sidDir := range sidDirs {
			if !sidDir.IsDir() {
				continue
			}
			recPath := filepath.Join(agentPath, sidDir.Name(), "record.json")
			fi, err := os.Stat(recPath)
			if err != nil || fi.IsDir() {
				continue
			}
			raw, err := os.ReadFile(recPath)
			if err != nil {
				continue
			}
			var rec rawRecord
			if err := json.Unmarshal(raw, &rec); err != nil {
				continue
			}

			prov := canonicalProvider(rec.Agent)
			if prov == "" {
				prov = canonicalProvider(agDir.Name())
			}
			sid := strings.ToLower(strings.TrimSpace(rec.SessionID))
			if sid == "" {
				sid = strings.ToLower(strings.TrimSpace(sidDir.Name()))
			}
			if prov == "" || sid == "" {
				continue
			}

			compositeKey := prov + ":" + sid
			uiTitle := titleOverrides[compositeKey]
			workdir := strings.TrimSpace(rec.Workdir)
			if workdir == "" {
				workdir = workdirOverrides[compositeKey]
			}

			updatedMS := parseMiraTimeMS(rec.UpdatedAt)
			if cMS := parseMiraTimeMS(rec.CreatedAt); cMS > updatedMS {
				updatedMS = cMS
			}
			if rec.RunStartedAt > updatedMS {
				updatedMS = rec.RunStartedAt
			}
			if mMS := fi.ModTime().UnixMilli(); mMS > updatedMS {
				updatedMS = mMS
			}

			pMap, ok := idx.byProvider[prov]
			if !ok {
				pMap = make(map[string]SessionInfo)
				idx.byProvider[prov] = pMap
			}
			pMap[sid] = SessionInfo{
				Provider:      prov,
				SessionID:     sid,
				Title:         uiTitle,
				FallbackTitle: strings.TrimSpace(rec.Title),
				Workdir:       workdir,
				Status:        resolveMiraStatus(miraRoot, &rec),
				UpdatedAtMS:   updatedMS,
			}
		}
	}
	return idx
}
