package cli

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/codebuddy"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/kettumeta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/orcameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/index"
	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
	_ "modernc.org/sqlite"
)

func writeKettuStateFixture(t *testing.T, base string, sessionsJSON, runningJSON string) string {
	t.Helper()
	stateDir := filepath.Join(base, "Kettu", "state")
	if err := os.MkdirAll(stateDir, 0o755); err != nil {
		t.Fatalf("mkdir kettu state: %v", err)
	}
	if err := os.WriteFile(filepath.Join(stateDir, "sessions.json"), []byte(sessionsJSON), 0o644); err != nil {
		t.Fatalf("write sessions.json: %v", err)
	}
	if runningJSON != "" {
		if err := os.WriteFile(filepath.Join(stateDir, "running-sessions.json"), []byte(runningJSON), 0o644); err != nil {
			t.Fatalf("write running-sessions.json: %v", err)
		}
	}
	return stateDir
}

func TestKettuMetaNormalizationIsolationAndUnmaterializedReplicas(t *testing.T) {
	base := t.TempDir()
	sessionsJSON := `{"version":1,"sessions":[
		{"id":"11111111-1111-4111-8111-111111111111","agentId":"codebuddy","acpSessionId":"CB-AAA-1","projectPath":"D:\\Demo\\KettuProj","title":"默认标题","customTitle":"Kettu 界面标题","createdAt":1000,"updatedAt":2000,"importInfo":{"tier":"replica","sourceSessionId":"src-old-1"}},
		{"id":"22222222-2222-4222-8222-222222222222","agentId":"kimi","acpSessionId":"session_kk-native-1","projectPath":"D:\\Demo\\KimiProj","title":"Kimi 会话","createdAt":1000,"updatedAt":1500,"earlier":[{"agentId":"antigravity","acpSessionId":"AGY-prev-1"},{"agentId":"kimi","acpSessionId":""}]},
		{"id":"33333333-3333-4333-8333-333333333333","agentId":"codebuddy","acpSessionId":"","projectPath":"D:\\Demo\\Draft","title":"未激活副本","importInfo":{"tier":"replica","sourceSessionId":"src-native-only"}}
	]}`
	runningJSON := `{"version":1,"sessions":[{"sessionId":"11111111-1111-4111-8111-111111111111","startedAt":2100}]}`
	stateDir := writeKettuStateFixture(t, base, sessionsJSON, runningJSON)
	_ = stateDir

	// Set real-machine style env vars to prove RootPath isolation ignores them.
	t.Setenv("KETTU_STATE_DIR", stateDir)
	t.Setenv("APPDATA", filepath.Join(base, "fake-appdata"))

	otherTmp := t.TempDir()
	isolatedIdx := kettumeta.Load(false, otherTmp)
	if !isolatedIdx.IsEmpty() {
		t.Fatalf("Load(false, unrelatedHint) must stay isolated from env/real Kettu dirs")
	}

	idx := kettumeta.Load(false, filepath.Join(base, "some-engine-root"))
	if idx.IsEmpty() {
		t.Fatalf("expected kettumeta index to find <base>/Kettu/state from ancestor hint")
	}

	info, ok := idx.Lookup("codebuddy", "cb-aaa-1")
	if !ok {
		t.Fatalf("case-insensitive Lookup failed")
	}
	if info.Title != "Kettu 界面标题" || info.Workdir != `D:\Demo\KettuProj` || info.Status != "running" || !info.Adopted || !info.IsCurrentSegment {
		t.Fatalf("unexpected main SessionInfo: %+v", info)
	}

	// Kimi session_ prefix normalization works both ways.
	if k1, ok1 := idx.Lookup("kimi", "session_kk-native-1"); !ok1 || k1.KettuSessionID != "22222222-2222-4222-8222-222222222222" {
		t.Fatalf("kimi session_ lookup failed: %+v ok=%v", k1, ok1)
	}
	if k2, ok2 := idx.Lookup("kimi", "kk-native-1"); !ok2 || k2.KettuSessionID != "22222222-2222-4222-8222-222222222222" {
		t.Fatalf("kimi bare uuid lookup failed: %+v", k2)
	}

	// Non-empty earlier native segment indexed to same Kettu logical ID, marked not current.
	if ear, ok := idx.Lookup("antigravity", "agy-prev-1"); !ok || ear.KettuSessionID != "22222222-2222-4222-8222-222222222222" || ear.IsCurrentSegment {
		t.Fatalf("earlier segment lookup mismatch: %+v ok=%v", ear, ok)
	}
	// Earlier entry with empty acpSessionId and unmaterialized replica are not indexed.
	if _, ok := idx.Lookup("antigravity", "src-old-1"); ok {
		t.Fatalf("must never index importInfo.sourceSessionId as a native segment")
	}
	if _, ok := idx.Lookup("codebuddy", "src-native-only"); ok {
		t.Fatalf("unmaterialized replica sourceSessionId must not create attribution")
	}
}

func TestKettuMultiHostArbitrationAndCodeBuddyEndToEnd(t *testing.T) {
	base := t.TempDir()
	const kettuID = "aaaaaaaa-1111-4111-8111-111111111111"
	const cbSID = "bbbbbbbb-2222-4222-8222-222222222222"
	const nativeOnlySID = "cccccccc-3333-4333-8333-333333333333"
	const orcaID = "dddddddd-4444-4444-8444-444444444444"

	// Seed Orca DB referencing cbSID (so Kettu running session competes with Orca and must retain OrcaSessionID).
	orcaDB := filepath.Join(base, "orca", "agent-session-domain.db")
	if err := os.MkdirAll(filepath.Dir(orcaDB), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(orcaDB))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE agent_session_records (session_id TEXT PRIMARY KEY, record_json TEXT NOT NULL)`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	rec := `{"sessionId":"` + orcaID + `","provider":"codebuddy","conversationName":"Orca 测试标题","createdAt":1797000000000,"updatedAt":1797000001000,"providerHandleChain":[{"linkId":"cb-link-1","origin":"created","observedAt":1797000000000,"handle":{"transport":"acp","agent":"codebuddy","nativeId":"` + cbSID + `"}}]}`
	if _, err := db.Exec(`INSERT INTO agent_session_records (session_id, record_json) VALUES (?, ?)`, orcaID, rec); err != nil {
		db.Close()
		t.Fatal(err)
	}
	_ = db.Close()

	sessionsJSON := `{"version":1,"sessions":[
		{"id":"` + kettuID + `","agentId":"codebuddy","acpSessionId":"` + cbSID + `","projectPath":"D:\\Demo\\KettuWorkspace","title":"Kettu 整链标题","updatedAt":1799000000000,"importInfo":{"tier":"replica","sourceSessionId":"` + nativeOnlySID + `"}},
		{"id":"eeeeeeee-5555-4555-8555-555555555555","agentId":"antigravity","acpSessionId":"","title":"尚未发消息的空壳副本","importInfo":{"tier":"replica","sourceSessionId":"` + nativeOnlySID + `"}}
	]}`
	runningJSON := `{"version":1,"sessions":[{"sessionId":"` + kettuID + `","startedAt":1799000000000}]}`
	writeKettuStateFixture(t, base, sessionsJSON, runningJSON)

	cbRoot := filepath.Join(base, "codebuddy-root")
	projDir := filepath.Join(cbRoot, "projects", "native-cwd")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	mkTranscript := func(sid string) string {
		return strings.Join([]string{
			`{"type":"session-meta","id":"m-` + sid + `","sessionId":"` + sid + `","timestamp":1796000000000}`,
			`{"id":"u1","timestamp":1796000001000,"type":"message","role":"user","content":"测试用户输入","sessionId":"` + sid + `","cwd":"D:\\NativeCwd"}`,
			`{"id":"a1","timestamp":1796000002000,"type":"message","role":"assistant","status":"completed","providerData":{"messageId":"m-` + sid + `-a","model":"demo-model","rawUsage":{"prompt_tokens":1000,"completion_tokens":50,"total_tokens":1050}},"sessionId":"` + sid + `","cwd":"D:\\NativeCwd"}`,
		}, "\n")
	}
	if err := os.WriteFile(filepath.Join(projDir, cbSID+".jsonl"), []byte(mkTranscript(cbSID)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projDir, nativeOnlySID+".jsonl"), []byte(mkTranscript(nativeOnlySID)), 0o644); err != nil {
		t.Fatal(err)
	}

	// Direct hostmeta resolution check: Kettu running wins, OrcaSessionID preserved.
	kettuIdx := kettumeta.Load(false, cbRoot)
	orcaIdx := orcameta.Load(false, cbRoot)
	hm := adapter.ResolveHostedMeta(
		"codebuddy", cbSID, "", false,
		model.SourceCodeBuddy, model.SourceT3CB, model.SourceOrcaCB, "",
		nil, orcaIdx, nil,
		model.SourceKettuCB, kettuIdx,
	)
	if hm.Source != model.SourceKettuCB || hm.HostName != model.HostKettu || hm.Status != "running" {
		t.Fatalf("expected running Kettu to win: %+v", hm)
	}
	if hm.KettuSessionID != kettuID || !hm.KettuActive || hm.Title != "Kettu 整链标题" {
		t.Fatalf("Kettu metadata mismatch: %+v", hm)
	}
	if hm.OrcaSessionID != orcaID {
		t.Fatalf("OrcaSessionID must be preserved when Kettu wins: got %q want %q", hm.OrcaSessionID, orcaID)
	}

	res, err := codebuddy.New().Collect(adapter.CollectOptions{RootPath: cbRoot})
	if err != nil {
		t.Fatalf("codebuddy Collect error: %v", err)
	}
	var byID = make(map[string]model.Session)
	for _, s := range res.Sessions {
		byID[s.SessionID] = s
	}
	mainS, ok := byID[cbSID]
	if !ok {
		t.Fatalf("main cb session missing from collected results")
	}
	if mainS.Source != model.SourceKettuCB || model.SessionHost(mainS) != model.HostKettu {
		t.Fatalf("main Source mismatch: got %q", mainS.Source)
	}
	if model.SessionEngine(mainS) != model.EngineCodeBuddy {
		t.Fatalf("derived Engine mismatch: %+v", mainS)
	}
	if mainS.OrcaSessionID != orcaID {
		t.Fatalf("adapter must preserve OrcaSessionID when Kettu wins: got %q want %q", mainS.OrcaSessionID, orcaID)
	}
	if mainS.Title != "Kettu 整链标题" || mainS.Status != "running" {
		t.Fatalf("Kettu title/status override failed: Title=%q Status=%q", mainS.Title, mainS.Status)
	}
	if !strings.EqualFold(model.NormalizeWindowsPath(mainS.WorkspacePath), `D:\Demo\KettuWorkspace`) {
		t.Fatalf("Kettu projectPath must override display WorkspacePath, got %q", mainS.WorkspacePath)
	}
	if !strings.Contains(mainS.ResumeCommand, "NativeCwd") || !strings.Contains(mainS.ResumeCommand, cbSID) {
		t.Fatalf("ResumeCommand must keep native cwd for --resume, got %q", mainS.ResumeCommand)
	}
	if mainS.KettuSessionID != kettuID || !strings.Contains(mainS.AdoptedFrom, "kettu") {
		t.Fatalf("KettuSessionID or AdoptedFrom missing: %+v", mainS)
	}

	// Unmaterialized replica referencing nativeOnlySID via sourceSessionId must NOT tag nativeOnlySID.
	if s2, ok := byID[nativeOnlySID]; !ok || s2.Source != model.SourceCodeBuddy || s2.KettuSessionID != "" {
		t.Fatalf("native session referenced only by replica sourceSessionId must remain sh.codebuddy: %+v", s2)
	}

	// -q matches KettuSessionID prefix.
	qres := index.FilterAndSort([]model.Session{mainS}, model.QuerySpec{Query: kettuID[:8], Global: true, Engines: []string{model.EngineCodeBuddy}, Hosts: []string{model.HostKettu}}, 20)
	if len(qres.Sessions) != 1 {
		t.Fatalf("-q by KettuSessionID prefix failed, got %d", len(qres.Sessions))
	}
}

func TestKettuChainRenderJSONColorAndParseArgs(t *testing.T) {
	t1 := time.Date(2026, 12, 31, 10, 0, 0, 0, time.Local)
	t2 := t1.Add(5 * time.Minute)
	kid := "99999999-8888-4777-8666-555555555555"
	segs := []model.Session{
		{
			Source: model.SourceKettuCB, SessionID: "cb-seg-1", Title: "Kettu 链标题", KettuTitle: "Kettu 链标题",
			WorkspacePath: `D:\Demo\Proj`, KettuSessionID: kid, KettuActive: true, LastActivity: t2,
			Model: "demo-cb", Status: "running", Tokens: model.TokenBreakdown{Total: 200, Input: 150, Output: 50}, Requests: 2, Turns: 1,
		},
		{
			Source: model.SourceOrcaAgy, SessionID: "agy-seg-0", Title: "旧 AGY 段", KettuTitle: "Kettu 链标题",
			WorkspacePath: `D:\Demo\Proj`, KettuSessionID: kid, KettuActive: false, LastActivity: t1,
			Model: "demo-agy", Status: "completed", Tokens: model.TokenBreakdown{Total: 300, Input: 250, Output: 50}, Requests: 3, Turns: 2,
			OrcaSessionID: "orca-chain-1",
		},
	}
	// Also test preservation of KettuSessionID via FilterAndSort when Source filter targets orca.agy (chain bypass scenario handled by BuildKettuChains).
	chains := BuildKettuChains(segs, kid[:8])
	if len(chains) != 1 || len(chains[0].Segments) != 2 || chains[0].CurrentEngine != model.EngineCodeBuddy || chains[0].TotalTokens.Total != 500 {
		t.Fatalf("BuildKettuChains unexpected result: %+v", chains)
	}

	var buf bytes.Buffer
	RenderKettuChains(&buf, chains, false)
	out := buf.String()
	for _, want := range []string{"Kettu 逻辑会话全链路汇总", kid, "切换：agy -> codebuddy", "[当前]", "500"} {
		if !strings.Contains(out, want) {
			t.Fatalf("rendered Kettu chain missing %q:\n%s", want, out)
		}
	}

	buf.Reset()
	if err := RenderKettuChainsJSON(&buf, chains); err != nil {
		t.Fatalf("RenderKettuChainsJSON error: %v", err)
	}
	var parsed []map[string]any
	if err := json.Unmarshal(buf.Bytes(), &parsed); err != nil {
		t.Fatalf("unmarshal kettu chain JSON: %v", err)
	}
	if parsed[0]["KettuSessionId"] != kid || parsed[0]["SegmentCount"].(float64) != 2 || parsed[0]["EngineSwitchCount"].(float64) != 1 {
		t.Fatalf("unexpected kettu chain JSON: %v", parsed[0])
	}

	// Standard list JSON includes KettuSessionId for concrete source and all.
	for _, src := range []string{model.SourceKettuCB, model.SourceAll} {
		buf.Reset()
		if err := RenderJSON(&buf, src, []model.Session{segs[0]}); err != nil {
			t.Fatalf("RenderJSON(%s) error: %v", src, err)
		}
		var rows []map[string]any
		if err := json.Unmarshal(buf.Bytes(), &rows); err != nil {
			t.Fatalf("unmarshal rows: %v", err)
		}
		if rows[0]["KettuSessionId"] != kid || rows[0]["Host"] != model.HostKettu || rows[0]["Engine"] != model.EngineCodeBuddy {
			t.Fatalf("RenderJSON(%s) Kettu fields mismatch: %v", src, rows[0])
		}
	}

	// Source color: kettu.* uses workbench bright blue.
	st := styler{on: true}
	if got := st.source("kettu.codebuddy"); !strings.Contains(got, ansiBrightBlue) {
		t.Fatalf("kettu.codebuddy color = %q, want bright blue", got)
	}

	now := time.Now()
	parseCases := map[string]struct {
		src   string
		engs  []string
		hosts []string
	}{
		"kettu":             {"kettu", []string{"codex", "claude", "codebuddy", "agy", "kimi"}, []string{model.HostKettu}},
		"kt":                {"kettu", []string{"codex", "claude", "codebuddy", "agy", "kimi"}, []string{model.HostKettu}},
		"kettu.codebuddy":   {"kettu.codebuddy", []string{"codebuddy"}, []string{"kettu"}},
		"kettu/codebuddy":   {"kettu.codebuddy", []string{"codebuddy"}, []string{"kettu"}},
		"kt-cb":             {"kettu.codebuddy", []string{"codebuddy"}, []string{"kettu"}},
		"kettu/antigravity": {"kettu.agy", []string{"agy"}, []string{"kettu"}},
		"kettu-kimi":        {"kettu.kimi", []string{"kimi"}, []string{"kettu"}},
	}
	for input, want := range parseCases {
		opts, err := ParseArgs([]string{input, "-g"}, now)
		if err != nil {
			t.Fatalf("ParseArgs(%q) error: %v", input, err)
		}
		if opts.Source != want.src || !reflect.DeepEqual(opts.Engines, want.engs) || !reflect.DeepEqual(opts.Hosts, want.hosts) {
			t.Fatalf("ParseArgs(%q) got src=%s engs=%v hosts=%v, want %+v", input, opts.Source, opts.Engines, opts.Hosts, want)
		}
	}
	// -host kt alias + -ai intersection
	opts, err := ParseArgs([]string{"-host", "kt", "-ai", "codebuddy", "-g"}, now)
	if err != nil || !reflect.DeepEqual(opts.Engines, []string{"codebuddy"}) || !reflect.DeepEqual(opts.Hosts, []string{"kettu"}) {
		t.Fatalf("-host kt -ai codebuddy failed: %+v err=%v", opts, err)
	}
	// codebuddy -host kettu intersection
	if opts, err := ParseArgs([]string{"codebuddy", "-host", "kettu", "-g"}, now); err != nil || !reflect.DeepEqual(opts.Engines, []string{"codebuddy"}) || !reflect.DeepEqual(opts.Hosts, []string{"kettu"}) {
		t.Fatalf("codebuddy -host kettu failed: %+v err=%v", opts, err)
	}
	for _, badArgs := range [][]string{
		{"kettu", "-host", "sh"},
		{"kettu", "-ai", "gemini"},
		{"kettu", "-ai", "workbuddy"},
	} {
		if _, err := ParseArgs(badArgs, now); err == nil {
			t.Fatalf("expected conflict error for %v", badArgs)
		}
	}
}

func TestKettuNativeImportAttributionScope(t *testing.T) {
	base := t.TempDir()
	sessionsJSON := `{"version":1,"sessions":[
		{"id":"11111111-0000-4000-8000-000000000001","agentId":"kimi","acpSessionId":"session_imp-passive","imported":true,"importInfo":{"tier":"native"},"projectPath":"D:\\P1","title":"仅导入未聊","updatedAt":1797000000000,"userTurnAt":0},
		{"id":"11111111-0000-4000-8000-000000000002","agentId":"kimi","acpSessionId":"session_imp-talked","imported":true,"importInfo":{"tier":"native"},"projectPath":"D:\\P2","title":"导入后在Kettu聊过","userTurnAt":1797010000000,"updatedAt":1797010000000},
		{"id":"11111111-0000-4000-8000-000000000003","agentId":"antigravity","acpSessionId":"imp-running-ag","imported":true,"importInfo":{"tier":"native"},"projectPath":"D:\\P3","title":"正在Kettu运行","userTurnAt":0,"updatedAt":1797020000000},
		{"id":"11111111-0000-4000-8000-000000000004","agentId":"codebuddy","acpSessionId":"kettu-created-cb","projectPath":"D:\\P4","title":"Kettu原生新建","updatedAt":1797030000000}
	]}`
	runningJSON := `{"version":1,"sessions":[{"sessionId":"11111111-0000-4000-8000-000000000003","startedAt":1797040000000}]}`
	writeKettuStateFixture(t, base, sessionsJSON, runningJSON)

	idx := kettumeta.Load(false, filepath.Join(base, "hint-root"))
	if _, ok := idx.Lookup("kimi", "session_imp-passive"); ok {
		t.Fatalf("passive native import (userTurnAt=0 and not running) must NOT be indexed as Kettu-managed")
	}
	if info, ok := idx.Lookup("kimi", "session_imp-talked"); !ok || info.Title != "导入后在Kettu聊过" {
		t.Fatalf("native import with userTurnAt > 0 must be indexed: %+v ok=%v", info, ok)
	}
	if info, ok := idx.Lookup("antigravity", "imp-running-ag"); !ok || info.Status != "running" {
		t.Fatalf("running native import must be indexed with status running: %+v ok=%v", info, ok)
	}
	if _, ok := idx.Lookup("codebuddy", "kettu-created-cb"); !ok {
		t.Fatalf("non-imported Kettu-created session must be indexed")
	}

	cbRoot := filepath.Join(base, "cb-home")
	projDir := filepath.Join(cbRoot, "projects", "demo")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatal(err)
	}
	const cbNativeSID = "abcdabcd-1111-4111-8111-111111111111"
	sessionsJSON2 := `{"version":1,"sessions":[
		{"id":"22222222-0000-4000-8000-000000000001","agentId":"codebuddy","acpSessionId":"` + cbNativeSID + `","imported":true,"importInfo":{"tier":"native"},"title":"挂靠旧CB","updatedAt":1797000000000}
	]}`
	writeKettuStateFixture(t, base, sessionsJSON2, "")
	body := strings.Join([]string{
		`{"type":"message","role":"user","content":"原始用户提问","sessionId":"` + cbNativeSID + `","timestamp":1796000000000,"cwd":"D:\\Native"}`,
		`{"type":"message","role":"assistant","status":"completed","providerData":{"messageId":"m1","model":"demo","rawUsage":{"prompt_tokens":100,"completion_tokens":10,"total_tokens":110}},"sessionId":"` + cbNativeSID + `","timestamp":1796000001000,"cwd":"D:\\Native"}`,
	}, "\n")
	if err := os.WriteFile(filepath.Join(projDir, cbNativeSID+".jsonl"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := codebuddy.New().Collect(adapter.CollectOptions{RootPath: cbRoot})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range res.Sessions {
		if s.SessionID == cbNativeSID {
			found = true
			if s.Source != model.SourceCodeBuddy || s.KettuSessionID != "" {
				t.Fatalf("passive native import must keep native Source sh.codebuddy, got %q (KettuSessionID=%q)", s.Source, s.KettuSessionID)
			}
		}
	}
	if !found {
		t.Fatalf("expected cb session %s in collected results", cbNativeSID)
	}
}
