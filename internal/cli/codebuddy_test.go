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

func TestCodeBuddyAdapterT3TaggingAndTokenIdentity(t *testing.T) {
	base := t.TempDir()
	// Place synthetic T3 statev2.sqlite in parent directory of cbRoot so t3meta finds it via -RootPath ancestor lookup
	statePath := filepath.Join(base, "statev2.sqlite")
	sdb, err := sql.Open("sqlite", statePath)
	if err != nil {
		t.Fatalf("open synthetic t3 statev2.sqlite: %v", err)
	}
	t3Schema := `
		CREATE TABLE orchestration_v2_projection_threads (
			thread_id TEXT PRIMARY KEY,
			title TEXT NOT NULL DEFAULT ''
		);
		CREATE TABLE orchestration_v2_projection_provider_threads (
			provider_thread_id TEXT PRIMARY KEY,
			thread_id TEXT NOT NULL,
			provider TEXT NOT NULL,
			payload_json TEXT NOT NULL
		);
		CREATE TABLE orchestration_v2_projection_run_attempts (
			attempt_id TEXT PRIMARY KEY,
			thread_id TEXT NOT NULL,
			provider TEXT NOT NULL,
			payload_json TEXT NOT NULL
		);
		INSERT INTO orchestration_v2_projection_threads VALUES
			('t3-thread-cb1', 'T3 CodeBuddy 会话标题');
		INSERT INTO orchestration_v2_projection_provider_threads VALUES
			('provider-thread:provider:acpRegistry:native-thread:pending%3A1', 't3-thread-cb1', 'acpRegistry_codebuddy_code',
			 '{"nativeThreadRef":{"driver":"acpRegistry","nativeId":"01a22b9a-8607-7774-b1a2-0c34bc656122"}}');
		INSERT INTO orchestration_v2_projection_run_attempts VALUES
			('attempt-cb1', 't3-thread-cb1', 'acpRegistry_codebuddy_code',
			 '{"nativeThreadId":"01a22b9a-8607-7774-b1a2-0c34bc656122"}');
	`
	if _, err := sdb.Exec(t3Schema); err != nil {
		t.Fatalf("seed t3 statev2.sqlite: %v", err)
	}
	_ = sdb.Close()

	cbRoot := filepath.Join(base, "codebuddy-root")
	projT3 := filepath.Join(cbRoot, "projects", "t3-scratch")
	projNative := filepath.Join(cbRoot, "projects", "native-proj")
	subDir := filepath.Join(projT3, "01a22b9a-8607-7774-b1a2-0c34bc656122", "subagents")
	for _, d := range []string{projT3, projNative, subDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	// 1) T3-managed CodeBuddy session (with inclusive prompt_tokens + completion_tokens & thinking)
	t3Lines := strings.Join([]string{
		`{"type":"session-meta","id":"m1","sessionId":"01a22b9a-8607-7774-b1a2-0c34bc656122","timestamp":1796027879820}`,
		`{"id":"u1","timestamp":1796027881817,"type":"message","role":"user","content":[{"type":"input_text","text":"<t3_code_instructions>internal</t3_code_instructions> hi"}],"sessionId":"01a22b9a-8607-7774-b1a2-0c34bc656122","cwd":"D:\\Work\\DemoT3"}`,
		`{"id":"t1","timestamp":1796027897098,"type":"ai-title","aiTitle":"内部 AI 标题","sessionId":"01a22b9a-8607-7774-b1a2-0c34bc656122","cwd":"D:\\Work\\DemoT3"}`,
		`{"id":"a1","timestamp":1796027904938,"type":"message","role":"assistant","status":"completed","providerData":{"messageId":"msg-1","model":"hy4-flash-free","rawUsage":{"prompt_tokens":32581,"completion_tokens":66,"total_tokens":32647,"prompt_cache_hit_tokens":1024,"prompt_cache_miss_tokens":31557,"prompt_cache_write_tokens":0,"completion_thinking_tokens":56,"credit":0}},"sessionId":"01a22b9a-8607-7774-b1a2-0c34bc656122","cwd":"D:\\Work\\DemoT3"}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(projT3, "01a22b9a-8607-7774-b1a2-0c34bc656122.jsonl"), []byte(t3Lines), 0o644); err != nil {
		t.Fatalf("write t3 cb jsonl: %v", err)
	}

	// 2) Subagent under T3 session should inherit t3-cb
	subLines := strings.Join([]string{
		`{"id":"su1","timestamp":1796027906000,"type":"message","role":"user","content":"check logs","cwd":"D:\\Work\\DemoT3"}`,
		`{"id":"sa1","timestamp":1796027908000,"type":"message","role":"assistant","status":"completed","providerData":{"messageId":"smsg-1","model":"hy4-flash-free","rawUsage":{"prompt_tokens":1000,"completion_tokens":100,"total_tokens":1100,"prompt_cache_hit_tokens":200,"prompt_cache_miss_tokens":800,"completion_thinking_tokens":20,"credit":0.12}},"cwd":"D:\\Work\\DemoT3"}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(subDir, "agent-abc12345.jsonl"), []byte(subLines), 0o644); err != nil {
		t.Fatalf("write subagent jsonl: %v", err)
	}

	// 3) Native CodeBuddy session (with /rename override and paid credit)
	nativeLines := strings.Join([]string{
		`{"type":"session-meta","id":"nm1","sessionId":"22222222-3333-4444-5555-666666666666","timestamp":1796027000000}`,
		`{"id":"nu1","timestamp":1796027001000,"type":"message","role":"user","content":"帮我重构接口","sessionId":"22222222-3333-4444-5555-666666666666","cwd":"D:\\Work\\NativeApp"}`,
		`{"id":"nt1","timestamp":1796027002000,"type":"ai-title","aiTitle":"重构接口","sessionId":"22222222-3333-4444-5555-666666666666","cwd":"D:\\Work\\NativeApp"}`,
		`{"id":"nr1","timestamp":1796027003000,"type":"message","role":"assistant","content":"Session renamed to: 接口重构定稿","sessionId":"22222222-3333-4444-5555-666666666666","cwd":"D:\\Work\\NativeApp"}`,
		`{"id":"na1","timestamp":1796027005000,"type":"message","role":"assistant","status":"completed","providerData":{"messageId":"nmsg-1","model":"glm-5.4","rawUsage":{"prompt_tokens":5000,"completion_tokens":300,"total_tokens":5300,"prompt_cache_hit_tokens":1000,"prompt_cache_miss_tokens":4000,"prompt_cache_write_tokens":250,"completion_thinking_tokens":80,"credit":0.54}},"sessionId":"22222222-3333-4444-5555-666666666666","cwd":"D:\\Work\\NativeApp"}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(projNative, "22222222-3333-4444-5555-666666666666.jsonl"), []byte(nativeLines), 0o644); err != nil {
		t.Fatalf("write native cb jsonl: %v", err)
	}

	// 4) Empty session-meta-only probe file (must be filtered out)
	emptyLines := strings.Join([]string{
		`{"type":"session-meta","id":"e1","sessionId":"99999999-9999-9999-9999-999999999999","timestamp":1796027767993}`,
		`{"type":"session-meta","id":"e2","sessionId":"99999999-9999-9999-9999-999999999999","timestamp":1796027767995}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(projNative, "99999999-9999-9999-9999-999999999999.jsonl"), []byte(emptyLines), 0o644); err != nil {
		t.Fatalf("write empty probe jsonl: %v", err)
	}

	cachePath := filepath.Join(t.TempDir(), "cb-cache.db")

	// A) Family query `asq codebuddy` returns native + t3-cb + subagent, excludes empty probe
	var out, errBuf bytes.Buffer
	code := Run([]string{"codebuddy", "-RootPath", cbRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("codebuddy exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	rows := indexBySessionID(parseJSONArrayOrObject(t, out.Bytes()))
	if len(rows) != 3 {
		t.Fatalf("expected 3 sessions (empty probe filtered), got %d: %v", len(rows), out.String())
	}

	t3Row := rows["01a22b9a-8607-7774-b1a2-0c34bc656122"]
	assertFieldEqual(t, "cb-t3", "01a22b9a", "Source", "t3.codebuddy", t3Row["Source"])
	assertFieldEqual(t, "cb-t3", "01a22b9a", "Title", "T3 CodeBuddy 会话标题", t3Row["Title"])
	assertFieldEqual(t, "cb-t3", "01a22b9a", "Model", "hy4-flash-free", t3Row["Model"])
	assertFieldEqual(t, "cb-t3", "01a22b9a", "InputTokens", float64(31557), t3Row["InputTokens"])
	assertFieldEqual(t, "cb-t3", "01a22b9a", "OutputTokens", float64(10), t3Row["OutputTokens"])
	assertFieldEqual(t, "cb-t3", "01a22b9a", "CacheReadTokens", float64(1024), t3Row["CacheReadTokens"])
	assertFieldEqual(t, "cb-t3", "01a22b9a", "CacheWriteTokens", float64(0), t3Row["CacheWriteTokens"])
	assertFieldEqual(t, "cb-t3", "01a22b9a", "ReasoningTokens", float64(56), t3Row["ReasoningTokens"])
	assertFieldEqual(t, "cb-t3", "01a22b9a", "Tokens", float64(32647), t3Row["Tokens"])
	assertFieldEqual(t, "cb-t3", "01a22b9a", "Credits", float64(0), t3Row["Credits"])

	subRow := rows["agent-abc12345"]
	assertFieldEqual(t, "cb-sub", "agent-abc12345", "Source", "t3.codebuddy", subRow["Source"])
	assertFieldEqual(t, "cb-sub", "agent-abc12345", "IsSubagent", true, subRow["IsSubagent"])
	assertFieldEqual(t, "cb-sub", "agent-abc12345", "ParentSessionId", "01a22b9a-8607-7774-b1a2-0c34bc656122", subRow["ParentSessionId"])

	natRow := rows["22222222-3333-4444-5555-666666666666"]
	assertFieldEqual(t, "cb-native", "22222222", "Source", "sh.codebuddy", natRow["Source"])
	assertFieldEqual(t, "cb-native", "22222222", "Title", "接口重构定稿", natRow["Title"])
	assertFieldEqual(t, "cb-native", "22222222", "Model", "glm-5.4", natRow["Model"])
	assertFieldEqual(t, "cb-native", "22222222", "Credits", float64(0.54), natRow["Credits"])
	// 4000 + 220 + 1000 + 250 + 80 = 5550
	assertFieldEqual(t, "cb-native", "22222222", "Tokens", float64(5550), natRow["Tokens"])
	if rc, _ := natRow["ResumeCommand"].(string); !strings.Contains(rc, "codebuddy --resume '22222222-3333-4444-5555-666666666666'") {
		t.Errorf("unexpected ResumeCommand: %q", rc)
	}

	// B) Family table view auto-shows Source and Status columns when t3-cdb is present, and respects -HideStatus
	out.Reset()
	code = Run([]string{"codebuddy", "-RootPath", cbRoot, "-Global", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "Source") || !strings.Contains(out.String(), "Status") || !strings.Contains(out.String(), "completed") || !strings.Contains(out.String(), "t3.codebuddy") || !strings.Contains(out.String(), "sh.codebuddy") {
		t.Errorf("expected Source & Status columns with sh.codebuddy & t3.codebuddy in table output (code=%d):\n%s", code, out.String())
	}
	out.Reset()
	code = Run([]string{"codebuddy", "-RootPath", cbRoot, "-Global", "-HideStatus", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || strings.Contains(out.String(), "Status") {
		t.Errorf("expected Status column hidden when -HideStatus is set (code=%d):\n%s", code, out.String())
	}

	// C) `asq t3-cdb` (and legacy alias `t3-cb`) filters strictly to t3-cdb sessions
	for _, selector := range []string{"t3-cdb", "t3-cb"} {
		out.Reset()
		code = Run([]string{selector, "-RootPath", cbRoot, "-Global", "-MainOnly", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("%s exit=%d stderr=%s", selector, code, errBuf.String())
		}
		t3Only := parseJSONArrayOrObject(t, out.Bytes())
		if len(t3Only) != 1 || t3Only[0]["Source"] != "t3.codebuddy" || t3Only[0]["SessionId"] != "01a22b9a-8607-7774-b1a2-0c34bc656122" {
			t.Fatalf("expected 1 main t3.codebuddy session for %s, got: %v", selector, out.String())
		}
	}

	// D) Short-ID detail view (`-s`)
	out.Reset()
	code = Run([]string{"codebuddy", "-RootPath", cbRoot, "-s", "01a22b9a", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "Source:") || !strings.Contains(out.String(), "t3.codebuddy") || !strings.Contains(out.String(), "32,647") {
		t.Errorf("detail -s view unexpected (code=%d):\n%s", code, out.String())
	}

	// E) Confirm `asq cb` short alias is intentionally NOT supported
	if _, err := ParseArgs([]string{"cb", "-g"}, time.Now()); err == nil {
		t.Errorf("expected error for unsupported source alias 'cb', got nil")
	}
}
