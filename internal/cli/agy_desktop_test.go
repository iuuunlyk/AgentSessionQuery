package cli

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	_ "modernc.org/sqlite"
)

func TestAgyDesktopAdapterAndCLIMirrorFilter(t *testing.T) {
	base := t.TempDir()
	desktopRoot := filepath.Join(base, "antigravity")
	if err := os.MkdirAll(filepath.Join(desktopRoot, "conversations"), 0o755); err != nil {
		t.Fatalf("mkdir conversations: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(desktopRoot, "brain", "tempmediaStorage"), 0o755); err != nil {
		t.Fatalf("mkdir tempmediaStorage: %v", err)
	}

	// Seed desktop conversation_summaries.db with real desktop sessions + mirrored CLI rows + empty probe
	dbPath := filepath.Join(desktopRoot, "conversation_summaries.db")
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE conversation_summaries (
			conversation_id TEXT PRIMARY KEY,
			title TEXT,
			preview TEXT,
			step_count INTEGER,
			last_modified_time TEXT,
			workspace_uris TEXT,
			status TEXT,
			source TEXT,
			project_id TEXT,
			parent_conversation_id TEXT,
			app_data_dir TEXT
		);
		INSERT INTO conversation_summaries VALUES
			('45dc48f6-1b20-4e88-a99a-47264332053b', 'Antigravity Context Monitor Analysis', 'Antigravity Context Monitor Analysis', 100, '2026-12-09 04:00:49+00:00', '', 'CASCADE_RUN_STATUS_IDLE', '', 'outside-of-project', '', 'antigravity'),
			('77777777-2222-3333-4444-555555555555', '桌面项目子任务', '', 12, '2026-12-09 06:00:00+00:00', '["file:///D:/Demo/DesktopProj"]', 'CASCADE_RUN_STATUS_IDLE', '', 'proj-1', '45dc48f6-1b20-4e88-a99a-47264332053b', 'antigravity'),
			('d323d04c-aaaa-bbbb-cccc-111111111111', '', 'Mirrored CLI session', 229, '2026-12-10 07:21:53+00:00', '["file:///D:/Demo/CLI"]', 'CASCADE_RUN_STATUS_IDLE', 'CORTEX_TRAJECTORY_SOURCE_CLI', 'default-cli-project', '', 'antigravity'),
			('92e67fc5-aaaa-bbbb-cccc-222222222222', '', 'Fallback CLI mirror without source col value', 50, '2026-12-08 07:00:00+00:00', '', 'CASCADE_RUN_STATUS_IDLE', '', 'default-cli-project', '', 'antigravity'),
			('00000000-0000-0000-0000-000000000000', '', '', 0, '2026-12-09 01:00:00+00:00', '', 'CASCADE_RUN_STATUS_IDLE', '', 'outside-of-project', '', 'antigravity');
	`)
	db.Close()
	if err != nil {
		t.Fatalf("seed desktop db: %v", err)
	}

	// Local entity files for real desktop sessions
	writeDesktopTranscript := func(cid, body string) {
		dir := filepath.Join(desktopRoot, "brain", cid, ".system_generated", "logs")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir transcript dir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, "transcript.jsonl"), []byte(body), 0o644); err != nil {
			t.Fatalf("write transcript: %v", err)
		}
		if err := os.WriteFile(filepath.Join(desktopRoot, "conversations", cid+".db"), []byte("dummy"), 0o644); err != nil {
			t.Fatalf("write conv db: %v", err)
		}
	}
	writeDesktopTranscript("45dc48f6-1b20-4e88-a99a-47264332053b",
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","created_at":"2026-12-09T03:59:26Z","content":"Analyze repo"}`+"\n"+
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-12-09T04:00:49Z","model":"claude-opus-5-5-medium","input_tokens":3000,"output_tokens":500,"cache_read_tokens":10000,"cache_write_tokens":200,"reasoning_tokens":100}`+"\n",
	)
	writeDesktopTranscript("77777777-2222-3333-4444-555555555555",
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","created_at":"2026-12-09T05:59:00Z","content":"Subagent task"}`+"\n"+
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-12-09T06:00:00Z","model":"gemini-4-neon-high","input_tokens":400,"output_tokens":100}`+"\n",
	)

	cachePath := filepath.Join(t.TempDir(), "agy_desktop_cache.db")
	var out, errBuf bytes.Buffer

	// 1) `asq agy-desktop` returns ONLY the 2 real desktop sessions (CLI mirrors & empty probe excluded)
	code := Run([]string{"agy-desktop", "-RootPath", desktopRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("agy-desktop exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	rows := parseJSONArrayOrObject(t, out.Bytes())
	if len(rows) != 2 {
		t.Fatalf("expected 2 agy-desktop rows (CLI mirrors & empty probe filtered), got %d: %s", len(rows), out.String())
	}
	byID := make(map[string]map[string]any, len(rows))
	for _, r := range rows {
		byID[r["SessionId"].(string)] = r
	}
	mainRow, ok := byID["45dc48f6-1b20-4e88-a99a-47264332053b"]
	if !ok {
		t.Fatalf("missing main desktop session in %s", out.String())
	}
	assertFieldEqual(t, "agy-desktop", "45dc48f6", "Source", "agy-desktop", mainRow["Source"])
	assertFieldEqual(t, "agy-desktop", "45dc48f6", "Engine", "agy", mainRow["Engine"])
	assertFieldEqual(t, "agy-desktop", "45dc48f6", "Host", "desktop", mainRow["Host"])
	assertFieldEqual(t, "agy-desktop", "45dc48f6", "Model", "claude-opus-5-5-medium", mainRow["Model"])
	assertFieldEqual(t, "agy-desktop", "45dc48f6", "Tokens", float64(13800), mainRow["Tokens"])
	assertFieldEqual(t, "agy-desktop", "45dc48f6", "Requests", float64(1), mainRow["Requests"])
	assertFieldEqual(t, "agy-desktop", "45dc48f6", "Turns", float64(1), mainRow["Turns"])

	subRow, ok := byID["77777777-2222-3333-4444-555555555555"]
	if !ok {
		t.Fatalf("missing subagent desktop session in %s", out.String())
	}
	assertFieldEqual(t, "agy-desktop-sub", "77777777", "Source", "agy-desktop", subRow["Source"])
	assertFieldEqual(t, "agy-desktop-sub", "77777777", "WorkspacePath", `D:\Demo\DesktopProj`, subRow["WorkspacePath"])

	// 2) `--main-only` hides desktop subagent
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"agy-app", "-RootPath", desktopRoot, "-Global", "--main-only", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("agy-app --main-only exit=%d stderr=%s", code, errBuf.String())
	}
	mainOnly := parseJSONArrayOrObject(t, out.Bytes())
	if len(mainOnly) != 1 || mainOnly[0]["SessionId"] != "45dc48f6-1b20-4e88-a99a-47264332053b" {
		t.Fatalf("expected 1 main session with --main-only, got: %s", out.String())
	}

	// 3) Orthogonal `-ai agy -host desktop` and unified `asq antigravity` both work on desktop root
	for _, argv := range [][]string{
		{"-ai", "agy", "-host", "desktop", "-RootPath", desktopRoot, "-Global", "-AsJson", "-CachePath", cachePath},
		{"antigravity", "-RootPath", desktopRoot, "-Global", "-AsJson", "-CachePath", cachePath},
	} {
		out.Reset()
		errBuf.Reset()
		code = Run(argv, &out, &errBuf)
		if code != 0 {
			t.Fatalf("%v exit=%d stderr=%s", argv, code, errBuf.String())
		}
		got := parseJSONArrayOrObject(t, out.Bytes())
		if len(got) != 2 {
			t.Fatalf("%v expected 2 rows, got %d: %s", argv, len(got), out.String())
		}
	}

	// 4) Detail view prints Source: agy-desktop and does NOT emit ResumeCommand
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"agy-desktop", "-RootPath", desktopRoot, "-s", "45dc48f6", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("agy-desktop -s exit=%d stderr=%s", code, errBuf.String())
	}
	detail := out.String()
	if !strings.Contains(detail, "Source:           agy-desktop") {
		t.Fatalf("expected Source: agy-desktop in detail view:\n%s", detail)
	}
	if strings.Contains(detail, "ResumeCommand:") {
		t.Fatalf("desktop detail view should not contain ResumeCommand:\n%s", detail)
	}
}
