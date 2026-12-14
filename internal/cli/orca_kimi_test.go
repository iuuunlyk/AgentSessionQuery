package cli

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"
)

func seedOrcaDB(t *testing.T, dbPath string, rows [][2]string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatalf("mkdir orca db: %v", err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatalf("open orca db: %v", err)
	}
	defer db.Close()

	if _, err := db.Exec(`CREATE TABLE agent_session_records (session_id TEXT PRIMARY KEY, record_json TEXT NOT NULL);`); err != nil {
		t.Fatalf("create orca table: %v", err)
	}
	for _, r := range rows {
		if _, err := db.Exec(`INSERT INTO agent_session_records(session_id, record_json) VALUES (?, ?)`, r[0], r[1]); err != nil {
			t.Fatalf("insert orca row %s: %v", r[0], err)
		}
	}
}

func TestOrcaClaudeAdoptedCodeBuddySubagentAndEmptyTabs(t *testing.T) {
	base := t.TempDir()
	orcaDB := filepath.Join(base, "orca", "agent-session-domain.db")

	seedOrcaDB(t, orcaDB, [][2]string{
		// 1) Empty unlaunched Orca tab (providerHandleChain is empty -> MUST be ignored)
		{
			"empty-tab-0001",
			`{"sessionId":"empty-tab-0001","provider":"claude","conversationName":"空标签","updatedAt":1796280000000,"providerHandleChain":[],"lastTurn":null}`,
		},
		// 2) Claude adopted session with null conversationName (keeps native title, tags Source=or-cld + AdoptedFrom)
		{
			"orca-cl-adopted",
			`{"sessionId":"orca-cl-adopted","provider":"claude","conversationName":null,"updatedAt":1796200000000,"lastTurn":{"state":"settled","at":1796200000000,"outcome":"success"},"providerHandleChain":[{"linkId":"l1","origin":"adopted","observedAt":1796190000000,"handle":{"provider":"claude","sessionId":"aaaaaaaa-1111-1111-1111-111111111111"}},{"linkId":"l2","origin":"resumed","observedAt":1796200000000,"handle":{"provider":"claude","sessionId":"aaaaaaaa-1111-1111-1111-111111111111"}}]}`,
		},
		// 3) CodeBuddy Orca session (nativeId under transport=acp; subagent inherits or-cdb)
		{
			"orca-cb-0001",
			`{"sessionId":"orca-cb-0001","provider":"codebuddy","conversationName":"Orca里的CB任务","updatedAt":1796210000000,"lastTurn":{"state":"open","at":1796210000000},"providerHandleChain":[{"linkId":"c1","origin":"created","observedAt":1796210000000,"handle":{"transport":"acp","agent":"codebuddy","nativeId":"01a22fa4-0000-0000-0000-000000000001"}}]}`,
		},
	})

	// Seed Claude sessions (1 adopted by Orca, 1 pure native)
	claudeRoot := filepath.Join(base, "claude-data")
	clProj := filepath.Join(claudeRoot, "projects", "demo")
	if err := os.MkdirAll(clProj, 0o755); err != nil {
		t.Fatalf("mkdir claude: %v", err)
	}
	adoptedClaude := `{"type":"custom-title","customTitle":"富途选股和量化"}` + "\n" +
		`{"type":"assistant","timestamp":"2026-12-02T08:06:00Z","cwd":"D:\\Quant","message":{"id":"m1","model":"claude-opus-4-5","usage":{"input_tokens":500,"output_tokens":100,"cache_read_input_tokens":1000}}}`
	nativeClaude := `{"type":"custom-title","customTitle":"纯原生Claude会话"}` + "\n" +
		`{"type":"assistant","timestamp":"2026-12-02T05:00:00Z","cwd":"D:\\Native","message":{"id":"m2","model":"claude-sonnet-4-6","usage":{"input_tokens":200,"output_tokens":50}}}`
	if err := os.WriteFile(filepath.Join(clProj, "aaaaaaaa-1111-1111-1111-111111111111.jsonl"), []byte(adoptedClaude), 0o644); err != nil {
		t.Fatalf("write adopted claude: %v", err)
	}
	if err := os.WriteFile(filepath.Join(clProj, "bbbbbbbb-2222-2222-2222-222222222222.jsonl"), []byte(nativeClaude), 0o644); err != nil {
		t.Fatalf("write native claude: %v", err)
	}

	cachePath := filepath.Join(t.TempDir(), "orca_cache.db")
	var out, errBuf bytes.Buffer

	// Family `asq claude` sees both or-cld (with native title retained) and native claude
	code := Run([]string{"claude", "-RootPath", claudeRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("claude exit=%d stderr=%s", code, errBuf.String())
	}
	clRows := indexBySessionID(parseJSONArrayOrObject(t, out.Bytes()))
	if len(clRows) != 2 {
		t.Fatalf("expected 2 claude rows, got %d", len(clRows))
	}
	adRow := clRows["aaaaaaaa-1111-1111-1111-111111111111"]
	assertFieldEqual(t, "orca-cl", "aaaaaaaa", "Source", "orca.claude", adRow["Source"])
	assertFieldEqual(t, "orca-cl", "aaaaaaaa", "Title", "富途选股和量化", adRow["Title"])
	assertFieldEqual(t, "orca-cl", "aaaaaaaa", "Status", "completed", adRow["Status"])
	assertFieldEqual(t, "orca-cl", "aaaaaaaa", "AdoptedFrom", "sh.claude -> orca", adRow["AdoptedFrom"])

	natRow := clRows["bbbbbbbb-2222-2222-2222-222222222222"]
	assertFieldEqual(t, "native-cl", "bbbbbbbb", "Source", "sh.claude", natRow["Source"])
	if _, hasAF := natRow["AdoptedFrom"]; hasAF {
		t.Errorf("pure native claude should omit AdoptedFrom, got %#v", natRow["AdoptedFrom"])
	}

	// `asq or-cld` and `asq orca-claude` aliases both filter strictly to or-cld
	for _, sel := range []string{"or-cld", "orca-claude"} {
		out.Reset()
		errBuf.Reset()
		code = Run([]string{sel, "-RootPath", claudeRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("%s exit=%d stderr=%s", sel, code, errBuf.String())
		}
		orClRows := parseJSONArrayOrObject(t, out.Bytes())
		if len(orClRows) != 1 || orClRows[0]["SessionId"] != "aaaaaaaa-1111-1111-1111-111111111111" {
			t.Fatalf("expected 1 or-cld row for %s, got: %s", sel, out.String())
		}
	}

	// Detail view `-s aaaaaaaa` displays Source: or-cld and AdoptedFrom: claude -> orca
	out.Reset()
	code = Run([]string{"claude", "-RootPath", claudeRoot, "-s", "aaaaaaaa", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "Source:") || !strings.Contains(out.String(), "orca.claude") || !strings.Contains(out.String(), "AdoptedFrom:") || !strings.Contains(out.String(), "sh.claude -> orca") {
		t.Errorf("detail -s view missing Orca adopted metadata (code=%d):\n%s", code, out.String())
	}

	// Seed CodeBuddy Orca session + subagent
	cbRoot := filepath.Join(base, "codebuddy-data")
	cbSub := filepath.Join(cbRoot, "projects", "demo", "01a22fa4-0000-0000-0000-000000000001", "subagents")
	if err := os.MkdirAll(cbSub, 0o755); err != nil {
		t.Fatalf("mkdir cb: %v", err)
	}
	cbMain := `{"id":"u1","timestamp":1796210001000,"type":"message","role":"user","content":"开始任务","cwd":"D:\\Work\\Route"}` + "\n" +
		`{"id":"a1","timestamp":1796210002000,"type":"message","role":"assistant","status":"completed","providerData":{"messageId":"m1","model":"glm-5.4","rawUsage":{"prompt_tokens":1000,"completion_tokens":100,"total_tokens":1100,"prompt_cache_hit_tokens":200,"prompt_cache_miss_tokens":800,"credit":0.1}}}`
	cbSubLine := `{"id":"su1","timestamp":1796210003000,"type":"message","role":"user","content":"子任务","cwd":"D:\\Work\\Route"}` + "\n" +
		`{"id":"sa1","timestamp":1796210004000,"type":"message","role":"assistant","status":"completed","providerData":{"messageId":"sm1","model":"glm-5.4","rawUsage":{"prompt_tokens":500,"completion_tokens":50,"total_tokens":550,"prompt_cache_hit_tokens":100,"prompt_cache_miss_tokens":400,"credit":0.05}}}`
	if err := os.WriteFile(filepath.Join(cbRoot, "projects", "demo", "01a22fa4-0000-0000-0000-000000000001.jsonl"), []byte(cbMain), 0o644); err != nil {
		t.Fatalf("write cb main: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cbSub, "agent-xyz99999.jsonl"), []byte(cbSubLine), 0o644); err != nil {
		t.Fatalf("write cb sub: %v", err)
	}

	out.Reset()
	code = Run([]string{"or-cdb", "-RootPath", cbRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("or-cdb exit=%d stderr=%s", code, errBuf.String())
	}
	cbRows := indexBySessionID(parseJSONArrayOrObject(t, out.Bytes()))
	if len(cbRows) != 2 {
		t.Fatalf("expected 2 or-cdb rows (main + subagent), got %d: %s", len(cbRows), out.String())
	}
	assertFieldEqual(t, "or-cdb", "main", "Source", "orca.codebuddy", cbRows["01a22fa4-0000-0000-0000-000000000001"]["Source"])
	assertFieldEqual(t, "or-cdb", "main", "Title", "Orca里的CB任务", cbRows["01a22fa4-0000-0000-0000-000000000001"]["Title"])
	assertFieldEqual(t, "or-cdb", "main", "Status", "running", cbRows["01a22fa4-0000-0000-0000-000000000001"]["Status"])
	assertFieldEqual(t, "or-cdb", "sub", "Source", "orca.codebuddy", cbRows["agent-xyz99999"]["Source"])
}

func TestKimiAdapterOrcaTitleOverrideAndUsageScopes(t *testing.T) {
	base := t.TempDir()
	orcaDB := filepath.Join(base, "orca", "agent-session-domain.db")
	seedOrcaDB(t, orcaDB, [][2]string{
		// Live ACP worker whose last turn is settled -> MUST report completed, not running
		{
			"orca-kimi-1",
			`{"sessionId":"orca-kimi-1","provider":"kimi","conversationName":"Boss投递","updatedAt":1796280706167,"lease":{"claimStatus":"live"},"lastTurn":{"state":"settled","at":1796280706167,"outcome":"success"},"providerHandleChain":[{"linkId":"k1","origin":"created","observedAt":1796274988260,"handle":{"transport":"acp","agent":"kimi","nativeId":"session_baaceb85-8637-4db8-ab24-29e33f0a3a89"}}]}`,
		},
	})

	kimiRoot := filepath.Join(base, "kimi-code")
	// 1) Active Orca-hosted Kimi session
	s1Dir := filepath.Join(kimiRoot, "sessions", "wd_proj1", "session_baaceb85-8637-4db8-ab24-29e33f0a3a89", "agents", "main")
	// 2) Native active Kimi session
	s2Dir := filepath.Join(kimiRoot, "sessions", "wd_proj2", "session_native00-0000-0000-0000-000000000002", "agents", "main")
	// 3) Deleted session marked in session_index.jsonl (must be skipped)
	s3Dir := filepath.Join(kimiRoot, "sessions", "wd_proj2", "session_deleted0-0000-0000-0000-000000000003", "agents", "main")
	for _, d := range []string{s1Dir, s2Dir, s3Dir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	idxContent := strings.Join([]string{
		`{"sessionId":"session_deleted0-0000-0000-0000-000000000003","workDir":"D:\\Work"}`,
		`{"sessionId":"session_deleted0-0000-0000-0000-000000000003","deleted":true}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(kimiRoot, "session_index.jsonl"), []byte(idxContent), 0o644); err != nil {
		t.Fatalf("write index: %v", err)
	}

	// State + Wire for s1 (includes both turn and session usageScope)
	s1State := `{"id":"session_baaceb85-8637-4db8-ab24-29e33f0a3a89","cwd":"D:\\InWorkingSelf\\2026kevin","title":"Continue work from the prior Orca session...","lastTurnReason":"completed","createdAt":1796274984000,"updatedAt":1796280706167}`
	s1Wire := strings.Join([]string{
		`{"type":"profile.bind","agentId":"main","modelAlias":"kimi-code/k3-256k","time":1796274988000}`,
		`{"type":"turn.prompt","agentId":"main","turnId":0,"time":1796274989000}`,
		`{"type":"usage.record","agentId":"main","model":"kimi-code/k3-256k","usage":{"inputOther":1000,"output":200,"inputCacheRead":5000,"inputCacheCreation":50},"usageScope":"turn","time":1796274990000}`,
		`{"type":"usage.record","agentId":"main","model":"kimi-code/k3-256k","usage":{"inputOther":300,"output":100,"inputCacheRead":2000,"inputCacheCreation":0},"usageScope":"session","time":1796279900000}`,
		`{"type":"turn.ended","agentId":"main","turnId":0,"reason":"completed","time":1796280706000}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(s1Dir)), "state.json"), []byte(s1State), 0o644); err != nil {
		t.Fatalf("write s1 state: %v", err)
	}
	// Kimi also writes a notify/state.json inside each session folder -> must NOT create a bogus "notify" session
	notifyDir := filepath.Join(filepath.Dir(filepath.Dir(s1Dir)), "notify")
	if err := os.MkdirAll(notifyDir, 0o755); err != nil {
		t.Fatalf("mkdir notify: %v", err)
	}
	if err := os.WriteFile(filepath.Join(notifyDir, "state.json"), []byte(`{"lastNotifiedTurn":1}`), 0o644); err != nil {
		t.Fatalf("write notify state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(s1Dir, "wire.jsonl"), []byte(s1Wire), 0o644); err != nil {
		t.Fatalf("write s1 wire: %v", err)
	}

	// State + Wire for s2 (native kimi)
	s2State := `{"id":"session_native00-0000-0000-0000-000000000002","cwd":"D:\\Demo\\KimiNative","title":"原生Kimi排查日志","lastTurnReason":"cancelled","updatedAt":1796270000000}`
	s2Wire := strings.Join([]string{
		`{"type":"turn.prompt","agentId":"main","turnId":0,"time":1796269990000}`,
		`{"type":"usage.record","agentId":"main","model":"kimi-code/kimi-for-coding","usage":{"inputOther":500,"output":50,"inputCacheRead":0,"inputCacheCreation":0},"usageScope":"turn","time":1796269995000}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(s2Dir)), "state.json"), []byte(s2State), 0o644); err != nil {
		t.Fatalf("write s2 state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(s2Dir, "wire.jsonl"), []byte(s2Wire), 0o644); err != nil {
		t.Fatalf("write s2 wire: %v", err)
	}

	// Deleted s3 state
	s3State := `{"id":"session_deleted0-0000-0000-0000-000000000003","cwd":"D:\\Work","title":"已删除会话","updatedAt":1796260000000}`
	if err := os.WriteFile(filepath.Join(filepath.Dir(filepath.Dir(s3Dir)), "state.json"), []byte(s3State), 0o644); err != nil {
		t.Fatalf("write s3 state: %v", err)
	}

	cachePath := filepath.Join(t.TempDir(), "kimi_cache.db")
	var out, errBuf bytes.Buffer
	code := Run([]string{"kimi", "-RootPath", kimiRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("kimi exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	rows := indexBySessionID(parseJSONArrayOrObject(t, out.Bytes()))
	if len(rows) != 2 {
		t.Fatalf("expected 2 active kimi sessions (deleted skipped), got %d: %s", len(rows), out.String())
	}

	r1 := rows["session_baaceb85-8637-4db8-ab24-29e33f0a3a89"]
	assertFieldEqual(t, "kimi-orca", "baaceb85", "Source", "orca.kimi", r1["Source"])
	assertFieldEqual(t, "kimi-orca", "baaceb85", "Title", "Boss投递", r1["Title"])
	assertFieldEqual(t, "kimi-orca", "baaceb85", "Model", "kimi-code/k3-256k", r1["Model"])
	assertFieldEqual(t, "kimi-orca", "baaceb85", "Status", "completed", r1["Status"])
	assertFieldEqual(t, "kimi-orca", "baaceb85", "InputTokens", float64(1300), r1["InputTokens"])
	assertFieldEqual(t, "kimi-orca", "baaceb85", "OutputTokens", float64(300), r1["OutputTokens"])
	assertFieldEqual(t, "kimi-orca", "baaceb85", "CacheReadTokens", float64(7000), r1["CacheReadTokens"])
	assertFieldEqual(t, "kimi-orca", "baaceb85", "CacheWriteTokens", float64(50), r1["CacheWriteTokens"])
	assertFieldEqual(t, "kimi-orca", "baaceb85", "Tokens", float64(8650), r1["Tokens"])
	assertFieldEqual(t, "kimi-orca", "baaceb85", "Requests", float64(2), r1["Requests"])
	assertFieldEqual(t, "kimi-orca", "baaceb85", "Turns", float64(1), r1["Turns"])
	if rc, _ := r1["ResumeCommand"].(string); !strings.Contains(rc, "kimi -S 'session_baaceb85-8637-4db8-ab24-29e33f0a3a89'") {
		t.Errorf("unexpected kimi ResumeCommand: %q", rc)
	}

	r2 := rows["session_native00-0000-0000-0000-000000000002"]
	assertFieldEqual(t, "kimi-native", "native00", "Source", "sh.kimi", r2["Source"])
	assertFieldEqual(t, "kimi-native", "native00", "Title", "原生Kimi排查日志", r2["Title"])
	assertFieldEqual(t, "kimi-native", "native00", "Status", "cancelled", r2["Status"])

	// `asq or-kim` returns only or-kim, and table view strips session_ prefix to 8-char UUID prefix
	out.Reset()
	code = Run([]string{"or-kim", "-RootPath", kimiRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("or-kim exit=%d stderr=%s", code, errBuf.String())
	}
	orRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(orRows) != 1 || orRows[0]["Source"] != "orca.kimi" {
		t.Fatalf("expected 1 orca.kimi session, got: %s", out.String())
	}
	out.Reset()
	code = Run([]string{"kimi", "-RootPath", kimiRoot, "-Global", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "baaceb85") || strings.Contains(out.String(), "notify") {
		t.Fatalf("kimi table output unexpected (code=%d):\n%s", code, out.String())
	}

	// Verify `or` alias maps to `orca` and `orca-*` aliases map cleanly
	for raw, want := range map[string]string{
		"or":             "orca",
		"orca":           "orca",
		"orca-claude":    "orca.claude",
		"orca-codex":     "orca.codex",
		"orca-codebuddy": "orca.codebuddy",
		"orca-agy":       "orca.agy",
		"orca-kimi":      "orca.kimi",
		"t3-claude":      "t3.claude",
		"t3-codex":       "t3.codex",
		"t3-cb":          "t3.codebuddy",
	} {
		opts, err := ParseArgs([]string{raw, "-g"}, time.Now())
		if err != nil {
			t.Fatalf("ParseArgs(%s) unexpected error: %v", raw, err)
		}
		if opts.Source != want {
			t.Errorf("ParseArgs(%s).Source = %q, want %q", raw, opts.Source, want)
		}
	}
}

func TestOrcaAntigravitySplitFromNative(t *testing.T) {
	base := t.TempDir()
	orcaDB := filepath.Join(base, "orca", "agent-session-domain.db")
	seedOrcaDB(t, orcaDB, [][2]string{
		{
			"orca-agy-1",
			`{"sessionId":"orca-agy-1","provider":"antigravity","conversationName":"Boss岗位筛选与简历投递","updatedAt":1796282098021,"lastTurn":{"state":"open","at":1796281938063},"providerHandleChain":[{"linkId":"a1","origin":"created","observedAt":1796179860000,"handle":{"transport":"acp","agent":"antigravity","nativeId":"2a81b5b2-24aa-4a25-b3e1-f899dbda0bc5"}}]}`,
		},
	})

	cliRoot := filepath.Join(base, "antigravity-cli")
	b1 := filepath.Join(cliRoot, "brain", "2a81b5b2-24aa-4a25-b3e1-f899dbda0bc5", ".system_generated", "logs")
	b2 := filepath.Join(cliRoot, "brain", "99999999-aaaa-bbbb-cccc-dddddddddddd", ".system_generated", "logs")
	for _, d := range []string{b1, b2} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	dbPath := filepath.Join(cliRoot, "conversation_summaries.db")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatalf("open agy db: %v", err)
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
			('2a81b5b2-24aa-4a25-b3e1-f899dbda0bc5', 'Set Up Ego Lite', '', 5, '2026-12-03 07:00:00+00:00', '["file:///D:/Demo/2026kevin"]', 'CASCADE_RUN_STATUS_IDLE', '', 'antigravity-cli'),
			('99999999-aaaa-bbbb-cccc-dddddddddddd', '原生独立AGY会话', '', 3, '2026-12-02 07:00:00+00:00', '["file:///D:/Demo/Native"]', 'CASCADE_RUN_STATUS_IDLE', '', 'antigravity-cli');
	`)
	_ = db.Close()
	if err != nil {
		t.Fatalf("seed agy db: %v", err)
	}

	tr := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","created_at":"2026-12-03T06:59:00Z","content":"hi"}` + "\n" +
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","created_at":"2026-12-03T07:00:00Z","model":"gemini-4-neon","input_tokens":100,"output_tokens":20}`
	if err := os.WriteFile(filepath.Join(b1, "transcript.jsonl"), []byte(tr), 0o644); err != nil {
		t.Fatalf("write tr1: %v", err)
	}
	if err := os.WriteFile(filepath.Join(b2, "transcript.jsonl"), []byte(tr), 0o644); err != nil {
		t.Fatalf("write tr2: %v", err)
	}

	cachePath := filepath.Join(t.TempDir(), "agy_orca_cache.db")
	var out, errBuf bytes.Buffer

	// `asq agy` returns BOTH or-agy and antigravity
	code := Run([]string{"agy", "-RootPath", cliRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("agy exit=%d stderr=%s", code, errBuf.String())
	}
	rows := indexBySessionID(parseJSONArrayOrObject(t, out.Bytes()))
	if len(rows) != 2 {
		t.Fatalf("expected 2 agy rows, got %d: %s", len(rows), out.String())
	}
	assertFieldEqual(t, "agy-orca", "2a81b5b2", "Source", "orca.agy", rows["2a81b5b2-24aa-4a25-b3e1-f899dbda0bc5"]["Source"])
	assertFieldEqual(t, "agy-orca", "2a81b5b2", "Title", "Boss岗位筛选与简历投递", rows["2a81b5b2-24aa-4a25-b3e1-f899dbda0bc5"]["Title"])
	assertFieldEqual(t, "agy-orca", "2a81b5b2", "Status", "running", rows["2a81b5b2-24aa-4a25-b3e1-f899dbda0bc5"]["Status"])
	assertFieldEqual(t, "agy-native", "99999999", "Source", "sh.agy", rows["99999999-aaaa-bbbb-cccc-dddddddddddd"]["Source"])

	// `asq antigravity` is unified with `asq agy` and returns BOTH or-agy and antigravity
	out.Reset()
	code = Run([]string{"antigravity", "-RootPath", cliRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("antigravity exit=%d stderr=%s", code, errBuf.String())
	}
	fullRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(fullRows) != 2 {
		t.Fatalf("expected 2 rows for unified antigravity selector, got: %s", out.String())
	}

	// `asq antigravity -host cli` returns ONLY pure native CLI
	out.Reset()
	code = Run([]string{"antigravity", "-host", "cli", "-RootPath", cliRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("antigravity -host cli exit=%d stderr=%s", code, errBuf.String())
	}
	natRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(natRows) != 1 || natRows[0]["SessionId"] != "99999999-aaaa-bbbb-cccc-dddddddddddd" {
		t.Fatalf("expected only native antigravity CLI row, got: %s", out.String())
	}

	// `asq or-agy` returns ONLY Orca antigravity
	out.Reset()
	code = Run([]string{"or-agy", "-RootPath", cliRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("or-agy exit=%d stderr=%s", code, errBuf.String())
	}
	orRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(orRows) != 1 || orRows[0]["SessionId"] != "2a81b5b2-24aa-4a25-b3e1-f899dbda0bc5" || orRows[0]["Source"] != "orca.agy" {
		t.Fatalf("expected only orca.agy row, got: %s", out.String())
	}
}

func TestKimiDesktopAdapterDBMetaCompatAndSubagents(t *testing.T) {
	base := t.TempDir()
	desktopRoot := filepath.Join(base, "kimi-desktop")
	daimonDir := filepath.Join(desktopRoot, "daimon-share", "daimon")
	kimiHome := filepath.Join(daimonDir, "runtime", "kimi-code", "home")
	sessionsDir := filepath.Join(kimiHome, "sessions")

	// 1) kimi-code-v2 session (int64 ms, no title in state.json, input[] prompt, 1 subagent)
	v2ConvDir := filepath.Join(sessionsDir, "wd_token-dashboard", "conv-8486cdfdb3c9cde053bb877e")
	// 2) legacy v1 session (ISO string timestamps, workDir, <meta> prefix, "New conversation" in DB)
	v1ConvDir := filepath.Join(sessionsDir, "wd_legacy", "conv-ba84e1d70dde76d784d9446d")
	// 3) orphan conv-* directory NOT in conversations.sqlite (must be filtered out when DB is present)
	orphanDir := filepath.Join(sessionsDir, "wd_orphan", "conv-0a2a184717bcafd661cc8575")
	// 4) ctitle-* helper session (must ALWAYS be filtered out)
	ctitleDir := filepath.Join(sessionsDir, "wd_token-dashboard", "ctitle-01a245ab-0d98-7f0a-a691-cd08a6612c22")

	for _, d := range []string{
		filepath.Join(v2ConvDir, "agents", "main"),
		filepath.Join(v2ConvDir, "agents", "agent-0"),
		filepath.Join(v1ConvDir, "agents", "main"),
		filepath.Join(orphanDir, "agents", "main"),
		filepath.Join(ctitleDir, "agents", "main"),
		filepath.Join(daimonDir, "agents", "main", "sessions", "hosted-logical"),
		filepath.Join(desktopRoot, "kimi-agent"),
	} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	// Seed conversations.sqlite
	convDBPath := filepath.Join(daimonDir, "agents", "main", "sessions", "hosted-logical", "conversations.sqlite")
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(convDBPath))
	if err != nil {
		t.Fatalf("open conv sqlite: %v", err)
	}
	_, err = db.Exec(`
		CREATE TABLE conversations (
			agent_id TEXT NOT NULL,
			conversation_key TEXT NOT NULL,
			session_key TEXT NOT NULL,
			conversation_id TEXT NOT NULL,
			kernel_type TEXT,
			kernel_session_id TEXT,
			workspace_path TEXT,
			extra_json TEXT,
			title TEXT NOT NULL,
			title_status TEXT NOT NULL,
			first_user_text TEXT,
			updated_at_ms INTEGER NOT NULL
		);
		INSERT INTO conversations VALUES
			('main', 'agent:main:main:conversation:a056f1ca-2275-4e50-993e-459d4e6b0919', 'agent:main:main', 'a056f1ca-2275-4e50-993e-459d4e6b0919', 'kimi-code-v2', 'conv-8486cdfdb3c9cde053bb877e', 'D:\git_my_project\token-dashboard', '{"runtimePreferences":{"modelAlias":"k3-agent"}}', '解析 token-dashboard 仓库', 'generated', '解析仓库', 1796476908715),
			('main', 'agent:main:main:conversation:c91c5d1e-9ef6-41ae-9533-0062ef9b7cd8', 'agent:main:main', 'c91c5d1e-9ef6-41ae-9533-0062ef9b7cd8', 'kimi-code', 'conv-ba84e1d70dde76d784d9446d', '', '{"runtimePreferences":{"modelAlias":"k3-agent"}}', 'New conversation', 'failed', '比较两个技能有什么区别？', 1784607910442);
	`)
	_ = db.Close()
	if err != nil {
		t.Fatalf("seed conv sqlite: %v", err)
	}

	// Seed kimi-agent/conversation-statuses.json
	if err := os.WriteFile(
		filepath.Join(desktopRoot, "kimi-agent", "conversation-statuses.json"),
		[]byte(`{"agent:main:main:conversation:a056f1ca-2275-4e50-993e-459d4e6b0919":"completed","agent:main:main:conversation:c91c5d1e-9ef6-41ae-9533-0062ef9b7cd8":"failed"}`),
		0o644,
	); err != nil {
		t.Fatalf("write statuses: %v", err)
	}

	// v2 state + main wire + agent-0 subagent wire
	v2State := `{"id":"conv-8486cdfdb3c9cde053bb877e","version":2,"cwd":"D:/git_my_project/token-dashboard","custom":{"sessionKind":"conversation","conversationKey":"agent:main:main:conversation:a056f1ca-2275-4e50-993e-459d4e6b0919"},"lastTurnReason":"completed","createdAt":1796465166427,"updatedAt":1796476908713}`
	v2Wire := strings.Join([]string{
		`{"type":"turn.prompt","input":[{"type":"text","text":"<meta awareness=\"low\" timestamp=\"2026-12-05 18:06\" />\n解析当前仓库结构"}],"time":1796465167000}`,
		`{"type":"usage.record","model":"k3-agent","usage":{"inputOther":1000,"output":250,"inputCacheRead":4000,"inputCacheCreation":100},"usageScope":"turn","time":1796476908000}`,
		`{"type":"turn.ended","reason":"completed","time":1796476908713}`,
	}, "\n")
	v2SubWire := strings.Join([]string{
		`{"type":"turn.prompt","input":[{"type":"text","text":"子任务：检查目录结构"}],"time":1796465200000}`,
		`{"type":"usage.record","model":"k3-agent","usage":{"inputOther":500,"output":100,"inputCacheRead":2000,"inputCacheCreation":0},"usageScope":"turn","time":1796465205000}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(v2ConvDir, "state.json"), []byte(v2State), 0o644); err != nil {
		t.Fatalf("write v2 state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(v2ConvDir, "agents", "main", "wire.jsonl"), []byte(v2Wire), 0o644); err != nil {
		t.Fatalf("write v2 wire: %v", err)
	}
	if err := os.WriteFile(filepath.Join(v2ConvDir, "agents", "agent-0", "wire.jsonl"), []byte(v2SubWire), 0o644); err != nil {
		t.Fatalf("write v2 sub wire: %v", err)
	}

	// v1 legacy state (no id, ISO timestamps, workDir, <meta> prefix in title) + wire
	v1State := `{"createdAt":"2026-07-21T04:24:44.172Z","updatedAt":"2026-07-21T04:24:45.452Z","title":"<meta awareness=\"low\" timestamp=\"2026-07-21 12:24\" /> 比较两个技能有什么区别？","workDir":"C:/Users/demo/workspace","custom":{"sessionKind":"conversation","conversationKey":"agent:main:main:conversation:c91c5d1e-9ef6-41ae-9533-0062ef9b7cd8"}}`
	v1Wire := `{"type":"turn.prompt","input":[{"type":"text","text":"<meta awareness=\"low\" timestamp=\"2026-07-21 12:24\" />\n比较两个技能有什么区别？"}],"time":1784607885000}`
	if err := os.WriteFile(filepath.Join(v1ConvDir, "state.json"), []byte(v1State), 0o644); err != nil {
		t.Fatalf("write v1 state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(v1ConvDir, "agents", "main", "wire.jsonl"), []byte(v1Wire), 0o644); err != nil {
		t.Fatalf("write v1 wire: %v", err)
	}

	// Orphan + ctitle
	if err := os.WriteFile(filepath.Join(orphanDir, "state.json"), []byte(`{"id":"conv-0a2a184717bcafd661cc8575","workDir":"C:/Users/demo","title":"已删除孤儿","updatedAt":1790000000000}`), 0o644); err != nil {
		t.Fatalf("write orphan state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ctitleDir, "state.json"), []byte(`{"createdAt":"2026-12-05T10:00:00Z","updatedAt":"2026-12-05T10:00:01Z","title":"Generate a concise title","custom":{"sessionKind":"conversation-title"}}`), 0o644); err != nil {
		t.Fatalf("write ctitle state: %v", err)
	}

	cachePath := filepath.Join(t.TempDir(), "kimi_desktop_cache.db")
	var out, errBuf bytes.Buffer

	// Full kimi-desktop query (should return v2 + v2/agent-0 + v1 = 3 rows; orphan & ctitle excluded)
	code := Run([]string{"kimi-desktop", "-RootPath", desktopRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("kimi-desktop exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	rows := indexBySessionID(parseJSONArrayOrObject(t, out.Bytes()))
	if len(rows) != 3 {
		t.Fatalf("expected 3 kimi-desktop rows (2 main + 1 subagent), got %d:\n%s", len(rows), out.String())
	}

	rV2 := rows["conv-8486cdfdb3c9cde053bb877e"]
	assertFieldEqual(t, "kd-v2", "8486cdfd", "Source", "app.kimiwork", rV2["Source"])
	assertFieldEqual(t, "kd-v2", "8486cdfd", "Title", "解析 token-dashboard 仓库", rV2["Title"])
	assertFieldEqual(t, "kd-v2", "8486cdfd", "Model", "k3-agent", rV2["Model"])
	assertFieldEqual(t, "kd-v2", "8486cdfd", "Status", "completed", rV2["Status"])
	assertFieldEqual(t, "kd-v2", "8486cdfd", "Tokens", float64(5350), rV2["Tokens"])
	assertFieldEqual(t, "kd-v2", "8486cdfd", "IsSubagent", false, rV2["IsSubagent"])
	if rV2["ResumeCommand"] != nil {
		t.Errorf("kimi-desktop ResumeCommand should be nil, got %#v", rV2["ResumeCommand"])
	}

	rSub := rows["agent-0-8486cdfdb3c9cde053bb877e"]
	if rSub == nil {
		t.Fatalf("missing subagent row agent-0-8486cdfdb3c9cde053bb877e in: %s", out.String())
	}
	assertFieldEqual(t, "kd-sub", "ag-0-8486", "Source", "app.kimiwork", rSub["Source"])
	assertFieldEqual(t, "kd-sub", "ag-0-8486", "IsSubagent", true, rSub["IsSubagent"])
	assertFieldEqual(t, "kd-sub", "ag-0-8486", "ParentSessionId", "conv-8486cdfdb3c9cde053bb877e", rSub["ParentSessionId"])
	assertFieldEqual(t, "kd-sub", "ag-0-8486", "Title", "子任务：检查目录结构", rSub["Title"])
	assertFieldEqual(t, "kd-sub", "ag-0-8486", "Tokens", float64(2600), rSub["Tokens"])

	rV1 := rows["conv-ba84e1d70dde76d784d9446d"]
	assertFieldEqual(t, "kd-v1", "ba84e1d7", "Source", "app.kimiwork", rV1["Source"])
	assertFieldEqual(t, "kd-v1", "ba84e1d7", "Title", "比较两个技能有什么区别？", rV1["Title"])
	assertFieldEqual(t, "kd-v1", "ba84e1d7", "WorkspacePath", `C:\Users\demo\workspace`, rV1["WorkspacePath"])
	assertFieldEqual(t, "kd-v1", "ba84e1d7", "Status", "failed", rV1["Status"])
	assertFieldEqual(t, "kd-v1", "ba84e1d7", "Model", "k3-agent", rV1["Model"])

	// --main-only hides the subagent
	out.Reset()
	code = Run([]string{"kimi-desktop", "-RootPath", desktopRoot, "-Global", "--main-only", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("kimi-desktop --main-only exit=%d stderr=%s", code, errBuf.String())
	}
	mainRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(mainRows) != 2 {
		t.Fatalf("expected 2 main rows with --main-only, got %d: %s", len(mainRows), out.String())
	}

	// Table view strips conv- prefix and uses ag-0-8486 short ID; detail -s lookup by short ID works
	out.Reset()
	code = Run([]string{"kimi", "-RootPath", desktopRoot, "-Global", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "8486cdfd") || !strings.Contains(out.String(), "ag-0-8486") || !strings.Contains(out.String(), "app.kimiwork") {
		t.Fatalf("kimi table output unexpected (code=%d):\n%s", code, out.String())
	}
	out.Reset()
	code = Run([]string{"kimi-desktop", "-RootPath", desktopRoot, "-s", "ag-0-8486", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "ParentSessionId:") || !strings.Contains(out.String(), "conv-8486cdfdb3c9cde053bb877e") {
		t.Fatalf("detail -s ag-0-8486 failed (code=%d):\n%s", code, out.String())
	}

	// Verify aliases
	for _, al := range []string{"kimi-desktop", "km-desk", "kimi-desk", "kimi-app", "app.kimiwork", "app/kimiwork"} {
		opts, err := ParseArgs([]string{al, "-g"}, time.Now())
		if err != nil || opts.Source != "app.kimiwork" {
			t.Fatalf("ParseArgs(%s) want app.kimiwork, got %q (err=%v)", al, opts.Source, err)
		}
	}
}
