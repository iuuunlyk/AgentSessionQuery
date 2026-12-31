package cli

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/mirameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/orcameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
	_ "modernc.org/sqlite"
)

func TestV4SourceNamingAndSlashCompatibility(t *testing.T) {
	// 1) Verify every concrete source follows <entry>.<harness> and derives valid Engine/Host
	for _, cs := range model.AllConcreteSources {
		if !strings.Contains(cs, ".") {
			t.Errorf("concrete source %q must use <entry>.<harness> dot format", cs)
		}
		eng := model.SourceEngine(cs)
		host := model.SourceHost(cs)
		if eng == "" || host == "" {
			t.Errorf("concrete source %q missing Engine (%q) or Host (%q)", cs, eng, host)
		}
	}
	if model.SourceEngine(model.SourceKimiDesktop) != model.EngineKimi {
		t.Fatalf("app.kimiwork must keep Engine=kimi, got %q", model.SourceEngine(model.SourceKimiDesktop))
	}
	if model.SourceHost(model.SourceKimiDesktop) != model.HostApp {
		t.Fatalf("app.kimiwork must have Host=app, got %q", model.SourceHost(model.SourceKimiDesktop))
	}
	if model.SourceHost(model.SourceCodex) != model.HostSh {
		t.Fatalf("sh.codex must have Host=sh, got %q", model.SourceHost(model.SourceCodex))
	}

	// 2) Verify dot, slash, and legacy alias inputs all resolve identically
	cases := map[string]struct {
		src   string
		engs  []string
		hosts []string
	}{
		"orca.agy":       {"orca.agy", []string{"agy"}, []string{"orca"}},
		"orca/agy":       {"orca.agy", []string{"agy"}, []string{"orca"}},
		"or-agy":         {"orca.agy", []string{"agy"}, []string{"orca"}},
		"or/agy":         {"orca.agy", []string{"agy"}, []string{"orca"}},
		"orca.codebuddy": {"orca.codebuddy", []string{"codebuddy"}, []string{"orca"}},
		"orca/codebuddy": {"orca.codebuddy", []string{"codebuddy"}, []string{"orca"}},
		"or-cdb":         {"orca.codebuddy", []string{"codebuddy"}, []string{"orca"}},
		"sh.codex":       {"sh.codex", []string{"codex"}, []string{"sh"}},
		"sh/codex":       {"sh.codex", []string{"codex"}, []string{"sh"}},
		"app.kimiwork":   {"app.kimiwork", []string{"kimi"}, []string{"app"}},
		"app/kimiwork":   {"app.kimiwork", []string{"kimi"}, []string{"app"}},
		"kimi-desktop":   {"app.kimiwork", []string{"kimi"}, []string{"app"}},
		"app.workbuddy":  {"app.workbuddy", []string{"workbuddy"}, []string{"app"}},
		"app/workbuddy":  {"app.workbuddy", []string{"workbuddy"}, []string{"app"}},
		"app.agy":        {"app.agy", []string{"agy"}, []string{"app"}},
		"app/agy":        {"app.agy", []string{"agy"}, []string{"app"}},
		"agy-desktop":    {"app.agy", []string{"agy"}, []string{"app"}},
		"mira.claude":    {"mira.claude", []string{"claude"}, []string{"mira"}},
		"mira/claude":    {"mira.claude", []string{"claude"}, []string{"mira"}},
		"mr-cld":         {"mira.claude", []string{"claude"}, []string{"mira"}},
		"t3.codebuddy":   {"t3.codebuddy", []string{"codebuddy"}, []string{"t3"}},
		"t3/codebuddy":   {"t3.codebuddy", []string{"codebuddy"}, []string{"t3"}},
		"t3-cb":          {"t3.codebuddy", []string{"codebuddy"}, []string{"t3"}},
		"sh/gemini":      {"sh.gemini", []string{"gemini"}, []string{"sh"}},
	}
	now := time.Now()
	for raw, want := range cases {
		opts, err := ParseArgs([]string{raw, "-g"}, now)
		if err != nil {
			t.Fatalf("ParseArgs(%q) error: %v", raw, err)
		}
		if opts.Source != want.src {
			t.Errorf("ParseArgs(%q).Source = %q, want %q", raw, opts.Source, want.src)
		}
		if strings.Join(opts.Engines, ",") != strings.Join(want.engs, ",") {
			t.Errorf("ParseArgs(%q).Engines = %v, want %v", raw, opts.Engines, want.engs)
		}
		if strings.Join(opts.Hosts, ",") != strings.Join(want.hosts, ",") {
			t.Errorf("ParseArgs(%q).Hosts = %v, want %v", raw, opts.Hosts, want.hosts)
		}
	}

	// 3) Verify -host sh / cli and -host app / desktop map to canonical sh / app
	for raw, wantHost := range map[string]string{
		"sh":      "sh",
		"cli":     "sh",
		"app":     "app",
		"desktop": "app",
	} {
		opts, err := ParseArgs([]string{"-host", raw, "-g"}, now)
		if err != nil {
			t.Fatalf("ParseArgs(-host %s) error: %v", raw, err)
		}
		if len(opts.Hosts) != 1 || opts.Hosts[0] != wantHost {
			t.Errorf("ParseArgs(-host %s).Hosts = %v, want [%s]", raw, opts.Hosts, wantHost)
		}
	}
}

func seedFullOrcaJournalDB(t *testing.T, dbPath string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatalf("mkdir orca db: %v", err)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(dbPath))
	if err != nil {
		t.Fatalf("open orca db: %v", err)
	}
	defer db.Close()

	ddl := `
		CREATE TABLE agent_session_records (session_id TEXT PRIMARY KEY, record_json TEXT NOT NULL);
		CREATE TABLE journal_provider_activity (session_id TEXT NOT NULL, epoch TEXT NOT NULL, fence INTEGER NOT NULL, last_activity_at INTEGER NOT NULL);
		CREATE TABLE journal_items (session_id TEXT NOT NULL, epoch TEXT NOT NULL, item_id TEXT NOT NULL, sequence INTEGER NOT NULL, owner_fence INTEGER NOT NULL, kind TEXT, codex_thread_id TEXT, payload_json TEXT NOT NULL);
		CREATE TABLE journal_submission_attempts (session_id TEXT NOT NULL, epoch TEXT NOT NULL, dispatch_fence INTEGER NOT NULL, handover_fence INTEGER, codex_thread_id TEXT, submitted_at INTEGER NOT NULL);
		CREATE TABLE journal_ended_turn_rows (session_id TEXT NOT NULL, epoch TEXT NOT NULL, turn_id TEXT NOT NULL, rows INTEGER NOT NULL);
		CREATE TABLE journal_item_tombstones (session_id TEXT NOT NULL, epoch TEXT NOT NULL, item_id TEXT NOT NULL, revision INTEGER NOT NULL);
		CREATE TABLE journal_removed_turns (session_id TEXT NOT NULL, epoch TEXT NOT NULL, turn_id TEXT NOT NULL);
	`
	if _, err := db.Exec(ddl); err != nil {
		t.Fatalf("create journal tables: %v", err)
	}

	// Orca session A: aaaa1111 (AGY -> Kimi rewound -> Codex -> Kimi active)
	recA := `{"sessionId":"aaaa1111-1111-4111-8111-111111111111","provider":"kimi","conversationName":"跨引擎链路测试","createdAt":1796615916000,"updatedAt":1797139044000,"lastTurn":{"state":"settled","at":1797139044000,"outcome":"success"},"providerHandleChain":[{"linkId":"kimi-9-session_33333333-3333-4333-8333-333333333333","origin":"created","observedAt":1796991491000,"handle":{"transport":"acp","agent":"kimi","nativeId":"session_33333333-3333-4333-8333-333333333333"}}]}`
	// Orca session B: bbbb2222 (unrelated session with SAME title!)
	recB := `{"sessionId":"bbbb2222-2222-4222-8222-222222222222","provider":"antigravity","conversationName":"跨引擎链路测试","createdAt":1797200000000,"updatedAt":1797205000000,"lastTurn":{"state":"settled","at":1797205000000,"outcome":"success"},"providerHandleChain":[{"linkId":"agy-2-99999999-9999-4999-8999-999999999999","origin":"created","observedAt":1797205000000,"handle":{"transport":"acp","agent":"antigravity","nativeId":"99999999-9999-4999-8999-999999999999"}}]}`

	if _, err := db.Exec(`INSERT INTO agent_session_records VALUES (?, ?), (?, ?)`,
		"aaaa1111-1111-4111-8111-111111111111", recA,
		"bbbb2222-2222-4222-8222-222222222222", recB,
	); err != nil {
		t.Fatalf("insert records: %v", err)
	}

	// Fence activities for A:
	// fence 4 = AGY seg 1 last active in Orca at 1796625636000 (Dec 7 14:40:36)
	// fence 7 = Kimi rewound seg 2 at 1796978423000 (Dec 11 16:40:23)
	// fence 8 = Codex historical seg 2b at 1796985000000 (Dec 11 18:30:00)
	// fence 9 = Kimi active seg 3 at 1797139044000 (Dec 13 13:17:24)
	if _, err := db.Exec(`INSERT INTO journal_provider_activity VALUES
		('aaaa1111-1111-4111-8111-111111111111', 'e1', 4, 1796625636000),
		('aaaa1111-1111-4111-8111-111111111111', 'e1', 7, 1796978423000),
		('aaaa1111-1111-4111-8111-111111111111', 'e1', 8, 1796985000000),
		('aaaa1111-1111-4111-8111-111111111111', 'e1', 9, 1797139044000)
	`); err != nil {
		t.Fatalf("insert provider_activity: %v", err)
	}

	// Switch event + AGY turn-lifecycle in journal_items
	swJSON := `{"observedAt":1796978165000,"body":{"kind":"status","presentation":"harness-switched","harnessSwitch":{"fromAgent":"antigravity","toAgent":"kimi","toModel":"kimi-code/k3-256k"}}}`
	if _, err := db.Exec(`INSERT INTO journal_items VALUES
		('aaaa1111-1111-4111-8111-111111111111', 'e1', 'legacy:antigravity:aaaa1111-1111-4111-8111-111111111111:turn-lifecycle%3Ap%3A11111111-1111-4111-8111-111111111111%3Aprompt%253A1796618261000', 10, 4, 'turn', NULL, '{}'),
		('aaaa1111-1111-4111-8111-111111111111', 'e1', 'orca:harness-switch%3Afence-6', 20, 6, 'status', NULL, ?),
		('aaaa1111-1111-4111-8111-111111111111', 'e1', 'legacy:kimi:aaaa1111-1111-4111-8111-111111111111:turn-lifecycle%3Ap%3Asession_33333333-3333-4333-8333-333333333333%3Aprompt%253A1796991489000', 30, 9, 'turn', NULL, '{}')
	`, swJSON); err != nil {
		t.Fatalf("insert journal_items: %v", err)
	}

	// Codex historical segment via journal_submission_attempts
	if _, err := db.Exec(`INSERT INTO journal_submission_attempts VALUES
		('aaaa1111-1111-4111-8111-111111111111', 'e1', 8, 8, '44444444-4444-4444-8444-444444444444', 1796984000000)
	`); err != nil {
		t.Fatalf("insert submission_attempts: %v", err)
	}

	// Tombstoned/rewound Kimi segment 2 (session_22222222...)
	if _, err := db.Exec(`INSERT INTO journal_item_tombstones VALUES
		('aaaa1111-1111-4111-8111-111111111111', 'e1', 'legacy:kimi:aaaa1111-1111-4111-8111-111111111111:turn-lifecycle%3Ap%3Asession_22222222-2222-4222-8222-222222222222%3Aprompt%253A1796978165476', 1)
	`); err != nil {
		t.Fatalf("insert tombstones: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO journal_removed_turns VALUES
		('aaaa1111-1111-4111-8111-111111111111', 'e1', 'p:session_22222222-2222-4222-8222-222222222222:prompt%3A1796978165476')
	`); err != nil {
		t.Fatalf("insert removed_turns: %v", err)
	}
}

func TestOrcaCrossEngineChainRecoveryAndAggregation(t *testing.T) {
	base := t.TempDir()
	orcaDB := filepath.Join(base, "orca", "agent-session-domain.db")
	seedFullOrcaJournalDB(t, orcaDB)

	// Seed Mira records:
	// - AGY seg 1 (11111111): Mira updatedAt is Dec 11 12:07:45 (NEWER than Orca fence 4 Dec 7 14:40:36) -> Mira wins primary Source, OrcaSessionID retained!
	// - Codex seg (44444444): Mira updatedAt is Dec 11 12:00:37 (OLDER than Orca fence 8 Dec 11 18:30:00) -> Orca wins primary Source!
	miraRoot := filepath.Join(base, ".mirasim")
	writeMira := func(agent, sid, updatedISO string) {
		p := filepath.Join(miraRoot, "sessions", agent, sid, "record.json")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatalf("mkdir mira: %v", err)
		}
		body := `{"agent":"` + agent + `","sessionId":"` + sid + `","workdir":"D:\\Demo\\Chain","createdAt":"2026-12-10T06:00:00Z","updatedAt":"` + updatedISO + `","title":"Mira标题"}`
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatalf("write mira: %v", err)
		}
	}
	writeMira("antigravity", "11111111-1111-4111-8111-111111111111", "2026-12-11T04:07:45Z")
	writeMira("codex", "44444444-4444-4444-8444-444444444444", "2026-12-11T04:00:37Z")

	orcaIdx := orcameta.Load(false, orcaDB)
	miraIdx := mirameta.Load(false, miraRoot)

	// 1) AGY seg 1: Mira wins primary host, AdoptedFrom="orca -> mira", OrcaSessionID still attached!
	hmAgy := adapter.ResolveHostedMeta("antigravity", "11111111-1111-4111-8111-111111111111", "", false,
		model.SourceAntigravity, model.SourceT3Agy, model.SourceOrcaAgy, model.SourceMiraAgy, nil, orcaIdx, miraIdx, "", nil)
	if hmAgy.Source != model.SourceMiraAgy {
		t.Fatalf("AGY seg1 Source = %q, want %q", hmAgy.Source, model.SourceMiraAgy)
	}
	if hmAgy.AdoptedFrom != "orca -> mira" {
		t.Fatalf("AGY seg1 AdoptedFrom = %q, want 'orca -> mira'", hmAgy.AdoptedFrom)
	}
	if hmAgy.OrcaSessionID != "aaaa1111-1111-4111-8111-111111111111" {
		t.Fatalf("AGY seg1 lost OrcaSessionID: got %q", hmAgy.OrcaSessionID)
	}
	if hmAgy.OrcaSegmentCount != 4 {
		t.Fatalf("AGY seg1 OrcaSegmentCount = %d, want 4", hmAgy.OrcaSegmentCount)
	}

	// 2) Codex seg: Orca fence 8 activity (18:30) > Mira (12:00) -> Orca wins as orca.codex!
	hmCdx := adapter.ResolveHostedMeta("codex", "44444444-4444-4444-8444-444444444444", "", false,
		model.SourceCodex, model.SourceT3Codex, model.SourceOrcaCodex, model.SourceMiraCodex, nil, orcaIdx, miraIdx, "", nil)
	if hmCdx.Source != model.SourceOrcaCodex {
		t.Fatalf("Codex seg Source = %q, want %q", hmCdx.Source, model.SourceOrcaCodex)
	}
	if hmCdx.Title != "跨引擎链路测试" {
		t.Fatalf("Codex seg Title = %q, want '跨引擎链路测试'", hmCdx.Title)
	}
	if hmCdx.OrcaSessionID != "aaaa1111-1111-4111-8111-111111111111" {
		t.Fatalf("Codex seg OrcaSessionID = %q", hmCdx.OrcaSessionID)
	}

	// 3) Rewound Kimi seg 2: recovered to orca.kimi, inherits Orca title, OrcaRewound=true, Status empty (preserves native failed)!
	hmRew := adapter.ResolveHostedMeta("kimi", "session_22222222-2222-4222-8222-222222222222", "", false,
		model.SourceKimi, model.SourceT3Kimi, model.SourceOrcaKimi, model.SourceMiraKimi, nil, orcaIdx, miraIdx, "", nil)
	if hmRew.Source != model.SourceOrcaKimi || !hmRew.OrcaRewound || hmRew.OrcaActive {
		t.Fatalf("Rewound Kimi seg unexpected: source=%q rewound=%v active=%v", hmRew.Source, hmRew.OrcaRewound, hmRew.OrcaActive)
	}
	if hmRew.Title != "跨引擎链路测试" {
		t.Fatalf("Rewound Kimi seg Title = %q, want '跨引擎链路测试'", hmRew.Title)
	}
	if hmRew.Status != "" {
		t.Fatalf("Historical/rewound seg must NOT inherit current Orca status, got %q", hmRew.Status)
	}

	// 4) Active Kimi seg 3: OrcaActive=true, OrcaRewound=false, inherits completed status
	hmAct := adapter.ResolveHostedMeta("kimi", "session_33333333-3333-4333-8333-333333333333", "", false,
		model.SourceKimi, model.SourceT3Kimi, model.SourceOrcaKimi, model.SourceMiraKimi, nil, orcaIdx, miraIdx, "", nil)
	if hmAct.Source != model.SourceOrcaKimi || !hmAct.OrcaActive || hmAct.OrcaRewound || hmAct.Status != "completed" {
		t.Fatalf("Active Kimi seg unexpected: %+v", hmAct)
	}

	// 5) BuildOrcaChains + Screen & JSON rendering (isolated from same-titled session B!)
	t1 := time.Date(2026, 12, 11, 12, 7, 45, 0, time.Local)
	t2 := time.Date(2026, 12, 11, 16, 40, 23, 0, time.Local)
	t3 := time.Date(2026, 12, 13, 13, 17, 24, 0, time.Local)
	tB := time.Date(2026, 12, 14, 10, 0, 0, 0, time.Local)

	sessions := []model.Session{
		{
			Source: model.SourceMiraAgy, Engine: "agy", Host: "mira",
			SessionID: "11111111-1111-4111-8111-111111111111", Title: "跨引擎链路测试",
			WorkspacePath: `D:\Demo\Chain`, Model: "gemini-4-neon-high", Status: "idle",
			LastActivity: t1, AdoptedFrom: hmAgy.AdoptedFrom,
			OrcaSessionID: hmAgy.OrcaSessionID, OrcaTitle: hmAgy.OrcaTitle,
			OrcaSegmentCount: hmAgy.OrcaSegmentCount, OrcaSwitches: hmAgy.OrcaSwitches,
			Tokens:   model.TokenBreakdown{Total: 5000, Input: 1000, Output: 200, CacheRead: 3800},
			Requests: 10, Turns: 3,
		},
		{
			Source: model.SourceOrcaKimi, Engine: "kimi", Host: "orca",
			SessionID: "session_22222222-2222-4222-8222-222222222222", Title: "跨引擎链路测试",
			WorkspacePath: `D:\Demo\Chain`, Model: "kimi-code/k3-256k", Status: "failed",
			LastActivity: t2, OrcaSessionID: hmRew.OrcaSessionID, OrcaTitle: hmRew.OrcaTitle,
			OrcaRewound: hmRew.OrcaRewound, OrcaSegmentCount: hmRew.OrcaSegmentCount, OrcaSwitches: hmRew.OrcaSwitches,
			Tokens:   model.TokenBreakdown{Total: 700, Input: 100, Output: 50, CacheRead: 550},
			Requests: 2, Turns: 1,
		},
		{
			Source: model.SourceOrcaKimi, Engine: "kimi", Host: "orca",
			SessionID: "session_33333333-3333-4333-8333-333333333333", Title: "跨引擎链路测试",
			WorkspacePath: `D:\Demo\Chain`, Model: "kimi-code/k3-256k", Status: "completed",
			LastActivity: t3, OrcaSessionID: hmAct.OrcaSessionID, OrcaTitle: hmAct.OrcaTitle,
			OrcaActive: hmAct.OrcaActive, OrcaSegmentCount: hmAct.OrcaSegmentCount, OrcaSwitches: hmAct.OrcaSwitches,
			Tokens:   model.TokenBreakdown{Total: 9000, Input: 500, Output: 300, CacheRead: 8200},
			Requests: 20, Turns: 5,
		},
		{
			Source: model.SourceOrcaAgy, Engine: "agy", Host: "orca",
			SessionID: "99999999-9999-4999-8999-999999999999", Title: "跨引擎链路测试",
			WorkspacePath: `D:\Demo\Chain`, Model: "gemini-4-neon-high", Status: "idle",
			LastActivity: tB, OrcaSessionID: "bbbb2222-2222-4222-8222-222222222222", OrcaTitle: "跨引擎链路测试",
			OrcaActive: true, OrcaSegmentCount: 1,
			Tokens: model.TokenBreakdown{Total: 1111},
		},
	}

	chains := BuildOrcaChains(sessions, "aaaa1111")
	if len(chains) != 1 {
		t.Fatalf("expected 1 chain for prefix aaaa1111, got %d", len(chains))
	}
	ch := chains[0]
	if len(ch.Segments) != 3 {
		t.Fatalf("expected 3 segments (isolated from session B), got %d", len(ch.Segments))
	}
	if ch.TotalTokens.Total != 14700 || ch.TotalTokens.Input != 1600 || ch.TotalTokens.Output != 550 || ch.TotalTokens.CacheRead != 12550 {
		t.Fatalf("unexpected summed tokens: %+v", ch.TotalTokens)
	}
	if ch.TotalRequests != 32 || ch.TotalTurns != 9 {
		t.Fatalf("unexpected summed reqs/turns: %d/%d", ch.TotalRequests, ch.TotalTurns)
	}

	var screen bytes.Buffer
	RenderOrcaChains(&screen, chains, false)
	scr := screen.String()
	for _, must := range []string{
		"Orca 逻辑会话全链路汇总",
		"aaaa1111-1111-4111-8111-111111111111",
		"14,700",
		"mira.agy",
		"orca.kimi",
		"切换：agy -> kimi (kimi-code/k3-256k) @ ",
		"[已回退]",
		"[当前]",
	} {
		if !strings.Contains(scr, must) {
			t.Errorf("chain screen view missing %q:\n%s", must, scr)
		}
	}
	if strings.Contains(scr, "99999999") {
		t.Errorf("chain screen view leaked unrelated session B:\n%s", scr)
	}

	var jbuf bytes.Buffer
	if err := RenderOrcaChainsJSON(&jbuf, chains); err != nil {
		t.Fatalf("RenderOrcaChainsJSON error: %v", err)
	}
	var parsed []map[string]any
	if err := json.Unmarshal(jbuf.Bytes(), &parsed); err != nil {
		t.Fatalf("invalid chain JSON: %v\n%s", err, jbuf.String())
	}
	if len(parsed) != 1 || parsed[0]["OrcaSessionId"] != "aaaa1111-1111-4111-8111-111111111111" {
		t.Fatalf("unexpected chain JSON: %s", jbuf.String())
	}
	if parsed[0]["Tokens"].(float64) != 14700 || parsed[0]["SegmentCount"].(float64) != 3 || parsed[0]["SwitchCount"].(float64) != 1 {
		t.Fatalf("unexpected chain JSON totals: %s", jbuf.String())
	}

	// 6) Verify single-segment detail view includes OrcaSessionId, OrcaChain, OrcaRewound
	var det bytes.Buffer
	writeDetailItem(&det, sessions[1], true, false)
	dStr := det.String()
	for _, must := range []string{
		"Source:           orca.kimi",
		"OrcaSessionId:    aaaa1111-1111-4111-8111-111111111111",
		"OrcaChain:        共 4 段，1 次切换（运行 asq -s aaaa1111 -g 查看整链汇总）",
		"OrcaRewound:      true（该段已被 rewind 回退）",
	} {
		if !strings.Contains(dStr, must) {
			t.Errorf("detail view missing %q:\n%s", must, dStr)
		}
	}
}

func TestEntryPositionalShortcutsDynamicWidthAndSemanticColor(t *testing.T) {
	now := time.Now()

	// 1) Positional entry selectors: sh / cli and app / desktop
	for raw, want := range map[string]struct {
		src  string
		host string
	}{
		"sh":      {"sh", "sh"},
		"cli":     {"sh", "sh"},
		"app":     {"app", "app"},
		"desktop": {"app", "app"},
	} {
		opts, err := ParseArgs([]string{raw, "-g", "-n", "20"}, now)
		if err != nil {
			t.Fatalf("ParseArgs(%q) unexpected error: %v", raw, err)
		}
		if opts.Source != want.src {
			t.Errorf("ParseArgs(%q).Source = %q, want %q", raw, opts.Source, want.src)
		}
		if len(opts.Hosts) != 1 || opts.Hosts[0] != want.host {
			t.Errorf("ParseArgs(%q).Hosts = %v, want [%s]", raw, opts.Hosts, want.host)
		}
	}
	// Orthogonal combination: asq app -ai agy,kimi -g
	opts, err := ParseArgs([]string{"app", "-ai", "agy,kimi", "-g"}, now)
	if err != nil {
		t.Fatalf("ParseArgs(app -ai agy,kimi) error: %v", err)
	}
	if strings.Join(opts.Hosts, ",") != "app" || strings.Join(opts.Engines, ",") != "agy,kimi" {
		t.Fatalf("unexpected dims for app -ai agy,kimi: hosts=%v engines=%v", opts.Hosts, opts.Engines)
	}
	// Conflict check: asq app -host sh -g
	if _, err := ParseArgs([]string{"app", "-host", "sh", "-g"}, now); err == nil {
		t.Fatalf("expected conflict error for `asq app -host sh -g`, got nil")
	}

	// 2) Bi-directional dynamic flex width allocation
	// Case A: Both fit cleanly -> exact content widths, zero wasted whitespace
	tw, ww := allocateFlexWidths(80, 17, 47, 0.40)
	if tw != 17 || ww != 47 {
		t.Errorf("Case A (both fit): got (%d, %d), want (17, 47)", tw, ww)
	}
	// Case B: Short title (17) + long path (60) in 50 remaining cols -> Title shrinks to 17, WorkspacePath gets 33
	tw, ww = allocateFlexWidths(50, 17, 60, 0.40)
	if tw != 17 || ww != 33 {
		t.Errorf("Case B (short title reclaim): got (%d, %d), want (17, 33)", tw, ww)
	}
	// Case C: Long title (60) + short path (13) in 60 remaining cols -> WorkspacePath shrinks to 13, Title gets 47
	tw, ww = allocateFlexWidths(60, 60, 13, 0.40)
	if tw != 47 || ww != 13 {
		t.Errorf("Case C (short path reclaim): got (%d, %d), want (47, 13)", tw, ww)
	}
	// Case D: Both exceed share in 50 remaining cols -> proportional split summing to exactly 50 (no overflow)
	tw, ww = allocateFlexWidths(50, 80, 80, 0.40)
	if tw != 20 || ww != 30 || tw+ww != 50 {
		t.Errorf("Case D (both long): got (%d, %d), want (20, 30)", tw, ww)
	}

	// 3) Semantic styler & non-TTY plain fallback
	stOn := styler{on: true}
	for _, wb := range []string{"orca.agy  ", "mira.claude", "t3.codex"} {
		if !strings.Contains(stOn.source(wb), ansiBrightBlue) {
			t.Errorf("workbench source %q should use bright blue ANSI code", wb)
		}
	}
	for _, sh := range []string{"sh.claude", "sh.codex "} {
		if !strings.Contains(stOn.source(sh), ansiCyan) {
			t.Errorf("shell source %q should use cyan ANSI code", sh)
		}
	}
	for _, app := range []string{"app.workbuddy", "app.agy", "app.kimiwork"} {
		if !strings.Contains(stOn.source(app), ansiYellow) {
			t.Errorf("app source %q should use yellow ANSI code", app)
		}
	}
	if !strings.Contains(stOn.accent("6cacc3da-9cea"), ansiCyan) {
		t.Errorf("accent identifier should use cyan ANSI code")
	}
	if !strings.Contains(stOn.status("failed"), ansiRed) {
		t.Errorf("failed status should use red ANSI code")
	}
	if !strings.Contains(stOn.status("running"), ansiGreen) {
		t.Errorf("running status should use green ANSI code")
	}
	if !strings.Contains(stOn.badge("[当前]"), ansiBoldGreen) {
		t.Errorf("[当前] badge should use bold green ANSI code")
	}
	if !strings.Contains(stOn.badge("[已回退]"), ansiYellow) {
		t.Errorf("[已回退] badge should use yellow ANSI code")
	}
	if !strings.Contains(stOn.badge("[orca -> mira]"), ansiMagenta) {
		t.Errorf("adoption badge should use magenta ANSI code")
	}
	var buf bytes.Buffer
	if useColor(&buf) {
		t.Errorf("non-TTY bytes.Buffer must never enable ANSI color")
	}
}
