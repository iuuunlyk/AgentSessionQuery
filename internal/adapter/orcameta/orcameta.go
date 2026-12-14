package orcameta

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
	_ "modernc.org/sqlite"
)

// SessionInfo holds Orca desktop metadata associated with an underlying provider native session ID.
type SessionInfo struct {
	OrcaSessionID    string
	Provider         string
	NativeID         string
	Title            string
	Status           string
	Origin           string // "created" | "adopted" | "resumed" | "historical"
	UpdatedAtMS      int64
	IsActive         bool
	IsRewound        bool
	SegmentCount     int
	Switches         []model.OrcaSwitchEvent
}

// LogicalSession summarizes one Orca logical thread across engine switches and rewinds.
type LogicalSession struct {
	OrcaSessionID   string
	Title           string
	CurrentProvider string
	Status          string
	CreatedAtMS     int64
	UpdatedAtMS     int64
	SegmentCount    int
	Switches        []model.OrcaSwitchEvent
}

// Index maps canonical provider name -> lowercased native session ID -> SessionInfo,
// plus a fallback provider-agnostic map for journal rows without an explicit provider token.
type Index struct {
	byProvider    map[string]map[string]SessionInfo
	byAnyProvider map[string]SessionInfo
	logical       map[string]*LogicalSession
}

type cacheKey struct {
	dbPath    string
	dbMtime   int64
	dbSize    int64
	walMtime  int64
	walSize   int64
}

var (
	indexCacheMu sync.Mutex
	indexCache   = make(map[cacheKey]*Index)
)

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
	nid := strings.ToLower(strings.TrimSpace(sessionID))
	if pMap, ok := idx.byProvider[canonicalProvider(provider)]; ok {
		if info, hit := pMap[nid]; hit {
			return info, true
		}
	}
	if info, hit := idx.byAnyProvider[nid]; hit {
		return info, true
	}
	return SessionInfo{}, false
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
	return len(idx.byAnyProvider) == 0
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

func fingerprintDB(dbPath string) cacheKey {
	k := cacheKey{dbPath: strings.ToLower(filepath.Clean(dbPath))}
	if fi, err := os.Stat(dbPath); err == nil {
		k.dbMtime = fi.ModTime().UnixNano()
		k.dbSize = fi.Size()
	}
	if fi, err := os.Stat(dbPath + "-wal"); err == nil {
		k.walMtime = fi.ModTime().UnixNano()
		k.walSize = fi.Size()
	}
	return k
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

type rawSwitchPayload struct {
	ObservedAt int64 `json:"observedAt"`
	Body       struct {
		Presentation  string `json:"presentation"`
		HarnessSwitch *struct {
			FromAgent string `json:"fromAgent"`
			ToAgent   string `json:"toAgent"`
			ToModel   string `json:"toModel"`
		} `json:"harnessSwitch"`
	} `json:"body"`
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

var (
	reLegacyACPItem = regexp.MustCompile(`^legacy:([^:]+):[^:]+:(?:turn-lifecycle|item|frame)%3Ap%3A([^:%]+)`)
	rePromptTS      = regexp.MustCompile(`prompt(?:%253A|%3A|:)(\d{13})`)
)

func parseLegacyItemID(itemID string) (provider, nativeID string, promptTS int64) {
	if m := reLegacyACPItem.FindStringSubmatch(itemID); len(m) == 3 {
		provider = canonicalProvider(m[1])
		nativeID = strings.ToLower(strings.TrimSpace(m[2]))
	} else if strings.HasPrefix(itemID, "legacy:claude:") {
		parts := strings.SplitN(itemID, ":", 4)
		if len(parts) >= 3 {
			provider = "claude"
			nativeID = strings.ToLower(strings.TrimSpace(parts[2]))
		}
	}
	if m := rePromptTS.FindStringSubmatch(itemID); len(m) == 2 {
		if ts, err := strconv.ParseInt(m[1], 10, 64); err == nil {
			promptTS = ts
		}
	}
	return provider, nativeID, promptTS
}

func parseTurnIDNative(turnID string) (provider, nativeID string, promptTS int64) {
	if !strings.HasPrefix(turnID, "p:") {
		return "", "", 0
	}
	rest := turnID[2:]
	colon := strings.IndexByte(rest, ':')
	if colon <= 0 {
		return "", "", 0
	}
	nativeID = strings.ToLower(strings.TrimSpace(rest[:colon]))
	if strings.HasPrefix(nativeID, "session_") {
		provider = "kimi"
	}
	if m := rePromptTS.FindStringSubmatch(turnID); len(m) == 2 {
		if ts, err := strconv.ParseInt(m[1], 10, 64); err == nil {
			promptTS = ts
		}
	}
	return provider, nativeID, promptTS
}

type segAccum struct {
	orcaSID     string
	provider    string
	nativeID    string
	isActive    bool
	inTombstone bool
	origin      string
	updatedAtMS int64
}

// Load reads Orca's agent-session-domain.db in read-only mode (if present) and indexes
// both active providerHandleChain sessions AND historical/rewound segments preserved in
// Orca's journal tables (journal_items, journal_submission_attempts, journal_ended_turn_rows,
// journal_item_tombstones, journal_removed_turns, journal_provider_activity).
// Empty/unlaunched Orca tabs (empty providerHandleChain) are ignored.
// When useDefaultFallback is false, only hintPaths (and their ancestors) are searched so
// fixture tests using -RootPath stay strictly isolated from the host machine's %APPDATA%\orca.
func Load(useDefaultFallback bool, hintPaths ...string) *Index {
	dbPath := findStateDB(useDefaultFallback, hintPaths...)
	if dbPath == "" {
		return &Index{
			byProvider:    make(map[string]map[string]SessionInfo),
			byAnyProvider: make(map[string]SessionInfo),
			logical:       make(map[string]*LogicalSession),
		}
	}

	ck := fingerprintDB(dbPath)
	indexCacheMu.Lock()
	if cached, ok := indexCache[ck]; ok {
		indexCacheMu.Unlock()
		return cached
	}
	indexCacheMu.Unlock()

	idx := loadFromDB(dbPath)

	indexCacheMu.Lock()
	// Keep cache small (clear if too many distinct test DBs accumulate in one process)
	if len(indexCache) > 32 {
		indexCache = make(map[cacheKey]*Index)
	}
	indexCache[ck] = idx
	indexCacheMu.Unlock()
	return idx
}

func loadFromDB(dbPath string) *Index {
	idx := &Index{
		byProvider:    make(map[string]map[string]SessionInfo),
		byAnyProvider: make(map[string]SessionInfo),
		logical:       make(map[string]*LogicalSession),
	}

	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)", filepath.ToSlash(dbPath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return idx
	}
	defer db.Close()

	// 1. Load active Orca logical sessions from agent_session_records
	rows, err := db.Query(`SELECT COALESCE(session_id, ''), COALESCE(record_json, '') FROM agent_session_records`)
	if err != nil {
		return idx
	}
	defer rows.Close()

	// segsByOrca[orcaSID][nativeID] -> *segAccum
	segsByOrca := make(map[string]map[string]*segAccum)
	ensureSeg := func(orcaSID, prov, nid string) *segAccum {
		if orcaSID == "" || nid == "" {
			return nil
		}
		if _, exists := idx.logical[orcaSID]; !exists {
			return nil
		}
		m, ok := segsByOrca[orcaSID]
		if !ok {
			m = make(map[string]*segAccum)
			segsByOrca[orcaSID] = m
		}
		sa, ok := m[nid]
		if !ok {
			sa = &segAccum{
				orcaSID:  orcaSID,
				provider: prov,
				nativeID: nid,
			}
			m[nid] = sa
		} else if sa.provider == "" && prov != "" {
			sa.provider = prov
		}
		return sa
	}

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

		orcaSID := strings.TrimSpace(rec.SessionID)
		if orcaSID == "" {
			orcaSID = strings.TrimSpace(rowSID)
		}
		idx.logical[orcaSID] = &LogicalSession{
			OrcaSessionID:   orcaSID,
			Title:           strings.TrimSpace(rec.ConversationName),
			CurrentProvider: prov,
			Status:          resolveOrcaStatus(&rec),
			CreatedAtMS:     rec.CreatedAt,
			UpdatedAtMS:     maxObs,
		}

		for _, nid := range nativeIDs {
			sa := ensureSeg(orcaSID, prov, nid)
			if sa != nil {
				sa.isActive = true
				sa.origin = origin
				if maxObs > sa.updatedAtMS {
					sa.updatedAtMS = maxObs
				}
			}
		}
	}
	_ = rows.Close()

	if len(idx.logical) == 0 {
		return idx
	}

	// 2. Load fence -> last_activity_at map (tiny table, graceful if absent in test fixtures)
	actByFence := make(map[string]map[int]int64)
	if aRows, err := db.Query(`SELECT COALESCE(session_id, ''), COALESCE(fence, 0), COALESCE(last_activity_at, 0) FROM journal_provider_activity`); err == nil {
		for aRows.Next() {
			var sid string
			var fence int
			var ts int64
			if err := aRows.Scan(&sid, &fence, &ts); err == nil && sid != "" && ts > 0 {
				fm, ok := actByFence[sid]
				if !ok {
					fm = make(map[int]int64)
					actByFence[sid] = fm
				}
				if ts > fm[fence] {
					fm[fence] = ts
				}
			}
		}
		_ = aRows.Close()
	}

	// 3. Load harness-switched events (fast indexed query on item_id prefix)
	if sRows, err := db.Query(`SELECT COALESCE(session_id, ''), COALESCE(owner_fence, 0), COALESCE(payload_json, '') FROM journal_items WHERE item_id LIKE 'orca:harness-switch%' ORDER BY sequence`); err == nil {
		for sRows.Next() {
			var sid string
			var fence int
			var raw string
			if err := sRows.Scan(&sid, &fence, &raw); err != nil || sid == "" || raw == "" {
				continue
			}
			ls, ok := idx.logical[sid]
			if !ok {
				continue
			}
			var p rawSwitchPayload
			if err := json.Unmarshal([]byte(raw), &p); err != nil {
				continue
			}
			if p.Body.HarnessSwitch == nil {
				continue
			}
			fromA := canonicalProvider(p.Body.HarnessSwitch.FromAgent)
			toA := canonicalProvider(p.Body.HarnessSwitch.ToAgent)
			if fromA == "" || toA == "" {
				continue
			}
			if fromA == "antigravity" {
				fromA = model.EngineAgy
			}
			if toA == "antigravity" {
				toA = model.EngineAgy
			}
			atStr := ""
			if p.ObservedAt > 0 {
				atStr = time.UnixMilli(p.ObservedAt).Local().Format("2006-01-02 15:04:05")
			}
			ls.Switches = append(ls.Switches, model.OrcaSwitchEvent{
				Fence:     fence,
				At:        atStr,
				AtMS:      p.ObservedAt,
				FromAgent: fromA,
				ToAgent:   toA,
				ToModel:   strings.TrimSpace(p.Body.HarnessSwitch.ToModel),
			})
		}
		_ = sRows.Close()
	}

	// 4. Load historical ACP / Claude native IDs from turn-lifecycle items (indexed by item_id)
	if iRows, err := db.Query(`SELECT COALESCE(session_id, ''), COALESCE(owner_fence, 0), COALESCE(item_id, '') FROM journal_items WHERE item_id LIKE 'legacy:%:turn-lifecycle%'`); err == nil {
		for iRows.Next() {
			var sid, iid string
			var fence int
			if err := iRows.Scan(&sid, &fence, &iid); err != nil || sid == "" || iid == "" {
				continue
			}
			prov, nid, promptTS := parseLegacyItemID(iid)
			if nid == "" {
				continue
			}
			sa := ensureSeg(sid, prov, nid)
			if sa == nil {
				continue
			}
			if fenceTS := actByFence[sid][fence]; fenceTS > sa.updatedAtMS {
				sa.updatedAtMS = fenceTS
			}
			if promptTS > sa.updatedAtMS {
				sa.updatedAtMS = promptTS
			}
		}
		_ = iRows.Close()
	}

	// 5. Load historical Codex threads from journal_submission_attempts (tiny filtered result)
	if cRows, err := db.Query(`SELECT COALESCE(session_id, ''), COALESCE(handover_fence, dispatch_fence, 0), COALESCE(dispatch_fence, 0), COALESCE(codex_thread_id, ''), COALESCE(submitted_at, 0) FROM journal_submission_attempts WHERE codex_thread_id IS NOT NULL AND codex_thread_id != ''`); err == nil {
		for cRows.Next() {
			var sid, cid string
			var hFence, dFence int
			var subAt int64
			if err := cRows.Scan(&sid, &hFence, &dFence, &cid, &subAt); err != nil || sid == "" || cid == "" {
				continue
			}
			nid := strings.ToLower(strings.TrimSpace(cid))
			sa := ensureSeg(sid, "codex", nid)
			if sa == nil {
				continue
			}
			if ts := actByFence[sid][hFence]; ts > sa.updatedAtMS {
				sa.updatedAtMS = ts
			}
			if ts := actByFence[sid][dFence]; ts > sa.updatedAtMS {
				sa.updatedAtMS = ts
			}
			if subAt > sa.updatedAtMS {
				sa.updatedAtMS = subAt
			}
		}
		_ = cRows.Close()
	}

	// 6. Load ended turns (catches segments whose turn-lifecycle row was compacted/skipped)
	if eRows, err := db.Query(`SELECT COALESCE(session_id, ''), COALESCE(turn_id, '') FROM journal_ended_turn_rows WHERE turn_id LIKE 'p:%'`); err == nil {
		for eRows.Next() {
			var sid, tid string
			if err := eRows.Scan(&sid, &tid); err != nil || sid == "" || tid == "" {
				continue
			}
			prov, nid, promptTS := parseTurnIDNative(tid)
			if nid == "" {
				continue
			}
			sa := ensureSeg(sid, prov, nid)
			if sa == nil {
				continue
			}
			if promptTS > sa.updatedAtMS {
				sa.updatedAtMS = promptTS
			}
		}
		_ = eRows.Close()
	}

	// 7. Load tombstoned / removed turns (rewound or discarded branches like session_a815a883)
	if tRows, err := db.Query(`SELECT COALESCE(session_id, ''), COALESCE(item_id, '') FROM journal_item_tombstones WHERE item_id LIKE 'legacy:%'`); err == nil {
		for tRows.Next() {
			var sid, iid string
			if err := tRows.Scan(&sid, &iid); err != nil || sid == "" || iid == "" {
				continue
			}
			prov, nid, promptTS := parseLegacyItemID(iid)
			if nid == "" {
				continue
			}
			sa := ensureSeg(sid, prov, nid)
			if sa == nil {
				continue
			}
			sa.inTombstone = true
			if promptTS > sa.updatedAtMS {
				sa.updatedAtMS = promptTS
			}
		}
		_ = tRows.Close()
	}
	if rRows, err := db.Query(`SELECT COALESCE(session_id, ''), COALESCE(turn_id, '') FROM journal_removed_turns WHERE turn_id LIKE 'p:%'`); err == nil {
		for rRows.Next() {
			var sid, tid string
			if err := rRows.Scan(&sid, &tid); err != nil || sid == "" || tid == "" {
				continue
			}
			prov, nid, promptTS := parseTurnIDNative(tid)
			if nid == "" {
				continue
			}
			sa := ensureSeg(sid, prov, nid)
			if sa == nil {
				continue
			}
			sa.inTombstone = true
			if promptTS > sa.updatedAtMS {
				sa.updatedAtMS = promptTS
			}
		}
		_ = rRows.Close()
	}

	// 8. Finalize logical sessions & populate lookup tables
	for orcaSID, ls := range idx.logical {
		sort.SliceStable(ls.Switches, func(i, j int) bool {
			if ls.Switches[i].AtMS != ls.Switches[j].AtMS {
				return ls.Switches[i].AtMS < ls.Switches[j].AtMS
			}
			return ls.Switches[i].Fence < ls.Switches[j].Fence
		})
		segMap := segsByOrca[orcaSID]
		ls.SegmentCount = len(segMap)

		for nid, sa := range segMap {
			if sa.updatedAtMS == 0 {
				sa.updatedAtMS = ls.CreatedAtMS
			}
			status := ""
			origin := sa.origin
			if sa.isActive {
				status = ls.Status
			} else if origin == "" {
				origin = "historical"
			}
			info := SessionInfo{
				OrcaSessionID: orcaSID,
				Provider:      sa.provider,
				NativeID:      nid,
				Title:         ls.Title,
				Status:        status,
				Origin:        origin,
				UpdatedAtMS:   sa.updatedAtMS,
				IsActive:      sa.isActive,
				IsRewound:     !sa.isActive && sa.inTombstone,
				SegmentCount:  ls.SegmentCount,
				Switches:      ls.Switches,
			}

			storeInMap := func(m map[string]SessionInfo) {
				if prev, exists := m[nid]; exists {
					// Active link always beats historical reference; otherwise newer wins.
					if prev.IsActive && !info.IsActive {
						return
					}
					if prev.IsActive == info.IsActive && info.UpdatedAtMS < prev.UpdatedAtMS {
						return
					}
					if info.Title == "" && prev.Title != "" {
						info.Title = prev.Title
					}
					if info.Origin != "adopted" && prev.Origin == "adopted" {
						info.Origin = "adopted"
					}
				}
				m[nid] = info
			}

			if sa.provider != "" {
				pMap, ok := idx.byProvider[sa.provider]
				if !ok {
					pMap = make(map[string]SessionInfo)
					idx.byProvider[sa.provider] = pMap
				}
				storeInMap(pMap)
			}
			storeInMap(idx.byAnyProvider)
		}
	}

	return idx
}
