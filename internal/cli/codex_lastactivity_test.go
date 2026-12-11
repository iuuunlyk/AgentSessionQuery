package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"testing"
	"time"
)

func writeCodexRollout(t *testing.T, root, dayDir, fileName string, lines []string) string {
	t.Helper()
	dir := filepath.Join(root, "sessions", dayDir)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatalf("mkdir sessions: %v", err)
	}
	path := filepath.Join(dir, fileName)
	content := ""
	for _, ln := range lines {
		content += ln + "\n"
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write rollout: %v", err)
	}
	return path
}

func codexJSONLastActivity(t *testing.T, root, cachePath string) map[string]string {
	t.Helper()
	var out, errBuf bytes.Buffer
	code := Run([]string{"codex", "-RootPath", root, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	rows := parseJSONArrayOrObject(t, out.Bytes())
	got := make(map[string]string, len(rows))
	for _, r := range rows {
		sid, _ := r["SessionId"].(string)
		last, _ := r["LastActivity"].(string)
		got[sid] = last
	}
	return got
}

func expectLocalLayout(t *testing.T, rfc3339 string) string {
	t.Helper()
	ts, err := time.Parse(time.RFC3339Nano, rfc3339)
	if err != nil {
		t.Fatalf("parse %s: %v", rfc3339, err)
	}
	return ts.Local().Format("2006-01-02 15:04:05")
}

// BUG-20261211-001: LastActivity must be max(transcript last event ts, session_index updated_at),
// with file ModTime as fallback only when no timestamp source exists.
func TestCodexLastActivityMaxOfEventAndIndex(t *testing.T) {
	root := t.TempDir()

	// A: index stale (older than log) -> log event ts wins
	writeCodexRollout(t, root, "2026/12/11", "rollout-2026-12-11T10-00-00-aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa.jsonl", []string{
		`{"timestamp":"2026-12-10T22:49:59Z","type":"session_meta","payload":{"id":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","cwd":"C:\\Work\\Alpha"}}`,
		`{"timestamp":"2026-12-11T11:16:14Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t1"}}`,
	})
	// B: index newer than log -> index updated_at wins
	writeCodexRollout(t, root, "2026/12/11", "rollout-2026-12-11T08-00-00-bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb.jsonl", []string{
		`{"timestamp":"2026-12-11T08:00:00Z","type":"session_meta","payload":{"id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb","cwd":"C:\\Work\\Beta"}}`,
		`{"timestamp":"2026-12-11T09:00:00Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t2"}}`,
	})
	// C: no index entry -> log event ts wins (no ModTime fallback needed)
	writeCodexRollout(t, root, "2026/12/10", "rollout-2026-12-10T08-00-00-cccccccc-cccc-cccc-cccc-cccccccccccc.jsonl", []string{
		`{"timestamp":"2026-12-10T08:00:00Z","type":"session_meta","payload":{"id":"cccccccc-cccc-cccc-cccc-cccccccccccc","cwd":"C:\\Work\\Gamma"}}`,
		`{"timestamp":"2026-12-10T08:30:00Z","type":"event_msg","payload":{"type":"task_complete","turn_id":"t3"}}`,
	})
	// D: no index entry and no timestamps -> file ModTime fallback
	dPath := writeCodexRollout(t, root, "2026/12/05", "rollout-2026-12-05T07-00-00-dddddddd-dddd-dddd-dddd-dddddddddddd.jsonl", []string{
		`{"type":"session_meta","payload":{"id":"dddddddd-dddd-dddd-dddd-dddddddddddd","cwd":"C:\\Work\\Delta"}}`,
	})
	modTime := time.Date(2026, 12, 5, 7, 0, 0, 0, time.Local)
	if err := os.Chtimes(dPath, modTime, modTime); err != nil {
		t.Fatalf("chtimes: %v", err)
	}

	if err := os.WriteFile(filepath.Join(root, "session_index.jsonl"), []byte(
		`{"id":"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa","thread_name":"Alpha","updated_at":"2026-12-10T22:49:59Z"}`+"\n"+
			`{"id":"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb","thread_name":"Beta","updated_at":"2026-12-11T12:00:00Z"}`+"\n",
	), 0o644); err != nil {
		t.Fatalf("write session_index: %v", err)
	}

	want := map[string]string{
		"aaaaaaaa-aaaa-aaaa-aaaa-aaaaaaaaaaaa": expectLocalLayout(t, "2026-12-11T11:16:14Z"),
		"bbbbbbbb-bbbb-bbbb-bbbb-bbbbbbbbbbbb": expectLocalLayout(t, "2026-12-11T12:00:00Z"),
		"cccccccc-cccc-cccc-cccc-cccccccccccc": expectLocalLayout(t, "2026-12-10T08:30:00Z"),
		"dddddddd-dddd-dddd-dddd-dddddddddddd": modTime.Format("2006-01-02 15:04:05"),
	}

	cachePath := filepath.Join(t.TempDir(), "cache.db")
	got := codexJSONLastActivity(t, root, cachePath)
	for sid, w := range want {
		if got[sid] != w {
			t.Errorf("first run LastActivity[%s]: want=%s got=%s", sid, w, got[sid])
		}
	}

	// Second run must read LastEventNS back from the cache payload (v2) with identical results.
	got2 := codexJSONLastActivity(t, root, cachePath)
	for sid, w := range want {
		if got2[sid] != w {
			t.Errorf("cached run LastActivity[%s]: want=%s got=%s", sid, w, got2[sid])
		}
	}
}

// REQ-20261211-001: screen footer carries a local query timestamp; -AsJson stays pure JSON.
func TestElapsedFooterIncludesQueryTimestamp(t *testing.T) {
	td := testdataDir(t)
	root := filepath.Join(td, "fixtures", "sample-codex")
	footerRe := regexp.MustCompile(`本次查询耗时 \d+\.\d{3}秒 \| 查询时间: \d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2} \(UTC[+-]\d{1,2}(:\d{2})?\)`)

	var out, errBuf bytes.Buffer
	code := Run([]string{"codex", "-RootPath", root, "-Global", "-CachePath", filepath.Join(t.TempDir(), "cache.db")}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, errBuf.String())
	}
	if !footerRe.MatchString(out.String()) {
		t.Errorf("screen view missing query timestamp footer:\n%s", out.String())
	}

	out.Reset()
	errBuf.Reset()
	code = Run([]string{"codex", "-RootPath", root, "-Global", "-AsJson", "-CachePath", filepath.Join(t.TempDir(), "cache.db")}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, errBuf.String())
	}
	if bytes.Contains(out.Bytes(), []byte("查询时间")) {
		t.Errorf("-AsJson output must not contain query timestamp footer")
	}
}
