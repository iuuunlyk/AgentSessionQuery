package cli

import (
	"bytes"
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/workbuddy"
	"github.com/iuuunlyk/AgentSessionQuery/internal/index"
	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
)

func testdataDir(t *testing.T) string {
	t.Helper()
	abs, err := filepath.Abs(filepath.Join("..", "..", "testdata"))
	if err != nil {
		t.Fatalf("resolve testdata: %v", err)
	}
	return abs
}

func parseJSONArrayOrObject(t *testing.T, raw []byte) []map[string]any {
	t.Helper()
	// Strip trailing WARNING lines if captured from PowerShell golden stdout
	var kept [][]byte
	for _, ln := range bytes.Split(raw, []byte("\n")) {
		tr := bytes.TrimSpace(ln)
		if len(tr) == 0 || bytes.HasPrefix(tr, []byte("WARNING:")) {
			continue
		}
		kept = append(kept, tr)
	}
	trimmed := bytes.TrimSpace(bytes.Join(kept, []byte("\n")))
	if len(trimmed) == 0 {
		return nil
	}
	if trimmed[0] == '[' {
		var arr []map[string]any
		if err := json.Unmarshal(trimmed, &arr); err != nil {
			t.Fatalf("unmarshal array: %v\nraw: %s", err, string(trimmed))
		}
		return arr
	}
	var single map[string]any
	if err := json.Unmarshal(trimmed, &single); err != nil {
		t.Fatalf("unmarshal object: %v\nraw: %s", err, string(trimmed))
	}
	return []map[string]any{single}
}

func indexBySessionID(rows []map[string]any) map[string]map[string]any {
	m := make(map[string]map[string]any, len(rows))
	for _, r := range rows {
		if id, ok := r["SessionId"].(string); ok {
			m[id] = r
		}
	}
	return m
}

func assertFieldEqual(t *testing.T, label, sid, field string, want, got any) {
	t.Helper()
	if want == nil && got == nil {
		return
	}
	// Compare numbers safely
	wf, wok := want.(float64)
	gf, gok := got.(float64)
	if wok && gok {
		if math.Abs(wf-gf) > 1e-6 {
			t.Errorf("[%s %s] field %s mismatch: want=%v, got=%v", label, sid, field, want, got)
		}
		return
	}
	if want != got {
		t.Errorf("[%s %s] field %s mismatch: want=%#v, got=%#v", label, sid, field, want, got)
	}
}

func TestGoldenParityCodex(t *testing.T) {
	td := testdataDir(t)
	goldRaw, err := os.ReadFile(filepath.Join(td, "golden", "codex_global.json"))
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	wantRows := parseJSONArrayOrObject(t, goldRaw)

	cachePath := filepath.Join(t.TempDir(), "cache.db")
	var out, errBuf bytes.Buffer
	code := Run([]string{
		"codex",
		"-RootPath", filepath.Join(td, "fixtures", "sample-codex"),
		"-Global",
		"-AsJson",
		"-CachePath", cachePath,
	}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	gotRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(gotRows) != len(wantRows) {
		t.Fatalf("codex count mismatch: want=%d got=%d", len(wantRows), len(gotRows))
	}

	wantMap := indexBySessionID(wantRows)
	gotMap := indexBySessionID(gotRows)
	fields := []string{
		"Lane", "SessionId", "Title", "ThreadName", "WorkspacePath", "Model",
		"Tokens", "InputTokens", "OutputTokens", "CacheReadTokens", "CacheWriteTokens", "ReasoningTokens",
		"ResumeCommand",
	}
	for sid, w := range wantMap {
		g, ok := gotMap[sid]
		if !ok {
			t.Errorf("missing codex session %s", sid)
			continue
		}
		for _, f := range fields {
			assertFieldEqual(t, "codex", sid, f, w[f], g[f])
		}
	}
}

func TestGoldenParityClaude(t *testing.T) {
	td := testdataDir(t)
	goldRaw, err := os.ReadFile(filepath.Join(td, "golden", "claude_global.json"))
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	wantRows := parseJSONArrayOrObject(t, goldRaw)

	cachePath := filepath.Join(t.TempDir(), "cache.db")
	var out, errBuf bytes.Buffer
	code := Run([]string{
		"claude",
		"-RootPath", filepath.Join(td, "fixtures", "sample-claude"),
		"-Global",
		"-AsJson",
		"-CachePath", cachePath,
	}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	gotRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(gotRows) != len(wantRows) {
		t.Fatalf("claude count mismatch: want=%d got=%d", len(wantRows), len(gotRows))
	}

	wantMap := indexBySessionID(wantRows)
	gotMap := indexBySessionID(gotRows)
	fields := []string{
		"SessionId", "Title", "WorkspacePath", "GitBranch", "Mode", "MessageCount",
		"Model", "Tokens", "InputTokens", "OutputTokens", "CacheReadTokens", "CacheWriteTokens", "ReasoningTokens",
		"ResumeCommand",
	}
	for sid, w := range wantMap {
		g, ok := gotMap[sid]
		if !ok {
			t.Errorf("missing claude session %s", sid)
			continue
		}
		for _, f := range fields {
			assertFieldEqual(t, "claude", sid, f, w[f], g[f])
		}
	}
}

func TestGoldenParityWorkBuddy(t *testing.T) {
	td := testdataDir(t)
	goldRaw, err := os.ReadFile(filepath.Join(td, "golden", "workbuddy_global.json"))
	if err != nil {
		t.Fatalf("read golden: %v", err)
	}
	wantRows := parseJSONArrayOrObject(t, goldRaw)

	cachePath := filepath.Join(t.TempDir(), "cache.db")
	var out, errBuf bytes.Buffer
	code := Run([]string{
		"workbuddy",
		"-DbPath", filepath.Join(td, "fixtures", "sample-workbuddy", "workbuddy.db"),
		"-Global",
		"-Limit", "10000",
		"-AsJson",
		"-CachePath", cachePath,
	}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s stdout=%s", code, errBuf.String(), out.String())
	}
	gotRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(gotRows) != len(wantRows) {
		t.Fatalf("workbuddy count mismatch: want=%d got=%d", len(wantRows), len(gotRows))
	}

	wantMap := indexBySessionID(wantRows)
	gotMap := indexBySessionID(gotRows)
	fields := []string{
		"SessionId", "Type", "Title", "WorkspacePath", "Model",
		"Tokens", "TokenSource", "InputTokens", "OutputTokens", "CacheReadTokens", "CacheWriteTokens", "ReasoningTokens",
		"Credits", "ActualCredits", "Requests", "Turns",
		"Mode", "SourceMode", "PermissionMode", "Status",
	}
	for sid, w := range wantMap {
		g, ok := gotMap[sid]
		if !ok {
			t.Errorf("missing workbuddy session %s", sid)
			continue
		}
		for _, f := range fields {
			wv := w[f]
			if ws, ok := wv.(string); ok && strings.Contains(ws, "<TESTDATA>") {
				wv = strings.ReplaceAll(ws, "<TESTDATA>", td)
			}
			assertFieldEqual(t, "workbuddy", sid, f, wv, g[f])
		}
	}
}

func TestWorkBuddyIncrementalCacheHit(t *testing.T) {
	td := testdataDir(t)
	cachePath := filepath.Join(t.TempDir(), "inc.db")
	store, err := index.Open(cachePath)
	if err != nil {
		t.Fatalf("open cache: %v", err)
	}
	defer store.Close()

	adp := workbuddy.New()
	opts := adapter.CollectOptions{
		DbPath: filepath.Join(td, "fixtures", "sample-workbuddy", "workbuddy.db"),
		Cache:  store,
	}

	r1, err := adp.Collect(opts)
	if err != nil {
		t.Fatalf("first collect: %v", err)
	}
	if r1.CacheUpdated == 0 || r1.CacheHits != 0 {
		t.Fatalf("first collect expected misses>0 hits=0, got updated=%d hits=%d", r1.CacheUpdated, r1.CacheHits)
	}

	r2, err := adp.Collect(opts)
	if err != nil {
		t.Fatalf("second collect: %v", err)
	}
	if r2.CacheUpdated != 0 || r2.CacheHits != r1.CacheUpdated {
		t.Fatalf("second collect expected 100%% cache hit (%d), got updated=%d hits=%d", r1.CacheUpdated, r2.CacheUpdated, r2.CacheHits)
	}
	if len(r1.Sessions) != len(r2.Sessions) {
		t.Fatalf("session count changed across cache hit: %d vs %d", len(r1.Sessions), len(r2.Sessions))
	}
}

func TestFriendlyChineseArgErrors(t *testing.T) {
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.Local)
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"missing value", []string{"workbuddy", "-n"}, "-n 后面需要一个值"},
		{"duplicate param", []string{"workbuddy", "-Credits", "-credit"}, "同一个参数"},
		{"typo suggestion", []string{"workbuddy", "-tokn"}, "最接近的是 -Tokens"},
		{"non-numeric limit", []string{"codex", "-g", "-c", "审查"}, "-g、-c 参数错误：只接受数字条数"},
		{"invalid type", []string{"workbuddy", "-Type", "未知"}, "只能填：任务 / 空间"},
		{"invalid within days", []string{"codex", "-d", "0"}, "天数需为不小于 1 的整数"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseArgs(tc.args, now)
			if err == nil {
				t.Fatalf("expected error containing %q, got nil", tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error=%q does not contain %q", err.Error(), tc.want)
			}
		})
	}
}

func TestDisplayWidthAndEmojiKeycap(t *testing.T) {
	if w := TextDisplayWidth("abc"); w != 3 {
		t.Errorf("ascii width want 3 got %d", w)
	}
	if w := TextDisplayWidth("中文"); w != 4 {
		t.Errorf("cjk width want 4 got %d", w)
	}
	if w := TextDisplayWidth("①②"); w != 2 {
		t.Errorf("ambiguous circled digits width want 2 got %d", w)
	}
	if w := TextDisplayWidth("1\uFE0F\u20E3"); w != 2 {
		t.Errorf("emoji keycap width want 2 got %d", w)
	}
	// Verify FormatCell pads keycap to exact display width (no drift vs plain ASCII)
	kCell := FormatCell("1\uFE0F\u20E3A", 6, "end", false)
	pCell := FormatCell("AAA", 6, "end", false)
	if TextDisplayWidth(kCell) != 6 || TextDisplayWidth(pCell) != 6 {
		t.Errorf("formatted cell width mismatch: keycap=%d plain=%d", TextDisplayWidth(kCell), TextDisplayWidth(pCell))
	}
}

func TestWorkBuddyTableAndShortIDLookup(t *testing.T) {
	td := testdataDir(t)
	db := filepath.Join(td, "fixtures", "sample-workbuddy", "workbuddy.db")
	cachePath := filepath.Join(t.TempDir(), "table.db")

	var out, errBuf bytes.Buffer
	code := Run([]string{"workbuddy", "-DbPath", db, "-Global", "-n", "5", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("exit=%d stderr=%s", code, errBuf.String())
	}
	view := out.String()
	if !strings.Contains(view, "Status") || !strings.Contains(view, "本次查询耗时") || !strings.Contains(view, ">>>>>>>> 共 ") {
		t.Errorf("unexpected default workbuddy view:\n%s", view)
	}
	// Tokens column should be hidden by default (only warning line has word Tokens)
	tableLines := []string{}
	for _, ln := range strings.Split(view, "\n") {
		if !strings.HasPrefix(ln, "WARNING:") {
			tableLines = append(tableLines, ln)
		}
	}
	if strings.Contains(strings.Join(tableLines, "\n"), "Tokens") {
		t.Errorf("Tokens header should be hidden by default")
	}

	// Short ID lookup via -s (both 8-char prefix and ag-xxxxxx subagent)
	out.Reset()
	code = Run([]string{"workbuddy", "-DbPath", db, "-s", "11111111", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "Alpha 任务（改名）") || !strings.Contains(out.String(), "Credits:") {
		t.Errorf("short-id -s lookup failed (code=%d):\n%s", code, out.String())
	}
}

func TestOptionalColumnsAcrossAllSources(t *testing.T) {
	// Verify buildColumns honors -Turns / -Requests / -HideStatus / -ActualCredits across all sources
	sampleSess := []model.Session{
		{
			Source:        model.SourceT3Agy,
			SessionID:     "11111111-2222-3333-4444-555555555555",
			Title:         "demo",
			Model:         "gemini-4-neon",
			Status:        "running",
			Turns:         5,
			Requests:      12,
			WorkspacePath: `D:\Work\Demo`,
		},
	}

	headersOf := func(opts *Options) string {
		cols := buildColumns(opts, sampleSess)
		names := make([]string, len(cols))
		for i, c := range cols {
			names[i] = c.header
		}
		return strings.Join(names, ",")
	}

	allSources := []string{
		model.SourceT3, model.SourceOrca, model.SourceAll,
		model.SourceCodex, model.SourceT3Codex, model.SourceOrcaCodex,
		model.SourceClaude, model.SourceT3Claude, model.SourceOrcaClaude,
		model.SourceWorkBuddy,
		model.SourceCodeBuddy, model.SourceT3CB, model.SourceOrcaCB,
		model.SourceAgy, model.SourceAntigravity, model.SourceT3Agy, model.SourceOrcaAgy,
		model.SourceKimi, model.SourceKimiDesktop, model.SourceT3Kimi, model.SourceOrcaKimi,
		model.SourceGemini,
	}
	for _, src := range allSources {
		h := headersOf(&Options{Source: src, Turns: true, Requests: true})
		if !strings.Contains(h, "Turns") || !strings.Contains(h, "Requests") {
			t.Errorf("source=%s with -Turns -Requests missing columns: got [%s]", src, h)
		}
		if hDef := headersOf(&Options{Source: src}); !strings.Contains(hDef, "Status") {
			t.Errorf("source=%s should show Status column by default, got [%s]", src, hDef)
		}
		if hHide := headersOf(&Options{Source: src, HideStatus: true}); strings.Contains(hHide, "Status") {
			t.Errorf("source=%s with -HideStatus should hide Status column, got [%s]", src, hHide)
		}
	}
	for _, src := range []string{model.SourceClaude, model.SourceT3Claude, model.SourceOrcaClaude} {
		var timeWidth int
		for _, c := range buildColumns(&Options{Source: src}, sampleSess) {
			if c.header == "LastActivity" {
				timeWidth = c.fixedWidth
				break
			}
		}
		if timeWidth != 19 {
			t.Errorf("source=%s LastActivity fixedWidth want 19 (second precision), got %d", src, timeWidth)
		}
	}
	// CodeBuddy supports -ActualCredits
	if h := headersOf(&Options{Source: model.SourceCodeBuddy, ActualCredits: true}); !strings.Contains(h, "ACredits") {
		t.Errorf("codebuddy with -ActualCredits should include ACredits column, got [%s]", h)
	}

	// Verify Codex and Claude adapters populate real Requests/Turns and display columns end-to-end
	td := testdataDir(t)
	cachePath := filepath.Join(t.TempDir(), "turnreq.db")
	var out, errBuf bytes.Buffer

	code := Run([]string{"codex", "-RootPath", filepath.Join(td, "fixtures", "sample-codex"), "-Global", "-Turns", "-Requests", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "Turns") || !strings.Contains(out.String(), "Requests") {
		t.Errorf("codex -Turns -Requests failed (code=%d):\n%s\nstderr:%s", code, out.String(), errBuf.String())
	}

	out.Reset()
	code = Run([]string{"claude", "-RootPath", filepath.Join(td, "fixtures", "sample-claude"), "-Global", "-Turns", "-Requests", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "Turns") || !strings.Contains(out.String(), "Requests") {
		t.Errorf("claude -Turns -Requests failed (code=%d):\n%s\nstderr:%s", code, out.String(), errBuf.String())
	}
}

func TestTokenFallbackWarningScopeAndWording(t *testing.T) {
	td := testdataDir(t)
	db := filepath.Join(td, "fixtures", "sample-workbuddy", "workbuddy.db")
	cachePath := filepath.Join(t.TempDir(), "warn.db")

	var out, errBuf bytes.Buffer

	// 1) Exact transcript session (-s 11111111) must NOT trigger fallback warning
	code := Run([]string{"workbuddy", "-DbPath", db, "-s", "11111111", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || strings.Contains(out.String(), "WARNING:") {
		t.Errorf("exact transcript -s lookup should not emit WARNING (code=%d):\n%s", code, out.String())
	}

	// 2) Fallback session (-s 33333333) MUST emit scoped WorkBuddy warning
	out.Reset()
	code = Run([]string{"workbuddy", "-DbPath", db, "-s", "33333333", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "当前结果中部分 WorkBuddy 会话未找到 transcript") {
		t.Errorf("fallback -s lookup should emit scoped WorkBuddy WARNING (code=%d):\n%s", code, out.String())
	}

	// 3) Default workbuddy list without -Tokens does NOT emit token warning even when 33333333 is in list
	out.Reset()
	code = Run([]string{"workbuddy", "-DbPath", db, "-Global", "-n", "20", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || strings.Contains(out.String(), "WARNING:") {
		t.Errorf("default workbuddy table without -Tokens should not emit WARNING (code=%d):\n%s", code, out.String())
	}

	// 4) Workbuddy list WITH -Tokens and containing 33333333 MUST emit scoped warning
	out.Reset()
	code = Run([]string{"workbuddy", "-DbPath", db, "-Global", "-n", "20", "-Tokens", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || !strings.Contains(out.String(), "当前结果中部分 WorkBuddy 会话未找到 transcript") {
		t.Errorf("workbuddy -Tokens table with fallback session should emit WARNING (code=%d):\n%s", code, out.String())
	}

	// 5) Workbuddy -Tokens top 5 (none of top 5 is used_fallback) must NOT emit warning
	out.Reset()
	code = Run([]string{"workbuddy", "-DbPath", db, "-Global", "-n", "5", "-Tokens", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 || strings.Contains(out.String(), "WARNING:") {
		t.Errorf("top-5 all-transcript table should not emit WARNING (code=%d):\n%s", code, out.String())
	}
}
