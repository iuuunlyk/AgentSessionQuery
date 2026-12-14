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

func seedAgySummariesDB(t *testing.T, dbPath string, rows [][5]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatalf("mkdir agy db dir: %v", err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatalf("open agy db: %v", err)
	}
	defer db.Close()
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
	`)
	if err != nil {
		t.Fatalf("create conversation_summaries: %v", err)
	}
	for _, r := range rows {
		if _, err := db.Exec(
			`INSERT INTO conversation_summaries VALUES (?, ?, '', 15, ?, ?, 'CASCADE_RUN_STATUS_IDLE', '', ?)`,
			r[0], r[1], r[2], r[3], r[4],
		); err != nil {
			t.Fatalf("insert summary %s: %v", r[0], err)
		}
	}
}

func TestOrcaAgySessionsDirectoryAndNativeTitle(t *testing.T) {
	base := t.TempDir()
	orcaDB := filepath.Join(base, "orca", "agent-session-domain.db")
	seedOrcaDB(t, orcaDB, [][2]string{
		{
			"orca-agy-1",
			`{"sessionId":"orca-agy-1","provider":"antigravity","conversationName":"Orca界面重命名标题","updatedAt":1796656466892,"lastTurn":{"state":"settled","at":1796656466892,"outcome":"success"},"providerHandleChain":[{"linkId":"a1","origin":"created","observedAt":1796656466892,"handle":{"transport":"acp","agent":"antigravity","nativeId":"aaaa1111-1111-1111-1111-111111111111"}}]}`,
		},
	})

	agySessionsRoot := filepath.Join(base, "orca", "agy-sessions")
	hashA := filepath.Join(agySessionsRoot, "hashaaaa")
	hashB := filepath.Join(agySessionsRoot, "hashbbbb")

	seedAgySummariesDB(t, filepath.Join(hashA, "conversation_summaries.db"), [][5]string{
		{"aaaa1111-1111-1111-1111-111111111111", "原生底层标题A", "2026-12-08 06:00:00+00:00", `["file:///D:/Demo/ProjA"]`, "hashaaaa"},
	})
	seedAgySummariesDB(t, filepath.Join(hashB, "conversation_summaries.db"), [][5]string{
		{"bbbb2222-2222-2222-2222-222222222222", "孤立新库会话B", "2026-12-08 07:00:00+00:00", `["file:///D:/Demo/ProjB"]`, "hashbbbb"},
	})

	for _, pair := range [][2]string{
		{hashA, "aaaa1111-1111-1111-1111-111111111111"},
		{hashB, "bbbb2222-2222-2222-2222-222222222222"},
	} {
		trPath := filepath.Join(pair[0], "brain", pair[1], ".system_generated", "logs", "transcript.jsonl")
		if err := os.MkdirAll(filepath.Dir(trPath), 0o755); err != nil {
			t.Fatalf("mkdir transcript: %v", err)
		}
		trBody := strings.Join([]string{
			`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","created_at":"2026-12-08T05:59:00Z","content":"hi"}`,
			`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-12-08T06:00:00Z","model":"gemini-4-hydrogen","input_tokens":1000,"output_tokens":120}`,
		}, "\n")
		if err := os.WriteFile(trPath, []byte(trBody), 0o644); err != nil {
			t.Fatalf("write transcript: %v", err)
		}
	}

	cachePath := filepath.Join(base, "cache.db")
	var out, errBuf bytes.Buffer

	code := Run([]string{"or-agy", "-RootPath", agySessionsRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("or-agy exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	rows := indexBySessionID(parseJSONArrayOrObject(t, out.Bytes()))
	if len(rows) != 2 {
		t.Fatalf("expected 2 or-agy sessions from agy-sessions, got %d: %s", len(rows), out.String())
	}
	rowA := rows["aaaa1111-1111-1111-1111-111111111111"]
	assertFieldEqual(t, "agy-sessions", "aaaa", "Source", "orca.agy", rowA["Source"])
	assertFieldEqual(t, "agy-sessions", "aaaa", "Title", "Orca界面重命名标题", rowA["Title"])
	assertFieldEqual(t, "agy-sessions", "aaaa", "NativeTitle", "原生底层标题A", rowA["NativeTitle"])
	assertFieldEqual(t, "agy-sessions", "aaaa", "Tokens", float64(1120), rowA["Tokens"])

	rowB := rows["bbbb2222-2222-2222-2222-222222222222"]
	assertFieldEqual(t, "agy-sessions", "bbbb", "Source", "orca.agy", rowB["Source"])
	assertFieldEqual(t, "agy-sessions", "bbbb", "Title", "孤立新库会话B", rowB["Title"])
	assertFieldEqual(t, "agy-sessions", "bbbb", "NativeTitle", "孤立新库会话B", rowB["NativeTitle"])

	out.Reset()
	code = Run([]string{"or-agy", "-RootPath", agySessionsRoot, "-Global", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || strings.Contains(out.String(), "NativeTitle") {
		t.Errorf("default table must hide NativeTitle column (code=%d):\n%s", code, out.String())
	}
	out.Reset()
	code = Run([]string{"or-agy", "-RootPath", agySessionsRoot, "-Global", "-NativeTitle", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "NativeTitle") || !strings.Contains(out.String(), "原生底层标题A") {
		t.Errorf("-NativeTitle table missing NativeTitle column or value (code=%d):\n%s", code, out.String())
	}

	out.Reset()
	code = Run([]string{"or-agy", "-RootPath", agySessionsRoot, "-s", "aaaa1111", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "Orca界面重命名标题") || !strings.Contains(out.String(), "NativeTitle:") || !strings.Contains(out.String(), "原生底层标题A") {
		t.Errorf("-s detail view missing Title/NativeTitle diff (code=%d):\n%s", code, out.String())
	}

	out.Reset()
	code = Run([]string{"or-agy", "-RootPath", agySessionsRoot, "-Global", "-t", "原生底层标题A", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("-t NativeTitle exit=%d stderr=%s", code, errBuf.String())
	}
	tRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(tRows) != 1 || tRows[0]["SessionId"] != "aaaa1111-1111-1111-1111-111111111111" {
		t.Fatalf("-t NativeTitle should match aaaa1111, got: %s", out.String())
	}
}

func TestMiraHostedSessionsAndMultiHostArbitration(t *testing.T) {
	base := t.TempDir()

	orcaDB := filepath.Join(base, "orca", "agent-session-domain.db")
	seedOrcaDB(t, orcaDB, [][2]string{
		{
			"orca-prev-1",
			`{"sessionId":"orca-prev-1","provider":"antigravity","conversationName":"旧Orca标题","updatedAt":1796600000000,"lastTurn":{"state":"settled","at":1796600000000,"outcome":"success"},"providerHandleChain":[{"linkId":"l1","origin":"created","observedAt":1796600000000,"handle":{"transport":"acp","agent":"antigravity","nativeId":"11111111-aaaa-1111-1111-111111111111"}}]}`,
		},
	})

	miraRoot := filepath.Join(base, ".mirasim")
	if err := os.MkdirAll(filepath.Join(miraRoot, "plugin-index"), 0o755); err != nil {
		t.Fatalf("mkdir plugin-index: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(miraRoot, "run-owners"), 0o755); err != nil {
		t.Fatalf("mkdir run-owners: %v", err)
	}
	if err := os.WriteFile(filepath.Join(miraRoot, "run-owners", "1001.json"), []byte(`{"pid":1001,"boot":"boot-live","beatAt":1796887000000}`), 0o644); err != nil {
		t.Fatalf("write run-owner: %v", err)
	}
	piJSON := `{
		"titles": {
			"antigravity:11111111-aaaa-1111-1111-111111111111": "Mira界面新标题",
			"antigravity:22222222-bbbb-2222-2222-222222222222": "不应误标Mira"
		},
		"workdirs": {
			"antigravity:11111111-aaaa-1111-1111-111111111111": "D:\\Demo\\MiraProj"
		}
	}`
	if err := os.WriteFile(filepath.Join(miraRoot, "plugin-index", "demo.json"), []byte(piJSON), 0o644); err != nil {
		t.Fatalf("write plugin-index: %v", err)
	}

	writeRecord := func(agent, sid, body string) {
		p := filepath.Join(miraRoot, "sessions", agent, sid, "record.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir record: %v", err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("write record: %v", err)
		}
	}
	writeRecord("antigravity", "11111111-aaaa-1111-1111-111111111111", `{
		"agent":"antigravity","sessionId":"11111111-aaaa-1111-1111-111111111111",
		"workdir":"D:\\Demo\\MiraProj","createdAt":"2026-12-10T06:00:00Z","updatedAt":"2026-12-10T06:55:00Z",
		"title":"截断首句","runState":"running","runPid":1001,"runOwnerBoot":"boot-live"
	}`)
	writeRecord("claude", "cccc3333-3333-3333-3333-333333333333", `{
		"agent":"claude","sessionId":"cccc3333-3333-3333-3333-333333333333",
		"workdir":"D:\\Demo\\ClaudeMira","createdAt":"2026-12-10T05:00:00Z","updatedAt":"2026-12-10T05:10:00Z",
		"title":"MiraClaude备用标题","runState":"running","runPid":9999,"runOwnerBoot":"boot-dead"
	}`)

	agyRoot := filepath.Join(base, "antigravity-cli")
	seedAgySummariesDB(t, filepath.Join(agyRoot, "conversation_summaries.db"), [][5]string{
		{"11111111-aaaa-1111-1111-111111111111", "原生Agy标题1", "2026-12-10 06:55:00+00:00", `["file:///D:/Demo/MiraProj"]`, "antigravity-cli"},
		{"22222222-bbbb-2222-2222-222222222222", "纯原生Agy会话2", "2026-12-10 04:00:00+00:00", `["file:///D:/Demo/NativeProj"]`, "antigravity-cli"},
	})
	for _, cid := range []string{"11111111-aaaa-1111-1111-111111111111", "22222222-bbbb-2222-2222-222222222222"} {
		tp := filepath.Join(agyRoot, "brain", cid, ".system_generated", "logs", "transcript.jsonl")
		if err := os.MkdirAll(filepath.Dir(tp), 0o755); err != nil {
			t.Fatalf("mkdir agy tr: %v", err)
		}
		if err := os.WriteFile(tp, []byte(`{"step_index":0,"source":"MODEL","created_at":"2026-12-10T06:55:00Z","model":"gemini-4-hydrogen","input_tokens":400,"output_tokens":100}`), 0o644); err != nil {
			t.Fatalf("write agy tr: %v", err)
		}
	}

	claudeRoot := filepath.Join(base, "claude-data")
	clProj := filepath.Join(claudeRoot, "projects", "D--Demo-ClaudeMira")
	if err := os.MkdirAll(clProj, 0o755); err != nil {
		t.Fatalf("mkdir claude: %v", err)
	}
	clLines := strings.Join([]string{
		`{"type":"user","timestamp":"2026-12-10T05:00:00Z","message":{"role":"user","content":"开始Mira任务"}}`,
		`{"type":"assistant","requestId":"r1","timestamp":"2026-12-10T05:01:00Z","message":{"id":"m1","role":"assistant","model":"claude-opus-4-6","usage":{"input_tokens":300,"output_tokens":50}}}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(clProj, "cccc3333-3333-3333-3333-333333333333.jsonl"), []byte(clLines), 0o644); err != nil {
		t.Fatalf("write claude: %v", err)
	}

	cachePath := filepath.Join(base, "cache.db")
	var out, errBuf bytes.Buffer

	code := Run([]string{"agy", "-RootPath", agyRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("agy exit=%d stderr=%s", code, errBuf.String())
	}
	agyRows := indexBySessionID(parseJSONArrayOrObject(t, out.Bytes()))
	if len(agyRows) != 2 {
		t.Fatalf("expected 2 agy rows, got %d: %s", len(agyRows), out.String())
	}
	r1 := agyRows["11111111-aaaa-1111-1111-111111111111"]
	assertFieldEqual(t, "mira-agy", "1111", "Source", "mira.agy", r1["Source"])
	assertFieldEqual(t, "mira-agy", "1111", "Host", "mira", r1["Host"])
	assertFieldEqual(t, "mira-agy", "1111", "Title", "Mira界面新标题", r1["Title"])
	assertFieldEqual(t, "mira-agy", "1111", "NativeTitle", "原生Agy标题1", r1["NativeTitle"])
	assertFieldEqual(t, "mira-agy", "1111", "Status", "running", r1["Status"])
	assertFieldEqual(t, "mira-agy", "1111", "AdoptedFrom", "orca -> mira", r1["AdoptedFrom"])

	r2 := agyRows["22222222-bbbb-2222-2222-222222222222"]
	assertFieldEqual(t, "native-agy", "2222", "Source", "sh.agy", r2["Source"])
	assertFieldEqual(t, "native-agy", "2222", "Title", "纯原生Agy会话2", r2["Title"])

	out.Reset()
	code = Run([]string{"mr-agy", "-RootPath", agyRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("mr-agy exit=%d stderr=%s", code, errBuf.String())
	}
	mrOnly := parseJSONArrayOrObject(t, out.Bytes())
	if len(mrOnly) != 1 || mrOnly[0]["SessionId"] != "11111111-aaaa-1111-1111-111111111111" {
		t.Fatalf("mr-agy expected 1 row, got: %s", out.String())
	}

	out.Reset()
	code = Run([]string{"mr-cld", "-RootPath", claudeRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("mr-cld exit=%d stderr=%s", code, errBuf.String())
	}
	clRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(clRows) != 1 {
		t.Fatalf("expected 1 mr-cld row, got %d: %s", len(clRows), out.String())
	}
	assertFieldEqual(t, "mr-cld", "cccc", "Source", "mira.claude", clRows[0]["Source"])
	assertFieldEqual(t, "mr-cld", "cccc", "Status", "idle", clRows[0]["Status"])
	assertFieldEqual(t, "mr-cld", "cccc", "WorkspacePath", `D:\Demo\ClaudeMira`, clRows[0]["WorkspacePath"])
}
