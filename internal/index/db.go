package index

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
	_ "modernc.org/sqlite"
)

// CacheSchemaVersion bumps whenever parser or index schema changes to auto-invalidate stale cache.
const CacheSchemaVersion = 7

// FileFingerprint uniquely tracks whether a source file changed on disk.
type FileFingerprint struct {
	Path    string
	MtimeNS int64
	Size    int64
}

// Store manages ~/.asq/cache.db (derived read-cache; source directories remain strictly read-only).
type Store struct {
	mu   sync.Mutex
	path string
	db   *sql.DB
}

// DefaultCachePath returns ~/.asq/cache.db.
func DefaultCachePath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".asq", "cache.db"), nil
}

// Open opens or initializes the derived SQLite cache at cachePath.
func Open(cachePath string) (*Store, error) {
	if cachePath == "" {
		var err error
		cachePath, err = DefaultCachePath()
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(filepath.Dir(cachePath), 0o755); err != nil {
		return nil, err
	}
	dsn := fmt.Sprintf("file:%s?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=busy_timeout(5000)", filepath.ToSlash(cachePath))
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)

	s := &Store{path: cachePath, db: db}
	if err := s.ensureSchema(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) Path() string {
	if s == nil {
		return ""
	}
	return s.path
}

func (s *Store) ensureSchema() error {
	_, err := s.db.Exec(`
		CREATE TABLE IF NOT EXISTS meta (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);
	`)
	if err != nil {
		return err
	}

	var ver int
	row := s.db.QueryRow(`SELECT CAST(value AS INTEGER) FROM meta WHERE key = 'schema_version'`)
	if err := row.Scan(&ver); err != nil || ver != CacheSchemaVersion {
		// Rebuild derived cache tables cleanly on schema mismatch.
		if _, err := s.db.Exec(`
			DROP TABLE IF EXISTS file_cache;
			DROP TABLE IF EXISTS source_meta;
		`); err != nil {
			return err
		}
		if _, err := s.db.Exec(`
			INSERT INTO meta(key, value) VALUES('schema_version', ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value
		`, fmt.Sprintf("%d", CacheSchemaVersion)); err != nil {
			return err
		}
	}

	_, err = s.db.Exec(`
		CREATE TABLE IF NOT EXISTS file_cache (
			source TEXT NOT NULL,
			root_key TEXT NOT NULL,
			file_path TEXT NOT NULL,
			mtime_ns INTEGER NOT NULL,
			size INTEGER NOT NULL,
			payload_json TEXT NOT NULL,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (source, root_key, file_path)
		);
		CREATE INDEX IF NOT EXISTS idx_file_cache_lookup ON file_cache(source, root_key);

		CREATE TABLE IF NOT EXISTS source_meta (
			source TEXT NOT NULL,
			root_key TEXT NOT NULL,
			fingerprint TEXT NOT NULL,
			updated_at INTEGER NOT NULL,
			PRIMARY KEY (source, root_key)
		);
	`)
	return err
}

// CachedEntry represents one cached per-file parse payload.
type CachedEntry struct {
	MtimeNS     int64
	Size        int64
	PayloadJSON []byte
}

// LoadFileCache loads all cached file entries for a given source + rootKey.
func (s *Store) LoadFileCache(source, rootKey string) (map[string]CachedEntry, error) {
	out := make(map[string]CachedEntry)
	if s == nil || s.db == nil {
		return out, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rows, err := s.db.Query(
		`SELECT file_path, mtime_ns, size, payload_json FROM file_cache WHERE source = ? AND root_key = ?`,
		source, rootKey,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var fp string
		var mt, sz int64
		var payload string
		if err := rows.Scan(&fp, &mt, &sz, &payload); err != nil {
			return nil, err
		}
		out[fp] = CachedEntry{
			MtimeNS:     mt,
			Size:        sz,
			PayloadJSON: []byte(payload),
		}
	}
	return out, rows.Err()
}

// FileCacheUpdate describes one file entry to upsert.
type FileCacheUpdate struct {
	FilePath    string
	MtimeNS     int64
	Size        int64
	PayloadJSON []byte
}

// CommitFileCache applies batch upserts and removals in a single transaction.
func (s *Store) CommitFileCache(source, rootKey string, upserts []FileCacheUpdate, deletes []string) error {
	if s == nil || s.db == nil || (len(upserts) == 0 && len(deletes) == 0) {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() {
		if tx != nil {
			_ = tx.Rollback()
		}
	}()

	now := time.Now().UnixMilli()
	if len(upserts) > 0 {
		stmt, err := tx.Prepare(`
			INSERT INTO file_cache(source, root_key, file_path, mtime_ns, size, payload_json, updated_at)
			VALUES(?, ?, ?, ?, ?, ?, ?)
			ON CONFLICT(source, root_key, file_path) DO UPDATE SET
				mtime_ns = excluded.mtime_ns,
				size = excluded.size,
				payload_json = excluded.payload_json,
				updated_at = excluded.updated_at
		`)
		if err != nil {
			return err
		}
		for _, u := range upserts {
			if _, err := stmt.Exec(source, rootKey, u.FilePath, u.MtimeNS, u.Size, string(u.PayloadJSON), now); err != nil {
				_ = stmt.Close()
				return err
			}
		}
		_ = stmt.Close()
	}

	if len(deletes) > 0 {
		stmt, err := tx.Prepare(`DELETE FROM file_cache WHERE source = ? AND root_key = ? AND file_path = ?`)
		if err != nil {
			return err
		}
		for _, fp := range deletes {
			if _, err := stmt.Exec(source, rootKey, fp); err != nil {
				_ = stmt.Close()
				return err
			}
		}
		_ = stmt.Close()
	}

	if err := tx.Commit(); err != nil {
		return err
	}
	tx = nil
	return nil
}

// Clear removes all cached file entries.
func (s *Store) Clear() error {
	if s == nil || s.db == nil {
		return nil
	}
	_, err := s.db.Exec(`DELETE FROM file_cache; DELETE FROM source_meta;`)
	return err
}

// StatusRow summarizes cached entries per source.
type StatusRow struct {
	Source    string
	RootKey   string
	FileCount int
	UpdatedAt time.Time
}

// Status inspects current cache contents.
func (s *Store) Status() ([]StatusRow, int64, error) {
	var rowsOut []StatusRow
	if s == nil || s.db == nil {
		return rowsOut, 0, nil
	}
	rows, err := s.db.Query(`
		SELECT source, root_key, COUNT(*), COALESCE(MAX(updated_at), 0)
		FROM file_cache
		GROUP BY source, root_key
		ORDER BY source, root_key
	`)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var r StatusRow
		var ms int64
		if err := rows.Scan(&r.Source, &r.RootKey, &r.FileCount, &ms); err != nil {
			return nil, 0, err
		}
		if ms > 0 {
			r.UpdatedAt = time.UnixMilli(ms)
		}
		rowsOut = append(rowsOut, r)
	}
	var dbSize int64
	if fi, err := os.Stat(s.path); err == nil {
		dbSize = fi.Size()
	}
	return rowsOut, dbSize, rows.Err()
}

// MarshalPayload encodes any cache struct to compact JSON.
func MarshalPayload(v any) ([]byte, error) {
	return json.Marshal(v)
}

func hasUsedFallback(sessions []model.Session) bool {
	for _, s := range sessions {
		if s.TokenSource == "used_fallback" {
			return true
		}
	}
	return false
}

// FilterAndSort executes the unified QuerySpec filter/sort/limit pipeline.
// Keeping this in one canonical place guarantees CLI and future Web UI return identical results.
func FilterAndSort(all []model.Session, spec model.QuerySpec, screenCap int) model.QueryResult {
	var res model.QueryResult

	// Single-session lookup (-s) runs BEFORE workspace filter (matching v1.7.5 contract).
	if strings.TrimSpace(spec.SessionID) != "" {
		target := strings.ToLower(strings.TrimSpace(spec.SessionID))
		var matched []model.Session
		// 1) Exact match
		for _, s := range all {
			if strings.ToLower(s.SessionID) == target {
				matched = append(matched, s)
			}
		}
		// 2) Substring match
		if len(matched) == 0 {
			for _, s := range all {
				if strings.Contains(strings.ToLower(s.SessionID), target) {
					matched = append(matched, s)
				}
			}
		}
		// 3) Short list ID match (covers ag-xxxxxx subagents)
		if len(matched) == 0 {
			for _, s := range all {
				if strings.ToLower(model.FormatListSessionID(s.SessionID, false)) == target {
					matched = append(matched, s)
				}
			}
		}
		if spec.MainOnly {
			mainOnly := make([]model.Session, 0, len(matched))
			for _, s := range matched {
				if !s.IsSubagent {
					mainOnly = append(mainOnly, s)
				}
			}
			matched = mainOnly
		}
		res.Sessions = matched
		res.MatchedCount = len(matched)
		res.TokenFallbackWarning = hasUsedFallback(matched)
		return res
	}

	normCurrent := normalizeForCompare(spec.WorkspacePath)
	queryLower := strings.ToLower(strings.TrimSpace(spec.Query))
	titleLower := strings.ToLower(strings.TrimSpace(spec.TitleLike))

	var engineSet map[string]struct{}
	if len(spec.Engines) > 0 {
		engineSet = make(map[string]struct{}, len(spec.Engines))
		for _, e := range spec.Engines {
			engineSet[strings.ToLower(strings.TrimSpace(e))] = struct{}{}
		}
	}
	var hostSet map[string]struct{}
	if len(spec.Hosts) > 0 {
		hostSet = make(map[string]struct{}, len(spec.Hosts))
		for _, h := range spec.Hosts {
			hostSet[strings.ToLower(strings.TrimSpace(h))] = struct{}{}
		}
	}

	filtered := make([]model.Session, 0, len(all))
	for _, s := range all {
		// Orthogonal Engine / Host filters
		if engineSet != nil {
			if _, ok := engineSet[strings.ToLower(model.SessionEngine(s))]; !ok {
				continue
			}
		}
		if hostSet != nil {
			if _, ok := hostSet[strings.ToLower(model.SessionHost(s))]; !ok {
				continue
			}
		}
		// MainOnly filter
		if spec.MainOnly && s.IsSubagent {
			continue
		}
		// Workspace filter
		if !spec.Global && normCurrent != "" {
			sw := normalizeForCompare(s.WorkspacePath)
			if sw == "" {
				continue
			}
			exact := strings.EqualFold(sw, normCurrent)
			sub := spec.IncludeSubdirectories && strings.HasPrefix(strings.ToLower(sw), strings.ToLower(normCurrent)+`\`)
			if !exact && !sub {
				continue
			}
		}
		// -q fuzzy search
		if queryLower != "" {
			if !strings.Contains(strings.ToLower(s.SessionID), queryLower) &&
				!strings.Contains(strings.ToLower(s.OrcaSessionID), queryLower) &&
				!strings.Contains(strings.ToLower(s.KettuSessionID), queryLower) &&
				!strings.Contains(strings.ToLower(s.Title), queryLower) &&
				!strings.Contains(strings.ToLower(s.NativeTitle), queryLower) &&
				!strings.Contains(strings.ToLower(s.WorkspacePath), queryLower) {
				continue
			}
		}
		// -t title search
		if titleLower != "" {
			if !strings.Contains(strings.ToLower(s.Title), titleLower) &&
				!strings.Contains(strings.ToLower(s.NativeTitle), titleLower) {
				continue
			}
		}
		// -Type filter (WorkBuddy)
		if spec.TypeFilter != "" && s.Source == model.SourceWorkBuddy {
			if s.Type != spec.TypeFilter {
				continue
			}
		}
		// -d WithinDays filter
		if spec.WithinStart != nil || spec.WithinEnd != nil {
			if s.LastActivity.IsZero() {
				continue
			}
			if spec.WithinStart != nil && s.LastActivity.Before(*spec.WithinStart) {
				continue
			}
			if spec.WithinEnd != nil && !s.LastActivity.Before(*spec.WithinEnd) {
				continue
			}
		}
		filtered = append(filtered, s)
	}

	// Sort deterministically
	sortBy := strings.ToLower(strings.TrimSpace(spec.SortBy))
	sort.SliceStable(filtered, func(i, j int) bool {
		a, b := filtered[i], filtered[j]
		switch sortBy {
		case "workspacepath":
			aw, bw := strings.ToLower(a.WorkspacePath), strings.ToLower(b.WorkspacePath)
			if aw != bw {
				return aw < bw
			}
			if !a.LastActivity.Equal(b.LastActivity) {
				return a.LastActivity.After(b.LastActivity)
			}
			return strings.ToLower(a.SessionID) < strings.ToLower(b.SessionID)
		case "tokens":
			if a.Tokens.Total != b.Tokens.Total {
				return a.Tokens.Total > b.Tokens.Total
			}
			if !a.LastActivity.Equal(b.LastActivity) {
				return a.LastActivity.After(b.LastActivity)
			}
			return strings.ToLower(a.SessionID) < strings.ToLower(b.SessionID)
		case "credits":
			ac, bc := creditSortVal(a.Credits), creditSortVal(b.Credits)
			if ac != bc {
				return ac > bc
			}
			if !a.LastActivity.Equal(b.LastActivity) {
				return a.LastActivity.After(b.LastActivity)
			}
			return strings.ToLower(a.SessionID) < strings.ToLower(b.SessionID)
		default: // LastActivity desc, SessionID asc (matching PowerShell v1.7.5)
			if !a.LastActivity.Equal(b.LastActivity) {
				return a.LastActivity.After(b.LastActivity)
			}
			return strings.ToLower(a.SessionID) < strings.ToLower(b.SessionID)
		}
	})

	res.MatchedCount = len(filtered)

	start := spec.Offset
	if start < 0 {
		start = 0
	}
	if start > len(filtered) {
		start = len(filtered)
	}
	sliced := filtered[start:]

	effLimit := spec.Limit
	if screenCap > 0 && (effLimit <= 0 || effLimit > screenCap) {
		if effLimit > screenCap {
			effLimit = screenCap
		}
	}
	if effLimit > 0 && len(sliced) > effLimit {
		sliced = sliced[:effLimit]
	}
	res.Sessions = sliced
	res.TokenFallbackWarning = hasUsedFallback(sliced)
	return res
}

func creditSortVal(v *float64) float64 {
	if v == nil {
		return -1
	}
	return *v
}

func normalizeForCompare(p string) string {
	if strings.TrimSpace(p) == "" {
		return ""
	}
	p = strings.ReplaceAll(p, "/", `\`)
	p = strings.TrimRight(p, `\`)
	return p
}
