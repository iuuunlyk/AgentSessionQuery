package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
)

func TestOrthogonalHostAiArgParsingAndConflicts(t *testing.T) {
	now := time.Date(2026, 12, 7, 10, 0, 0, 0, time.Local)

	// 1) Bare `asq` still opens help
	if opts, err := ParseArgs(nil, now); err != nil || !opts.Help {
		t.Fatalf("bare asq should show help, got opts=%+v err=%v", opts, err)
	}

	// 2) Omitting `all` when passing options works for -g / -host / -ai / -s
	omittedCases := []struct {
		name        string
		args        []string
		wantEngines []string
		wantHosts   []string
	}{
		{
			name:        "asq -g",
			args:        []string{"-g"},
			wantEngines: model.AllEngines,
			wantHosts:   model.AllHosts,
		},
		{
			name:        "asq -host t3 -g",
			args:        []string{"-host", "t3", "-g"},
			wantEngines: []string{model.EngineCodex, model.EngineClaude, model.EngineCodeBuddy, model.EngineAgy, model.EngineKimi},
			wantHosts:   []string{model.HostT3},
		},
		{
			name:        "asq -Host desktop -g (case-insensitive)",
			args:        []string{"-Host", "desktop", "-g"},
			wantEngines: []string{model.EngineWorkBuddy, model.EngineAgy, model.EngineKimi},
			wantHosts:   []string{model.HostDesktop},
		},
		{
			name:        "asq -ho app,or -g (prefix + aliases)",
			args:        []string{"-ho", "app,or", "-g"},
			wantEngines: []string{model.EngineCodex, model.EngineClaude, model.EngineWorkBuddy, model.EngineCodeBuddy, model.EngineAgy, model.EngineKimi},
			wantHosts:   []string{model.HostDesktop, model.HostOrca},
		},
		{
			name:        "asq -ai claude,codex -g",
			args:        []string{"-ai", "claude,codex", "-g"},
			wantEngines: []string{model.EngineCodex, model.EngineClaude},
			wantHosts:   []string{model.HostCLI, model.HostT3, model.HostOrca, model.HostMira, model.HostKettu},
		},
		{
			name:        "asq -engine antigravity,kim -host cli，desktop -g (aliases + Chinese comma)",
			args:        []string{"-engine", "antigravity,kim", "-host", "cli，desktop", "-g"},
			wantEngines: []string{model.EngineAgy, model.EngineKimi},
			wantHosts:   []string{model.HostCLI, model.HostDesktop},
		},
		{
			name:        "asq -host mr -g (mira alias)",
			args:        []string{"-host", "mr", "-g"},
			wantEngines: []string{model.EngineCodex, model.EngineClaude, model.EngineAgy, model.EngineKimi},
			wantHosts:   []string{model.HostMira},
		},
		{
			name:        "asq -s 8486cdfd (omitted all lookup)",
			args:        []string{"-s", "8486cdfd"},
			wantEngines: model.AllEngines,
			wantHosts:   model.AllHosts,
		},
	}

	for _, tc := range omittedCases {
		t.Run(tc.name, func(t *testing.T) {
			opts, err := ParseArgs(tc.args, now)
			if err != nil {
				t.Fatalf("ParseArgs(%v) unexpected error: %v", tc.args, err)
			}
			if opts.Source != model.SourceAll || !opts.SourceOmitted {
				t.Errorf("expected Source=all (SourceOmitted=true), got Source=%q omitted=%v", opts.Source, opts.SourceOmitted)
			}
			if !reflect.DeepEqual(opts.Engines, tc.wantEngines) {
				t.Errorf("Engines mismatch: got=%v want=%v", opts.Engines, tc.wantEngines)
			}
			if !reflect.DeepEqual(opts.Hosts, tc.wantHosts) {
				t.Errorf("Hosts mismatch: got=%v want=%v", opts.Hosts, tc.wantHosts)
			}
		})
	}

	// 3) Positional + orthogonal filter intersection
	if opts, err := ParseArgs([]string{"kimi", "-host", "cli", "-g"}, now); err != nil {
		t.Fatalf("kimi -host cli failed: %v", err)
	} else if !reflect.DeepEqual(opts.Engines, []string{model.EngineKimi}) || !reflect.DeepEqual(opts.Hosts, []string{model.HostCLI}) {
		t.Fatalf("kimi -host cli got engines=%v hosts=%v", opts.Engines, opts.Hosts)
	}
	if opts, err := ParseArgs([]string{"orca", "-ai", "kimi,agy", "-g"}, now); err != nil {
		t.Fatalf("orca -ai kimi,agy failed: %v", err)
	} else if !reflect.DeepEqual(opts.Engines, []string{model.EngineAgy, model.EngineKimi}) || !reflect.DeepEqual(opts.Hosts, []string{model.HostOrca}) {
		t.Fatalf("orca -ai kimi,agy got engines=%v hosts=%v", opts.Engines, opts.Hosts)
	}
	if opts, err := ParseArgs([]string{"antigravity", "-g"}, now); err != nil {
		t.Fatalf("antigravity -g failed: %v", err)
	} else if !reflect.DeepEqual(opts.Engines, []string{model.EngineAgy}) || !reflect.DeepEqual(opts.Hosts, model.AllHosts) {
		t.Fatalf("antigravity -g should match all agy hosts, got engines=%v hosts=%v", opts.Engines, opts.Hosts)
	}
	if opts, err := ParseArgs([]string{"antigravity", "-host", "cli", "-g"}, now); err != nil {
		t.Fatalf("antigravity -host cli failed: %v", err)
	} else if !reflect.DeepEqual(opts.Engines, []string{model.EngineAgy}) || !reflect.DeepEqual(opts.Hosts, []string{model.HostCLI}) {
		t.Fatalf("antigravity -host cli got engines=%v hosts=%v", opts.Engines, opts.Hosts)
	}
	for _, alias := range []string{"agy-desktop", "agy-app", "agy-desk", "antigravity-desktop", "antigravity-app"} {
		opts, err := ParseArgs([]string{alias, "-g"}, now)
		if err != nil {
			t.Fatalf("%s -g failed: %v", alias, err)
		}
		if opts.Source != model.SourceAgyDesktop || !reflect.DeepEqual(opts.Engines, []string{model.EngineAgy}) || !reflect.DeepEqual(opts.Hosts, []string{model.HostDesktop}) {
			t.Fatalf("%s -g got source=%q engines=%v hosts=%v", alias, opts.Source, opts.Engines, opts.Hosts)
		}
	}

	// 4) Conflict & invalid value guardrails
	errCases := []struct {
		name string
		args []string
		want string
	}{
		{"host conflict t3 vs orca", []string{"t3", "-host", "orca", "-g"}, "参数冲突"},
		{"engine conflict kimi vs claude", []string{"kimi", "-ai", "claude", "-g"}, "参数冲突"},
		{"desktop shortcut vs cli host", []string{"kimi-desktop", "-host", "cli", "-g"}, "参数冲突"},
		{"agy-desktop shortcut vs cli host", []string{"agy-desktop", "-host", "cli", "-g"}, "参数冲突"},
		{"unsupported pair gemini+t3", []string{"gemini", "-host", "t3", "-g"}, "无匹配数据源"},
		{"unsupported pair workbuddy+cli", []string{"workbuddy", "-host", "cli", "-g"}, "无匹配数据源"},
		{"unsupported pair codebuddy+mira", []string{"codebuddy", "-host", "mira", "-g"}, "无匹配数据源"},
		{"invalid host value", []string{"-host", "vscode", "-g"}, "-host 只能填"},
		{"invalid ai value", []string{"-ai", "unknown", "-g"}, "-ai 只能填"},
		{"empty comma item", []string{"-ai", "claude,", "-g"}, "包含空项"},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := ParseArgs(tc.args, now)
			if err == nil {
				t.Fatalf("expected error containing %q for %v, got nil", tc.want, tc.args)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error=%q does not contain %q", err.Error(), tc.want)
			}
		})
	}
}

func TestOrthogonalEndToEndPureCLIFilterAndJSONFields(t *testing.T) {
	base := t.TempDir()
	orcaDB := filepath.Join(base, "orca", "agent-session-domain.db")
	seedOrcaDB(t, orcaDB, [][2]string{
		{
			"orca-cl-1",
			`{"sessionId":"orca-cl-1","provider":"claude","conversationName":"Orca里的Claude","updatedAt":1796200000000,"lastTurn":{"state":"settled","at":1796200000000,"outcome":"success"},"providerHandleChain":[{"linkId":"l1","origin":"created","observedAt":1796200000000,"handle":{"provider":"claude","sessionId":"11111111-1111-1111-1111-111111111111"}}]}`,
		},
	})

	claudeRoot := filepath.Join(base, "claude-data")
	clProj := filepath.Join(claudeRoot, "projects", "demo")
	if err := os.MkdirAll(clProj, 0o755); err != nil {
		t.Fatalf("mkdir claude: %v", err)
	}
	sOrca := `{"type":"custom-title","customTitle":"Orca会话"}` + "\n" +
		`{"type":"assistant","timestamp":"2026-12-02T08:06:00Z","cwd":"D:\\Demo","message":{"id":"m1","model":"claude-opus-4-5","usage":{"input_tokens":500,"output_tokens":100}}}`
	sNative := `{"type":"custom-title","customTitle":"纯原生CLI会话"}` + "\n" +
		`{"type":"assistant","timestamp":"2026-12-02T05:00:00Z","cwd":"D:\\Demo","message":{"id":"m2","model":"claude-sonnet-4-6","usage":{"input_tokens":200,"output_tokens":50}}}`
	if err := os.WriteFile(filepath.Join(clProj, "11111111-1111-1111-1111-111111111111.jsonl"), []byte(sOrca), 0o644); err != nil {
		t.Fatalf("write orca claude: %v", err)
	}
	if err := os.WriteFile(filepath.Join(clProj, "22222222-2222-2222-2222-222222222222.jsonl"), []byte(sNative), 0o644); err != nil {
		t.Fatalf("write native claude: %v", err)
	}

	cachePath := filepath.Join(t.TempDir(), "ortho_cache.db")
	var out, errBuf bytes.Buffer

	// 1) `asq claude -host cli` returns ONLY pure native claude CLI (previously impossible!)
	code := Run([]string{"claude", "-host", "cli", "-RootPath", claudeRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("claude -host cli exit=%d stderr=%s", code, errBuf.String())
	}
	cliRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(cliRows) != 1 || cliRows[0]["SessionId"] != "22222222-2222-2222-2222-222222222222" {
		t.Fatalf("expected only native claude CLI row, got: %s", out.String())
	}
	assertFieldEqual(t, "cl-cli", "22222222", "Source", "sh.claude", cliRows[0]["Source"])
	assertFieldEqual(t, "cl-cli", "22222222", "Engine", "claude", cliRows[0]["Engine"])
	assertFieldEqual(t, "cl-cli", "22222222", "Host", "sh", cliRows[0]["Host"])

	// 2) `asq -ai claude -host orca` (omitted positional source!) returns ONLY or-cld
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"-ai", "claude", "-host", "orca", "-RootPath", claudeRoot, "-Global", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("-ai claude -host orca exit=%d stderr=%s", code, errBuf.String())
	}
	orcaRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(orcaRows) != 1 || orcaRows[0]["SessionId"] != "11111111-1111-1111-1111-111111111111" {
		t.Fatalf("expected only or-cld row, got: %s", out.String())
	}
	assertFieldEqual(t, "cl-orca", "11111111", "Source", "orca.claude", orcaRows[0]["Source"])
	assertFieldEqual(t, "cl-orca", "11111111", "Engine", "claude", orcaRows[0]["Engine"])
	assertFieldEqual(t, "cl-orca", "11111111", "Host", "orca", orcaRows[0]["Host"])

	// 3) WorkBuddy JSON exposes Engine=workbuddy and Host=desktop
	td := testdataDir(t)
	out.Reset()
	errBuf.Reset()
	code = Run([]string{"workbuddy", "-DbPath", filepath.Join(td, "fixtures", "sample-workbuddy", "workbuddy.db"), "-Global", "-n", "1", "-AsJson", "-CachePath", cachePath}, &out, &errBuf)
	if code != 0 {
		t.Fatalf("workbuddy exit=%d stderr=%s", code, errBuf.String())
	}
	wbRows := parseJSONArrayOrObject(t, out.Bytes())
	if len(wbRows) != 1 {
		t.Fatalf("expected 1 workbuddy row, got %d", len(wbRows))
	}
	assertFieldEqual(t, "wb", "row0", "Engine", "workbuddy", wbRows[0]["Engine"])
	assertFieldEqual(t, "wb", "row0", "Host", "app", wbRows[0]["Host"])
}
