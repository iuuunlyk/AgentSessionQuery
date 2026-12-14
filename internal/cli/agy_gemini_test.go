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

func TestAgyAdapterAndEmptyProbeFilter(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "providers", "antigravity", "hash123", "antigravity-acp")
	if err := os.MkdirAll(filepath.Join(root, "brain", "11111111-1111-1111-1111-111111111111", ".system_generated", "logs"), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}

	// Seed T3 statev2.sqlite with Chinese UI title overriding Antigravity internal English title
	stateDBPath := filepath.Join(base, "statev2.sqlite")
	sdb, err := sql.Open("sqlite", "file:"+filepath.ToSlash(stateDBPath))
	if err != nil {
		t.Fatalf("open statev2: %v", err)
	}
	_, err = sdb.Exec(`
		CREATE TABLE orchestration_v2_projection_threads (thread_id text PRIMARY KEY, title text);
		CREATE TABLE orchestration_v2_projection_provider_threads (provider_thread_id text, thread_id text, provider text, payload_json text);
		INSERT INTO orchestration_v2_projection_threads VALUES ('t3-thread-1', 'T3界面中文标题');
		INSERT INTO orchestration_v2_projection_provider_threads VALUES (
			'provider-thread:provider:antigravity:native-thread:pending%3Arun%3Athread%3At3-thread-1%3Aordinal%3A1',
			't3-thread-1',
			'antigravity',
			'{"nativeThreadRef":{"driver":"antigravity","nativeId":"11111111-1111-1111-1111-111111111111"}}'
		);
	`)
	_ = sdb.Close()
	if err != nil {
		t.Fatalf("seed statev2: %v", err)
	}

	dbPath := filepath.Join(root, "conversation_summaries.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE conversation_summaries (
			conversation_id text PRIMARY KEY,
			title text NOT NULL DEFAULT "",
			preview text NOT NULL DEFAULT "",
			step_count integer NOT NULL DEFAULT 0,
			last_modified_time datetime NOT NULL,
			workspace_uris text NOT NULL,
			status text NOT NULL DEFAULT "",
			parent_conversation_id text NOT NULL DEFAULT "",
			app_data_dir text NOT NULL DEFAULT ""
		);
		INSERT INTO conversation_summaries VALUES
			('conv-probe-0000', '', '', 0, '0001-01-01 00:00:00+00:00', '["file:///C:/Users/me/AppData/Local/Temp/t3-antigravity-setup-abc"]', 'CASCADE_RUN_STATUS_IDLE', '', 'antigravity-acp'),
			('11111111-1111-1111-1111-111111111111', 'English Auto Title', '', 12, '2026-11-30 03:00:00+00:00', '["file:///D:/Demo/%E9%A1%B9%E7%9B%AE%E7%9B%AE%E5%BD%95"]', 'CASCADE_RUN_STATUS_RUNNING', '', 'antigravity-acp');
	`)
	_ = db.Close()
	if err != nil {
		t.Fatalf("seed db: %v", err)
	}

	trPath := filepath.Join(root, "brain", "11111111-1111-1111-1111-111111111111", ".system_generated", "logs", "transcript.jsonl")
	trContent := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","created_at":"2026-11-30T02:59:00Z","content":"hello"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","created_at":"2026-11-30T03:01:00Z","model":"gemini-3.8-flash-medium","input_tokens":3500,"cache_read_tokens":12000,"output_tokens":200}`,
	}, "\n")
	if err := os.WriteFile(trPath, []byte(trContent), 0o644); err != nil {
		t.Fatalf("write transcript: %v", err)
	}

	cachePath := filepath.Join(t.TempDir(), "agy_cache.db")
	var out, errBuf bytes.Buffer
	code := Run([]string{"agy", "-RootPath", root, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	rows := parseJSONArrayOrObject(t, out.Bytes())
	if len(rows) != 1 {
		t.Fatalf("expected 1 real session (probe filtered out), got %d: %s", len(rows), out.String())
	}
	r := rows[0]
	assertFieldEqual(t, "agy", "11111111-1111-1111-1111-111111111111", "Source", "t3.agy", r["Source"])
	if _, hasLane := r["Lane"]; hasLane {
		t.Errorf("agy JSON row should not contain Lane field anymore, got %#v", r["Lane"])
	}
	assertFieldEqual(t, "agy", "11111111-1111-1111-1111-111111111111", "Title", "T3界面中文标题", r["Title"])
	assertFieldEqual(t, "agy", "11111111-1111-1111-1111-111111111111", "WorkspacePath", `D:\Demo\项目目录`, r["WorkspacePath"])
	assertFieldEqual(t, "agy", "11111111-1111-1111-1111-111111111111", "Model", "gemini-3.8-flash-medium", r["Model"])
	assertFieldEqual(t, "agy", "11111111-1111-1111-1111-111111111111", "Status", "running", r["Status"])
	assertFieldEqual(t, "agy", "11111111-1111-1111-1111-111111111111", "Tokens", float64(15700), r["Tokens"])
	assertFieldEqual(t, "agy", "11111111-1111-1111-1111-111111111111", "InputTokens", float64(3500), r["InputTokens"])
	assertFieldEqual(t, "agy", "11111111-1111-1111-1111-111111111111", "CacheReadTokens", float64(12000), r["CacheReadTokens"])
	assertFieldEqual(t, "agy", "11111111-1111-1111-1111-111111111111", "OutputTokens", float64(200), r["OutputTokens"])
	assertFieldEqual(t, "agy", "11111111-1111-1111-1111-111111111111", "Requests", float64(1), r["Requests"])
	assertFieldEqual(t, "agy", "11111111-1111-1111-1111-111111111111", "Turns", float64(1), r["Turns"])

	// Verify t3-agy table output uses Source column instead of Lane
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"t3-agy", "-RootPath", root, "-Global", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("t3-agy exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	tableOut := out.String()
	if !strings.Contains(tableOut, "Source") || !strings.Contains(tableOut, "t3.agy") {
		t.Errorf("expected Source column with t3.agy in table output, got:\n%s", tableOut)
	}
	if strings.Contains(tableOut, "Lane") {
		t.Errorf("table output should not contain Lane column, got:\n%s", tableOut)
	}

	// Verify native antigravity CLI root reports Source=antigravity
	cliRoot := filepath.Join(t.TempDir(), "antigravity-cli")
	if err := os.MkdirAll(filepath.Join(cliRoot, "brain", "22222222-2222-2222-2222-222222222222", ".system_generated", "logs"), 0o755); err != nil {
		t.Fatalf("mkdir cli: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cliRoot, "brain", "22222222-2222-2222-2222-222222222222", ".system_generated", "logs", "transcript.jsonl"), []byte(trContent), 0o644); err != nil {
		t.Fatalf("write cli transcript: %v", err)
	}
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"antigravity", "-RootPath", cliRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("antigravity exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	cliRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(cliRows) != 1 {
		t.Fatalf("expected 1 native antigravity session, got %d", len(cliRows))
	}
	assertFieldEqual(t, "antigravity", "22222222-2222-2222-2222-222222222222", "Source", "sh.agy", cliRows[0]["Source"])
}

func TestT3ClaudeAndT3CodexTagging(t *testing.T) {
	base := t.TempDir()

	// Seed statev2.sqlite with 1 T3 Claude session and 1 T3 Codex session
	stateDBPath := filepath.Join(base, "statev2.sqlite")
	sdb, err := sql.Open("sqlite", "file:"+filepath.ToSlash(stateDBPath))
	if err != nil {
		t.Fatalf("open statev2: %v", err)
	}
	_, err = sdb.Exec(`
		CREATE TABLE orchestration_v2_projection_threads (thread_id text PRIMARY KEY, title text);
		CREATE TABLE orchestration_v2_projection_provider_threads (provider_thread_id text, thread_id text, provider text, status text, payload_json text);
		CREATE TABLE orchestration_v2_projection_run_attempts (thread_id text, provider text, attempt_ordinal integer, status text, payload_json text);
		INSERT INTO orchestration_v2_projection_threads VALUES
			('t3-claude-th', 'T3里的Claude标题'),
			('t3-codex-th', 'T3里的Codex标题');
		INSERT INTO orchestration_v2_projection_provider_threads VALUES
			('provider-thread:provider:claudeAgent:native-thread:pending%3Arun%3Athread%3At3-claude-th%3Aordinal%3A1', 't3-claude-th', 'claudeAgent', 'idle', '{}'),
			('provider-thread:provider:codex:native-thread:pending%3Arun%3Athread%3At3-codex-th%3Aordinal%3A1', 't3-codex-th', 'codex', 'active', '{}');
		INSERT INTO orchestration_v2_projection_run_attempts VALUES
			('t3-claude-th', 'claudeAgent', 1, 'completed', '{"nativeThreadId":"aaaaaaaa-1111-1111-1111-111111111111"}'),
			('t3-codex-th', 'codex', 1, 'completed', '{"nativeThreadId":"bbbbbbbb-2222-2222-2222-222222222222"}');
	`)
	_ = sdb.Close()
	if err != nil {
		t.Fatalf("seed statev2: %v", err)
	}

	// Seed Claude root with 1 T3 session + 1 native CLI session
	claudeRoot := filepath.Join(base, "claude-data")
	projDir := filepath.Join(claudeRoot, "projects", "demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir claude: %v", err)
	}
	t3ClaudeLine := `{"type":"assistant","timestamp":"2026-11-30T03:00:00Z","cwd":"D:\\Demo","message":{"id":"m1","model":"claude-sonnet-4-6","usage":{"input_tokens":100,"output_tokens":50}}}`
	nativeClaudeLine := `{"type":"custom-title","customTitle":"原生Claude标题"}` + "\n" + `{"type":"assistant","timestamp":"2026-11-30T02:00:00Z","cwd":"D:\\Demo","message":{"id":"m2","model":"claude-sonnet-4-6","usage":{"input_tokens":80,"output_tokens":20}}}`
	if err := os.WriteFile(filepath.Join(projDir, "aaaaaaaa-1111-1111-1111-111111111111.jsonl"), []byte(t3ClaudeLine), 0o644); err != nil {
		t.Fatalf("write t3 claude: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, "cccccccc-3333-3333-3333-333333333333.jsonl"), []byte(nativeClaudeLine), 0o644); err != nil {
		t.Fatalf("write native claude: %v", err)
	}

	cachePath := filepath.Join(t.TempDir(), "t3_cache.db")
	var out, errBuf bytes.Buffer

	// Plan A: asq claude returns both claude and t3-claude
	code := Run([]string{"claude", "-RootPath", claudeRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("claude exit=%d stderr=%s", code, errBuf.String())
	}
	clRows := indexBySessionID(parseJSONArrayOrObject(t, out.Bytes()))
	if len(clRows) != 2 {
		t.Fatalf("expected 2 claude sessions (Plan A), got %d", len(clRows))
	}
	assertFieldEqual(t, "claude", "aaaaaaaa-1111-1111-1111-111111111111", "Source", "t3.claude", clRows["aaaaaaaa-1111-1111-1111-111111111111"]["Source"])
	assertFieldEqual(t, "claude", "aaaaaaaa-1111-1111-1111-111111111111", "Title", "T3里的Claude标题", clRows["aaaaaaaa-1111-1111-1111-111111111111"]["Title"])
	assertFieldEqual(t, "claude", "aaaaaaaa-1111-1111-1111-111111111111", "Status", "completed", clRows["aaaaaaaa-1111-1111-1111-111111111111"]["Status"])
	assertFieldEqual(t, "claude", "cccccccc-3333-3333-3333-333333333333", "Source", "sh.claude", clRows["cccccccc-3333-3333-3333-333333333333"]["Source"])
	if st, hasSt := clRows["cccccccc-3333-3333-3333-333333333333"]["Status"]; hasSt && st != "" {
		t.Errorf("native claude session should omit empty Status in JSON, got %#v", st)
	}

	// Plan A: asq claude table automatically displays Source and Status columns, and -HideStatus hides Status
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"claude", "-RootPath", claudeRoot, "-Global", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("claude table exit=%d stderr=%s", code, errBuf.String())
	}
	if !strings.Contains(out.String(), "Source") || !strings.Contains(out.String(), "t3.claude") || !strings.Contains(out.String(), "Status") || !strings.Contains(out.String(), "completed") {
		t.Errorf("expected Source and Status columns with t3.claude completed in claude table, got:\n%s", out.String())
	}
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"claude", "-RootPath", claudeRoot, "-Global", "-HideStatus", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("claude -HideStatus exit=%d stderr=%s", code, errBuf.String())
	}
	if strings.Contains(out.String(), "Status") {
		t.Errorf("expected -HideStatus to hide Status column in claude table, got:\n%s", out.String())
	}

	// asq t3-cld (and legacy alias t3-claude) returns ONLY the t3-cld session
	for _, selector := range []string{"t3-cld", "t3-claude"} {
		out.Reset()
		errBuf.Reset()
		code = Run([]string{selector, "-RootPath", claudeRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("%s exit=%d stderr=%s", selector, code, errBuf.String())
		}
		t3ClRows := parseJSONArrayOrObject(t, out.Bytes())
		if len(t3ClRows) != 1 {
			t.Fatalf("expected 1 %s session, got %d", selector, len(t3ClRows))
		}
		assertFieldEqual(t, selector, "aaaaaaaa-1111-1111-1111-111111111111", "Source", "t3.claude", t3ClRows[0]["Source"])
		assertFieldEqual(t, selector, "aaaaaaaa-1111-1111-1111-111111111111", "Status", "completed", t3ClRows[0]["Status"])
	}

	// Seed Codex root with 1 T3 session + 1 native CLI session
	codexRoot := filepath.Join(base, "codex-data")
	sessDir := filepath.Join(codexRoot, "sessions", "2026", "11", "30")
	if err := os.MkdirAll(sessDir, 0o755); err != nil {
		t.Fatalf("mkdir codex: %v", err)
	}
	codexMeta := `{"type":"session_meta","payload":{"cwd":"D:\\Demo"}}` + "\n" + `{"type":"turn_context","payload":{"model":"gpt-5.4"}}`
	if err := os.WriteFile(filepath.Join(sessDir, "rollout-2026-11-30T10-00-00-bbbbbbbb-2222-2222-2222-222222222222.jsonl"), []byte(codexMeta), 0o644); err != nil {
		t.Fatalf("write t3 codex: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sessDir, "rollout-2026-11-30T09-00-00-dddddddd-4444-4444-4444-444444444444.jsonl"), []byte(codexMeta), 0o644); err != nil {
		t.Fatalf("write native codex: %v", err)
	}

	for _, selector := range []string{"t3-cdx", "t3-codex"} {
		out.Reset()
		errBuf.Reset()
		code = Run([]string{selector, "-RootPath", codexRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("%s exit=%d stderr=%s", selector, code, errBuf.String())
		}
		t3CxRows := parseJSONArrayOrObject(t, out.Bytes())
		if len(t3CxRows) != 1 {
			t.Fatalf("expected 1 %s session, got %d", selector, len(t3CxRows))
		}
		assertFieldEqual(t, selector, "bbbbbbbb-2222-2222-2222-222222222222", "Source", "t3.codex", t3CxRows[0]["Source"])
		assertFieldEqual(t, selector, "bbbbbbbb-2222-2222-2222-222222222222", "Title", "T3里的Codex标题", t3CxRows[0]["Title"])
		assertFieldEqual(t, selector, "bbbbbbbb-2222-2222-2222-222222222222", "Status", "running", t3CxRows[0]["Status"])
	}
}

func TestGeminiCLIAdapterAndTokenMath(t *testing.T) {
	root := t.TempDir()
	projDir := filepath.Join(root, "tmp", "demo-proj")
	chatsDir := filepath.Join(projDir, "chats")
	if err := os.MkdirAll(chatsDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(projDir, ".project_root"), []byte(`D:\Work\GeminiDemo`), 0o644); err != nil {
		t.Fatalf("write .project_root: %v", err)
	}
	sessionJSON := `{
		"sessionId": "gem-1111-2222-3333",
		"startTime": "2026-04-10T05:47:00Z",
		"lastUpdated": "2026-04-10T05:50:00Z",
		"kind": "main",
		"summary": "生成项目日报",
		"messages": [
			{"id":"m1","type":"user","content":[{"text":"帮我生成日报"}]},
			{"id":"m2","type":"gemini","model":"gemini-3-flash-preview","tokens":{"input":9841,"output":63,"cached":8236,"thoughts":244,"tool":0,"total":10148}}
		]
	}`
	if err := os.WriteFile(filepath.Join(chatsDir, "session-2026-04-10T05-47-gem1111.json"), []byte(sessionJSON), 0o644); err != nil {
		t.Fatalf("write session: %v", err)
	}

	cachePath := filepath.Join(t.TempDir(), "gemini_cache.db")
	var out, errBuf bytes.Buffer
	code := Run([]string{"gemini", "-RootPath", root, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	rows := parseJSONArrayOrObject(t, out.Bytes())
	if len(rows) != 1 {
		t.Fatalf("expected 1 gemini session, got %d", len(rows))
	}
	r := rows[0]
	assertFieldEqual(t, "gemini", "gem-1111-2222-3333", "Title", "生成项目日报", r["Title"])
	assertFieldEqual(t, "gemini", "gem-1111-2222-3333", "WorkspacePath", `D:\Work\GeminiDemo`, r["WorkspacePath"])
	assertFieldEqual(t, "gemini", "gem-1111-2222-3333", "Model", "gemini-3-flash-preview", r["Model"])
	// 9841 - 8236 = 1605 exclusive input; total = 1605 + 63 + 8236 + 244 = 10148
	assertFieldEqual(t, "gemini", "gem-1111-2222-3333", "Tokens", float64(10148), r["Tokens"])
	assertFieldEqual(t, "gemini", "gem-1111-2222-3333", "InputTokens", float64(1605), r["InputTokens"])
	assertFieldEqual(t, "gemini", "gem-1111-2222-3333", "OutputTokens", float64(63), r["OutputTokens"])
	assertFieldEqual(t, "gemini", "gem-1111-2222-3333", "CacheReadTokens", float64(8236), r["CacheReadTokens"])
	assertFieldEqual(t, "gemini", "gem-1111-2222-3333", "ReasoningTokens", float64(244), r["ReasoningTokens"])
	assertFieldEqual(t, "gemini", "gem-1111-2222-3333", "Requests", float64(1), r["Requests"])
	assertFieldEqual(t, "gemini", "gem-1111-2222-3333", "Turns", float64(1), r["Turns"])
}
