package t3meta

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	_ "modernc.org/sqlite"
)

// ThreadInfo holds T3 Code metadata associated with an underlying provider native session ID.
type ThreadInfo struct {
	ThreadID string
	Title    string
	Provider string
	Status   string
}

// Index maps canonical provider name -> lowercased native session ID -> ThreadInfo.
type Index struct {
	byProvider map[string]map[string]ThreadInfo
}

var (
	reNativeThreadUUID = regexp.MustCompile(`(?i)native-thread:([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})`)
	reNativeIDJSON     = regexp.MustCompile(`(?i)"(?:nativeId|nativeThreadId)"\s*:\s*"([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})"`)
)

func canonicalProvider(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	switch low {
	case "antigravity", "agy":
		return "antigravity"
	case "claude", "claudeagent", "claude-agent", "claude_agent":
		return "claudeagent"
	case "codex":
		return "codex"
	case "codebuddy", "codebuddyagent", "codebuddy-agent", "codebuddy_agent", "codebuddy-code", "codebuddy_code":
		return "codebuddy"
	case "kimi", "kimi-code", "kimi_code", "kimicode":
		return "kimi"
	default:
		if strings.Contains(low, "codebuddy") {
			return "codebuddy"
		}
		return low
	}
}

// Lookup returns the T3 thread info for a given provider and native session ID.
func (idx *Index) Lookup(provider, sessionID string) (ThreadInfo, bool) {
	if idx == nil || sessionID == "" {
		return ThreadInfo{}, false
	}
	pMap, ok := idx.byProvider[canonicalProvider(provider)]
	if !ok {
		return ThreadInfo{}, false
	}
	info, ok := pMap[strings.ToLower(strings.TrimSpace(sessionID))]
	return info, ok
}

// LookupTitle returns the T3 UI title if the session belongs to T3 and has a non-empty title.
func (idx *Index) LookupTitle(provider, sessionID string) string {
	info, ok := idx.Lookup(provider, sessionID)
	if !ok {
		return ""
	}
	return info.Title
}

// IsEmpty returns true if no T3 sessions were indexed.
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
		if strings.HasSuffix(strings.ToLower(h), ".sqlite") {
			addCand(h)
			continue
		}
		cur := h
		for depth := 0; depth <= 5; depth++ {
			addCand(filepath.Join(cur, "statev2.sqlite"))
			parent := filepath.Dir(cur)
			if parent == cur {
				break
			}
			cur = parent
		}
	}

	if useDefaultFallback {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			addCand(filepath.Join(home, ".t3", "userdata", "statev2.sqlite"))
		}
	}

	for _, p := range candPaths {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			return p
		}
	}
	return ""
}

func tableHasColumn(db *sql.DB, tableName, colName string) bool {
	rows, err := db.Query("PRAGMA table_info(" + tableName + ")")
	if err != nil {
		return false
	}
	defer rows.Close()
	for rows.Next() {
		var (
			cid       int
			name      string
			ctype     string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &ctype, &notNull, &dfltValue, &pk); err == nil {
			if strings.EqualFold(strings.TrimSpace(name), colName) {
				return true
			}
		}
	}
	return false
}

func normalizeT3Status(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "active" {
		return "running"
	}
	return s
}

// Load reads T3 Code's read-only statev2.sqlite (if present) and indexes all T3-managed
// provider sessions (antigravity, claudeAgent, codex, codebuddy) along with their UI thread titles and status.
// When useDefaultFallback is false, only hintPaths (and their ancestors) are searched so
// fixture tests using -RootPath stay strictly isolated from the host machine's ~/.t3.
func Load(useDefaultFallback bool, hintPaths ...string) *Index {
	idx := &Index{byProvider: make(map[string]map[string]ThreadInfo)}
	stateDB := findStateDB(useDefaultFallback, hintPaths...)
	if stateDB == "" {
		return idx
	}

	dsn := fmt.Sprintf("file:%s?mode=ro&_pragma=busy_timeout(5000)", filepath.ToSlash(stateDB))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return idx
	}
	defer db.Close()

	ptHasStatus := tableHasColumn(db, "orchestration_v2_projection_provider_threads", "status")
	raHasStatus := tableHasColumn(db, "orchestration_v2_projection_run_attempts", "status")
	raHasOrdinal := tableHasColumn(db, "orchestration_v2_projection_run_attempts", "attempt_ordinal")

	ptActiveByThread := make(map[string]bool)
	ptStatusByThread := make(map[string]string)
	raRunningByThread := make(map[string]bool)
	type raAttemptStatus struct {
		ordinal int64
		status  string
	}
	raLatestByThread := make(map[string]raAttemptStatus)

	store := func(provider, threadID, title, ptID, payload string) {
		p := canonicalProvider(provider)
		if p == "" {
			return
		}
		cleanTitle := strings.TrimSpace(title)
		if strings.EqualFold(cleanTitle, "Deleted thread") {
			cleanTitle = ""
		}

		var ids []string
		if m := reNativeThreadUUID.FindStringSubmatch(ptID); len(m) == 2 {
			ids = append(ids, strings.ToLower(m[1]))
		}
		for _, m := range reNativeIDJSON.FindAllStringSubmatch(payload, -1) {
			if len(m) == 2 {
				ids = append(ids, strings.ToLower(m[1]))
			}
		}
		if len(ids) == 0 {
			return
		}

		pMap, ok := idx.byProvider[p]
		if !ok {
			pMap = make(map[string]ThreadInfo)
			idx.byProvider[p] = pMap
		}
		for _, id := range ids {
			prev, exists := pMap[id]
			if !exists {
				pMap[id] = ThreadInfo{
					ThreadID: threadID,
					Title:    cleanTitle,
					Provider: p,
				}
			} else {
				changed := false
				if prev.Title == "" && cleanTitle != "" {
					prev.Title = cleanTitle
					changed = true
				}
				if prev.ThreadID == "" && threadID != "" {
					prev.ThreadID = threadID
					changed = true
				}
				if changed {
					pMap[id] = prev
				}
			}
		}
	}

	// Primary: provider_threads (covers native-thread:<uuid> and pending rows with nativeThreadRef.nativeId)
	ptStatusExpr := "''"
	if ptHasStatus {
		ptStatusExpr = "COALESCE(pt.status, '')"
	}
	ptQuery := `
		SELECT COALESCE(pt.provider, ''), COALESCE(pt.thread_id, ''),
		       COALESCE(pt.provider_thread_id, ''), COALESCE(pt.payload_json, ''),
		       COALESCE(t.title, ''), ` + ptStatusExpr + `
		FROM orchestration_v2_projection_provider_threads pt
		LEFT JOIN orchestration_v2_projection_threads t ON t.thread_id = pt.thread_id
	`
	if rows, err := db.Query(ptQuery); err == nil {
		for rows.Next() {
			var provider, threadID, ptID, payload, title, rawStatus string
			if err := rows.Scan(&provider, &threadID, &ptID, &payload, &title, &rawStatus); err == nil {
				tid := strings.TrimSpace(threadID)
				if st := normalizeT3Status(rawStatus); tid != "" && st != "" {
					if st == "running" {
						ptActiveByThread[tid] = true
					}
					prev, ok := ptStatusByThread[tid]
					if !ok || (prev == "not_loaded" && st != "not_loaded") {
						ptStatusByThread[tid] = st
					}
				}
				store(provider, tid, title, ptID, payload)
			}
		}
		_ = rows.Close()
	}

	// Secondary: run_attempts (covers cases where nativeThreadId only landed on attempt payload, e.g. claudeAgent)
	raStatusExpr := "''"
	if raHasStatus {
		raStatusExpr = "COALESCE(ra.status, '')"
	}
	raOrdinalExpr := "0"
	raOrderBy := ""
	if raHasOrdinal {
		raOrdinalExpr = "COALESCE(ra.attempt_ordinal, 0)"
		raOrderBy = " ORDER BY ra.attempt_ordinal ASC"
	}
	raQuery := `
		SELECT COALESCE(ra.provider, ''), COALESCE(ra.thread_id, ''),
		       COALESCE(ra.payload_json, ''), COALESCE(t.title, ''),
		       ` + raStatusExpr + `, ` + raOrdinalExpr + `
		FROM orchestration_v2_projection_run_attempts ra
		LEFT JOIN orchestration_v2_projection_threads t ON t.thread_id = ra.thread_id` + raOrderBy
	if rows, err := db.Query(raQuery); err == nil {
		for rows.Next() {
			var provider, threadID, payload, title, rawStatus string
			var ordinal int64
			if err := rows.Scan(&provider, &threadID, &payload, &title, &rawStatus, &ordinal); err == nil {
				tid := strings.TrimSpace(threadID)
				if st := normalizeT3Status(rawStatus); tid != "" && st != "" {
					if st == "running" {
						raRunningByThread[tid] = true
					}
					prev, ok := raLatestByThread[tid]
					if !ok || ordinal >= prev.ordinal {
						raLatestByThread[tid] = raAttemptStatus{ordinal: ordinal, status: st}
					}
				}
				store(provider, tid, title, "", payload)
			}
		}
		_ = rows.Close()
	}

	resolveStatus := func(threadID string) string {
		tid := strings.TrimSpace(threadID)
		if tid == "" {
			return ""
		}
		if ptActiveByThread[tid] || raRunningByThread[tid] {
			return "running"
		}
		if ra, ok := raLatestByThread[tid]; ok && ra.status != "" {
			return ra.status
		}
		if st := ptStatusByThread[tid]; st != "" {
			return st
		}
		return ""
	}
	for _, pMap := range idx.byProvider {
		for id, info := range pMap {
			if info.Status == "" {
				info.Status = resolveStatus(info.ThreadID)
				pMap[id] = info
			}
		}
	}

	return idx
}
