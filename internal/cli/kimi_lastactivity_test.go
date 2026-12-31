package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func seedKimiWireFixture(t *testing.T, root, sid string, state map[string]any, wireLines []string) {
	t.Helper()
	sessDir := filepath.Join(root, "sessions", "wd_demo", sid)
	wireDir := filepath.Join(sessDir, "agents", "main")
	if err := os.MkdirAll(wireDir, 0o755); err != nil {
		t.Fatalf("mkdir kimi wire dir: %v", err)
	}
	b, err := json.Marshal(state)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessDir, "state.json"), b, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wireDir, "wire.jsonl"), []byte(strings.Join(wireLines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestKimiLastActivityIgnoresMetaEventsAndSkipsCarryTitles(t *testing.T) {
	base := t.TempDir()
	kimiRoot := filepath.Join(base, "kimi-code")

	const s1 = "session_11111111-1111-4111-8111-111111111111"
	const s2 = "session_22222222-2222-4222-8222-222222222222"
	const s3 = "session_33333333-3333-4333-8333-333333333333"

	const realLastMS int64 = 1797139044104
	const mcpMountMS int64 = 1798684258553 // 2026-12-31 Kettu attach time, must NOT move LastActivity

	carryPrompt := "The saved chat history below provides context for the new user message that follows it.\nThe prior provider session is read-only context; do not resume or modify it."

	// Case 1: polluted state.json title + carry first turn.prompt + real second turn.prompt + trailing mcp/tools/file_history events.
	seedKimiWireFixture(t, kimiRoot, s1, map[string]any{
		"id": s1, "cwd": "D:/Demo/Proj", "title": carryPrompt, "lastPrompt": "发现几处我搞不明白的链路",
		"lastTurnReason": "completed", "updatedAt": realLastMS,
	}, []string{
		`{"type":"turn.prompt","time":1796991494335,"input":[{"type":"text","text":"` + strings.ReplaceAll(carryPrompt, "\n", `\n`) + `"}]}`,
		`{"type":"turn.ended","time":1796991499000,"reason":"completed"}`,
		`{"type":"turn.prompt","time":1796992954595,"prompt":"验收通过  继续"}`,
		`{"type":"context.append_loop_event","time":1796992960000,"event":{"type":"content.part","part":{"type":"text","text":"ok"}}}`,
		`{"type":"prompt.completed","time":` + formatInt64ForTest(realLastMS) + `}`,
		`{"type":"mcp.tools_discovered","time":` + formatInt64ForTest(mcpMountMS) + `,"serverName":"kettu"}`,
		`{"type":"llm.tools_snapshot","time":` + formatInt64ForTest(mcpMountMS+10) + `}`,
		`{"type":"file_history.checkpoint","time":` + formatInt64ForTest(mcpMountMS+20) + `}`,
	})

	// Case 2: only carry-context prompt exists; state title also carry -> fallback to lastPrompt.
	seedKimiWireFixture(t, kimiRoot, s2, map[string]any{
		"id": s2, "cwd": "D:/Demo/Proj2", "title": carryPrompt, "lastPrompt": "这是用户最后一条真实提问",
		"lastTurnReason": "completed", "updatedAt": 1797000000000,
	}, []string{
		`{"type":"turn.prompt","time":1797000000100,"prompt":"` + carryPrompt + `"}`,
		`{"type":"turn.ended","time":1797000001000,"reason":"completed"}`,
	})

	// Case 3: normal custom title preserved; real usage.record after prompt.completed advances LastTimeMS.
	seedKimiWireFixture(t, kimiRoot, s3, map[string]any{
		"id": s3, "cwd": "D:/Demo/Proj3", "title": "正常自定义标题", "lastPrompt": "别的提问",
		"lastTurnReason": "completed", "updatedAt": 1797000000000,
	}, []string{
		`{"type":"turn.prompt","time":1797000000100,"prompt":"正常首轮提问"}`,
		`{"type":"prompt.completed","time":1797000001000}`,
		`{"type":"usage.record","time":1797000001500,"usage":{"inputOther":100,"output":20}}`,
	})

	cachePath := filepath.Join(t.TempDir(), "kimi_cache.db")
	for runIdx := 0; runIdx < 2; runIdx++ {
		var out, errBuf bytes.Buffer
		code := Run([]string{"kimi", "-RootPath", kimiRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
		if code != 0 {
			t.Fatalf("run %d exit=%d stderr=%s", runIdx, code, errBuf.String())
		}
		rows := indexBySessionID(parseJSONArrayOrObject(t, out.Bytes()))
		if len(rows) != 3 {
			t.Fatalf("run %d expected 3 rows, got %d", runIdx, len(rows))
		}

		r1 := rows[s1]
		wantTime1 := time.UnixMilli(realLastMS).Local().Format("2006-01-02 15:04:05")
		if r1["LastActivity"] != wantTime1 {
			t.Fatalf("run %d s1 LastActivity = %v, want %s (mcp.tools_discovered must be ignored)", runIdx, r1["LastActivity"], wantTime1)
		}
		if r1["Title"] != "验收通过 继续" {
			t.Fatalf("run %d s1 Title should be real second user prompt, got %v", runIdx, r1["Title"])
		}
		if r1["NativeTitle"] != r1["Title"] {
			t.Fatalf("run %d s1 NativeTitle should match clean native title, got %v vs %v", runIdx, r1["NativeTitle"], r1["Title"])
		}
		if r1["Turns"].(float64) != 2 {
			t.Fatalf("run %d s1 Turns must still count both prompts = 2, got %v", runIdx, r1["Turns"])
		}

		r2 := rows[s2]
		if r2["Title"] != "这是用户最后一条真实提问" {
			t.Fatalf("run %d s2 Title must fall back to lastPrompt when only carry prompt exists, got %v", runIdx, r2["Title"])
		}
		wantTime2 := time.UnixMilli(1797000001000).Local().Format("2006-01-02 15:04:05")
		if r2["LastActivity"] != wantTime2 {
			t.Fatalf("run %d s2 LastActivity = %v, want %s", runIdx, r2["LastActivity"], wantTime2)
		}

		r3 := rows[s3]
		if r3["Title"] != "正常自定义标题" {
			t.Fatalf("run %d s3 custom state title must be preserved, got %v", runIdx, r3["Title"])
		}
		wantTime3 := time.UnixMilli(1797000001500).Local().Format("2006-01-02 15:04:05")
		if r3["LastActivity"] != wantTime3 {
			t.Fatalf("run %d s3 usage.record must count as activity time: got %v want %s", runIdx, r3["LastActivity"], wantTime3)
		}
	}
}

func formatInt64ForTest(v int64) string { return strconv.FormatInt(v, 10) }
