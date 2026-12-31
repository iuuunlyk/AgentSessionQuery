package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/iuuunlyk/AgentSessionQuery/internal/index"
	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
)

func TestSubagentShortIDAndMainOnlySessionLookup(t *testing.T) {
	const mainID = "01a2c9ce-aacd-7ce3-9871-eae0c13c1552"
	const subUUID = "01a2c9ce-fe2a-77b6-bd71-df87e203a7b3"
	mainS := model.Session{
		Source: model.SourceKettuCB, SessionID: mainID, Title: "主会话", IsSubagent: false,
		WorkspacePath: `D:\Demo\Proj`, Tokens: model.TokenBreakdown{Total: 1000},
	}
	subS := model.Session{
		Source: model.SourceKettuCB, SessionID: subUUID, Title: "子智能体", IsSubagent: true, ParentSessionID: mainID,
		WorkspacePath:  `c:\Users\demo`,
		TranscriptPath: `C:\Demo\.codebuddy\projects\p\01a2c9ce-aacd-7ce3-9871-eae0c13c1552\subagents\agent-c97b2f95-f242-462b-a59e-dca7e27d9f68.jsonl`,
		Tokens:         model.TokenBreakdown{Total: 200},
	}
	all := []model.Session{subS, mainS}

	if gotShort := model.FormatListSessionID(subS.SessionID, false); gotShort != "01a2c9ce" {
		t.Fatalf("FormatListSessionID(UUID sub) = %q, want first 8 prefix 01a2c9ce", gotShort)
	}
	if got := model.FormatListSessionID(subS.SessionID, true); got != subUUID {
		t.Fatalf("FormatListSessionID(sub, full) = %q, want %s", got, subUUID)
	}
	if got := model.FormatListSessionID(mainS.SessionID, false); got != "01a2c9ce" {
		t.Fatalf("FormatListSessionID(main) = %q, want 01a2c9ce", got)
	}
	// agent- prefixed subagents keep legacy ag- short ID rule unchanged.
	legacySub := model.Session{SessionID: "agent-abc12345-99", IsSubagent: true}
	if got := model.FormatListSessionID(legacySub.SessionID, false); got != model.FormatListSessionID(legacySub.SessionID, false) || got != "ag-abc123" {
		t.Fatalf("legacy agent- short ID mismatch: %q", got)
	}

	// -s substring match without MainOnly still returns both (existing behavior).
	rAll := index.FilterAndSort(all, model.QuerySpec{SessionID: "01a2c9ce", MainOnly: false}, 0)
	if len(rAll.Sessions) != 2 {
		t.Fatalf("-s without MainOnly expected 2 rows, got %d", len(rAll.Sessions))
	}
	// -s with MainOnly returns only main session.
	rMain := index.FilterAndSort(all, model.QuerySpec{SessionID: "01a2c9ce", MainOnly: true}, 0)
	if len(rMain.Sessions) != 1 || rMain.Sessions[0].SessionID != mainID {
		t.Fatalf("-s with MainOnly expected only main %s, got %+v", mainID, rMain.Sessions)
	}
	// Exact -s of subagent's full ID with MainOnly returns empty (not subagent leakage).
	rExactSubMainOnly := index.FilterAndSort(all, model.QuerySpec{SessionID: subUUID, MainOnly: true}, 0)
	if len(rExactSubMainOnly.Sessions) != 0 {
		t.Fatalf("-s exact subagent ID with MainOnly must be empty, got %d", len(rExactSubMainOnly.Sessions))
	}
	// Copying legacy ag- short ID from agent- subagents into -s resolves via step 3 (legacy rule).
	rByAg := index.FilterAndSort([]model.Session{legacySub}, model.QuerySpec{SessionID: "ag-abc123"}, 0)
	if len(rByAg.Sessions) != 1 || rByAg.Sessions[0].SessionID != legacySub.SessionID {
		t.Fatalf("-s ag-abc123 lookup failed: %+v", rByAg.Sessions)
	}

	// Table header reflects ShortId vs FullSessionId mode.
	var buf bytes.Buffer
	RenderTable(&buf, &Options{Source: model.SourceAll, Global: true}, all, "全局", false)
	out := buf.String()
	if !strings.Contains(out, "ShortId") || strings.Contains(out, "FullSessionId") {
		t.Fatalf("short-mode RenderTable must show ShortId header, got:\n%s", out)
	}
	buf.Reset()
	RenderTable(&buf, &Options{Source: model.SourceAll, Global: true, FullSessionID: true}, all, "全局", false)
	fullOut := buf.String()
	if !strings.Contains(fullOut, "FullSessionId") || !strings.Contains(fullOut, subUUID) || !strings.Contains(fullOut, mainID) {
		t.Fatalf("full-mode RenderTable must show FullSessionId header and full IDs, got:\n%s", fullOut)
	}
}
