package orcameta

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

// SessionInfo holds Orca desktop metadata associated with an underlying provider native session ID.
type SessionInfo struct {
	OrcaSessionID string
	Provider      string
	NativeID      string
	Title         string
	Status        string
	Origin        string // "created" | "adopted" | "resumed"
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
	case "codebuddy", "codebuddyagent", "codebuddy-agent", "codebuddy_agent", "codebuddy-code", "codebuddy_code":
		return "codebuddy"
	case "kimi", "kimi-code", "kimi_code", "kimicode":
		return "kimi"
	case "gemini":
		return "gemini"
	default:
		if strings.Contains(low, "codebuddy") {
			return "codebuddy"
		}
		if strings.Contains(low, "kimi") {
			return "kimi"
		}
		return low
	}
}

// Lookup returns the Orca session metadata for a given provider and native session ID.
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

// IsEmpty returns true if no Orca sessions were indexed.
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

func findStateDB(useDefaultFallback bool, hintPaths ...string) string {
	var candPaths []string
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
		candPaths = append(candPaths, clean)
	}

	for _, hint := range hintPaths {
		h := strings.TrimSpace(hint)
		if h == "" {
			continue
		}
		low := strings.ToLower(h)
		if strings.HasSuffix(low, ".db") || strings.HasSuffix(low, ".sqlite") {
			addCand(h)
			continue
		}
		cur := h
		for depth := 0; depth <= 5; depth++ {
			addCand(filepath.Join(cur, "agent-session-domain.db"))
			addCand(filepath.Join(cur, "orca", "agent-session-domain.db"))
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}

	if useDefaultFallback {
		if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
			addCand(filepath.Join(appData, "orca", "agent-session-domain.db"))
		}
		if cfgDir, err := os.UserConfigDir(); err == nil && cfgDir != "" {
			addCand(filepath.Join(cfgDir, "orca", "agent-session-domain.db"))
		}
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			addCand(filepath.Join(home, "AppData", "Roaming", "orca", "agent-session-domain.db"))
		}
	}

	for _, p := range candPaths {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

type rawOrcaRecord struct {
	SessionID        string `json:"sessionId"`
	Provider         string `json:"provider"`
	ConversationName string `json:"conversationName"`
	CreatedAt        int64  `json:"createdAt"`
	UpdatedAt        int64  `json:"updatedAt"`
	Lease            *struct {
		ClaimStatus        string `json:"claimStatus"`
		ProvenHandleLinkID string `json:"provenHandleLinkId"`
	} `json:"lease"`
	LastTurn *struct {
		State   string `json:"state"`
		At      int64  `json:"at"`
		Outcome string `json:"outcome"`
	} `json:"lastTurn"`
	ProviderHandleChain []struct {
		LinkID     string         `json:"linkId"`
		Origin     string         `json:"origin"`
		ObservedAt int64          `json:"observedAt"`
		Handle     map[string]any `json:"handle"`
	} `json:"providerHandleChain"`
}

func resolveOrcaStatus(rec *rawOrcaRecord) string {
	if rec.LastTurn != nil {
		st := strings.ToLower(strings.TrimSpace(rec.LastTurn.State))
		out := strings.ToLower(strings.TrimSpace(rec.LastTurn.Outcome))
		switch st {
		case "open", "running", "active":
			return "running"
		case "settled":
			switch out {
			case "success", "completed", "done":
				return "completed"
			case "cancelled", "canceled", "aborted":
				return "cancelled"
			case "failed", "error":
				return "failed"
			case "":
				return "completed"
			default:
				return out
			}
		default:
			if st != "" {
				return st
			}
		}
	}
	if rec.Lease != nil && strings.EqualFold(strings.TrimSpace(rec.Lease.ClaimStatus), "live") {
		return "idle"
	}
	return ""
}

// Load reads Orca's agent-session-domain.db in read-only mode (if present) and indexes
// all real Orca-managed provider sessions whose providerHandleChain is non-empty.
// Empty/unlaunched Orca tabs (empty providerHandleChain) and global usage caches are ignored.
// When useDefaultFallback is false, only hintPaths (and their ancestors) are searched so
// fixture tests using -RootPath stay strictly isolated from the host machine's %APPDATA%\orca.
func Load(useDefaultFallback bool, hintPaths ...string) *Index {
	idx := &Index{byProvider: make(map[string]map[string]SessionInfo)}
	dbPath := findStateDB(useDefaultFallback, hintPaths...)
	if dbPath == "" {
		return idx
	}

	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)", filepath.ToSlash(dbPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return idx
	}
	defer db.Close()

	rows, err := db.Query(`SELECT COALESCE(session_id, ''), COALESCE(record_json, '') FROM agent_session_records`)
	if err != nil {
		return idx
	}
	defer rows.Close()

	for rows.Next() {
		var rowSID, rawJSON string
		if err := rows.Scan(&rowSID, &rawJSON); err != nil || strings.TrimSpace(rawJSON) == "" {
			continue
		}
		var rec rawOrcaRecord
		if err := json.Unmarshal([]byte(rawJSON), &rec); err != nil {
			continue
		}
		// Critical filter: ignore empty/unlaunched tabs with no native provider handle.
		if len(rec.ProviderHandleChain) == 0 {
			continue
		}
		prov := canonicalProvider(rec.Provider)
		if prov == "" {
			continue
		}

		var nativeIDs []string
		seenNative := make(map[string]struct{})
		origin := ""
		maxObs := rec.UpdatedAt
		if rec.CreatedAt > maxObs {
			maxObs = rec.CreatedAt
		}
		if rec.LastTurn != nil && rec.LastTurn.At > maxObs {
			maxObs = rec.LastTurn.At
		}

		for _, link := range rec.ProviderHandleChain {
			if link.ObservedAt > maxObs {
				maxObs = link.ObservedAt
			}
			linkOrig := strings.ToLower(strings.TrimSpace(link.Origin))
			if linkOrig == "adopted" {
				origin = "adopted"
			} else if origin == "" && linkOrig != "" {
				origin = linkOrig
			}
			for _, key := range []string{"nativeId", "sessionId", "nativeThreadId", "threadId"} {
				if v, ok := link.Handle[key].(string); ok {
					nid := strings.ToLower(strings.TrimSpace(v))
					if nid != "" {
						if _, dup := seenNative[nid]; !dup {
							seenNative[nid] = struct{}{}
							nativeIDs = append(nativeIDs, nid)
						}
					}
				}
			}
		}
		if len(nativeIDs) == 0 {
			continue
		}

		pMap, ok := idx.byProvider[prov]
		if !ok {
			pMap = make(map[string]SessionInfo)
			idx.byProvider[prov] = pMap
		}

		orcaSID := strings.TrimSpace(rec.SessionID)
		if orcaSID == "" {
			orcaSID = strings.TrimSpace(rowSID)
		}
		title := strings.TrimSpace(rec.ConversationName)
		status := resolveOrcaStatus(&rec)

		for _, nid := range nativeIDs {
			info := SessionInfo{
				OrcaSessionID: orcaSID,
				Provider:      prov,
				NativeID:      nid,
				Title:         title,
				Status:        status,
				Origin:        origin,
				UpdatedAtMS:   maxObs,
			}
			if prev, exists := pMap[nid]; exists {
				// Keep the newer record, but preserve title/origin if missing on newer.
				if info.UpdatedAtMS < prev.UpdatedAtMS {
					continue
				}
				if info.Title == "" && prev.Title != "" {
					info.Title = prev.Title
				}
				if info.Origin != "adopted" && prev.Origin == "adopted" {
					info.Origin = "adopted"
				}
			}
			pMap[nid] = info
		}
	}

	return idx
}
