package model

import (
	"strings"
	"time"
)

const (
	// Concrete Source identifiers following v4.4 zero-dictionary <entry>.<harness> convention.
	SourceCodex       = "sh.codex"     // Native Codex CLI
	SourceClaude      = "sh.claude"    // Native Claude Code CLI
	SourceCodeBuddy   = "sh.codebuddy" // Native CodeBuddy CLI
	SourceAntigravity = "sh.agy"       // Native Antigravity CLI
	SourceKimi        = "sh.kimi"      // Native Kimi Code CLI
	SourceGemini      = "sh.gemini"    // Native Google Gemini CLI

	SourceWorkBuddy   = "app.workbuddy" // WorkBuddy Desktop App
	SourceAgyDesktop  = "app.agy"       // Antigravity Desktop App / IDE (~/.gemini/antigravity)
	SourceKimiDesktop = "app.kimiwork"  // Kimi Desktop App (Daimon embedded runtime)

	SourceT3       = "t3"           // query selector: all T3-managed sessions
	SourceT3Agy    = "t3.agy"       // T3 Code -> Antigravity
	SourceT3Claude = "t3.claude"    // T3 Code -> Claude Code
	SourceT3Codex  = "t3.codex"     // T3 Code -> Codex
	SourceT3CB     = "t3.codebuddy" // T3 Code -> CodeBuddy
	SourceT3Kimi   = "t3.kimi"      // T3 Code -> Kimi Code

	SourceOrca       = "orca"           // query selector: all Orca-managed sessions
	SourceOrcaAgy    = "orca.agy"       // Orca -> Antigravity
	SourceOrcaClaude = "orca.claude"    // Orca -> Claude Code
	SourceOrcaCodex  = "orca.codex"     // Orca -> Codex
	SourceOrcaCB     = "orca.codebuddy" // Orca -> CodeBuddy
	SourceOrcaKimi   = "orca.kimi"      // Orca -> Kimi Code

	SourceMira       = "mira"        // query selector: all Mira-managed sessions
	SourceMiraAgy    = "mira.agy"    // Mira -> Antigravity
	SourceMiraClaude = "mira.claude" // Mira -> Claude Code
	SourceMiraCodex  = "mira.codex"  // Mira -> Codex
	SourceMiraKimi   = "mira.kimi"   // Mira -> Kimi Code

	SourceKettu       = "kettu"           // query selector: all Kettu-managed sessions
	SourceKettuAgy    = "kettu.agy"       // Kettu -> Antigravity
	SourceKettuClaude = "kettu.claude"    // Kettu -> Claude Code
	SourceKettuCodex  = "kettu.codex"     // Kettu -> Codex
	SourceKettuCB     = "kettu.codebuddy" // Kettu -> CodeBuddy
	SourceKettuKimi   = "kettu.kimi"      // Kettu -> Kimi Code

	// Family & entry query selectors (all hosts for an engine, all engines for an entry, or all)
	SourceSh  = "sh"  // query selector: all sh.* native CLI sessions
	SourceApp = "app" // query selector: all app.* official desktop sessions
	SourceAgy = "agy" // query selector: sh.agy + app.agy + t3.agy + orca.agy + mira.agy
	SourceAll = "all"

	// Canonical Engine values (dimension 1: underlying agent/CLI kernel)
	EngineCodex     = "codex"
	EngineClaude    = "claude"
	EngineWorkBuddy = "workbuddy"
	EngineCodeBuddy = "codebuddy"
	EngineAgy       = "agy"
	EngineKimi      = "kimi"
	EngineGemini    = "gemini"

	// Canonical Host values (dimension 2: entry/surface runtime aligned with v4.4)
	HostSh    = "sh"
	HostApp   = "app"
	HostT3    = "t3"
	HostOrca  = "orca"
	HostMira  = "mira"
	HostKettu = "kettu"

	// Backward-compatible internal aliases
	HostCLI     = HostSh
	HostDesktop = HostApp
)

var (
	AllEngines = []string{
		EngineCodex, EngineClaude, EngineWorkBuddy, EngineCodeBuddy, EngineAgy, EngineKimi, EngineGemini,
	}
	AllHosts = []string{
		HostSh, HostApp, HostT3, HostOrca, HostMira, HostKettu,
	}
	AllConcreteSources = []string{
		SourceCodex, SourceT3Codex, SourceOrcaCodex, SourceMiraCodex, SourceKettuCodex,
		SourceClaude, SourceT3Claude, SourceOrcaClaude, SourceMiraClaude, SourceKettuClaude,
		SourceWorkBuddy,
		SourceCodeBuddy, SourceT3CB, SourceOrcaCB, SourceKettuCB,
		SourceAntigravity, SourceAgyDesktop, SourceT3Agy, SourceOrcaAgy, SourceMiraAgy, SourceKettuAgy,
		SourceKimi, SourceKimiDesktop, SourceT3Kimi, SourceOrcaKimi, SourceMiraKimi, SourceKettuKimi,
		SourceGemini,
	}
)

// SourceEngine derives the canonical Engine dimension from a concrete Source or family selector string.
func SourceEngine(src string) string {
	switch {
	case IsCodexFamily(src):
		return EngineCodex
	case IsClaudeFamily(src):
		return EngineClaude
	case IsWorkBuddyFamily(src):
		return EngineWorkBuddy
	case IsCodeBuddyFamily(src):
		return EngineCodeBuddy
	case IsAgyFamily(src):
		return EngineAgy
	case IsKimiFamily(src):
		return EngineKimi
	case IsGeminiFamily(src):
		return EngineGemini
	default:
		return ""
	}
}

// SourceHost derives the canonical Host/entry dimension from a concrete Source string.
func SourceHost(src string) string {
	switch {
	case IsT3Source(src):
		return HostT3
	case IsOrcaSource(src):
		return HostOrca
	case IsMiraSource(src):
		return HostMira
	case IsKettuSource(src):
		return HostKettu
	case IsAppSource(src):
		return HostApp
	case IsShSource(src):
		return HostSh
	default:
		return ""
	}
}

// SessionEngine returns the session's canonical Engine (falling back to SourceEngine).
func SessionEngine(s Session) string {
	if s.Engine != "" {
		return s.Engine
	}
	return SourceEngine(s.Source)
}

// SessionHost returns the session's canonical Host (falling back to SourceHost).
func SessionHost(s Session) string {
	if s.Host != "" {
		return s.Host
	}
	return SourceHost(s.Source)
}

func IsAgyFamily(src string) bool {
	return src == EngineAgy || src == "antigravity" || src == SourceAntigravity || src == SourceAgyDesktop || src == SourceT3Agy || src == SourceOrcaAgy || src == SourceMiraAgy || src == SourceKettuAgy
}

func IsClaudeFamily(src string) bool {
	return src == EngineClaude || src == SourceClaude || src == SourceT3Claude || src == SourceOrcaClaude || src == SourceMiraClaude || src == SourceKettuClaude
}

func IsCodexFamily(src string) bool {
	return src == EngineCodex || src == SourceCodex || src == SourceT3Codex || src == SourceOrcaCodex || src == SourceMiraCodex || src == SourceKettuCodex
}

func IsCodeBuddyFamily(src string) bool {
	return src == EngineCodeBuddy || src == SourceCodeBuddy || src == SourceT3CB || src == SourceOrcaCB || src == SourceKettuCB
}

func IsKimiFamily(src string) bool {
	return src == EngineKimi || src == SourceKimi || src == SourceKimiDesktop || src == SourceT3Kimi || src == SourceOrcaKimi || src == SourceMiraKimi || src == SourceKettuKimi
}

func IsWorkBuddyFamily(src string) bool {
	return src == EngineWorkBuddy || src == SourceWorkBuddy
}

func IsGeminiFamily(src string) bool {
	return src == EngineGemini || src == SourceGemini
}

func IsShSource(src string) bool {
	return strings.HasPrefix(src, "sh.")
}

func IsAppSource(src string) bool {
	return strings.HasPrefix(src, "app.")
}

func IsT3Source(src string) bool {
	return strings.HasPrefix(src, "t3.")
}

func IsOrcaSource(src string) bool {
	return strings.HasPrefix(src, "orca.")
}

func IsMiraSource(src string) bool {
	return strings.HasPrefix(src, "mira.")
}

func IsKettuSource(src string) bool {
	return strings.HasPrefix(src, "kettu.")
}

func IsHostedSource(src string) bool {
	return IsT3Source(src) || IsOrcaSource(src) || IsMiraSource(src) || IsKettuSource(src)
}

// TokenBreakdown stores the 6-field identity token accounting:
// Total == Input + Output + CacheRead + CacheWrite + Reasoning (when from transcript).
type TokenBreakdown struct {
	Total      int64 `json:"tokens"`
	Input      int64 `json:"inputTokens"`
	Output     int64 `json:"outputTokens"`
	CacheRead  int64 `json:"cacheReadTokens"`
	CacheWrite int64 `json:"cacheWriteTokens"`
	Reasoning  int64 `json:"reasoningTokens"`
}

// OrcaSwitchEvent represents one engine/harness switch recorded inside an Orca logical session.
type OrcaSwitchEvent struct {
	Fence     int    `json:"fence,omitempty"`
	At        string `json:"at,omitempty"`
	AtMS      int64  `json:"-"`
	FromAgent string `json:"fromAgent"`
	ToAgent   string `json:"toAgent"`
	ToModel   string `json:"toModel,omitempty"`
}

// Session is the canonical unified model across all AI client adapters.
type Session struct {
	Source          string         `json:"source"`
	Engine          string         `json:"engine,omitempty"`
	Host            string         `json:"host,omitempty"`
	SessionID       string         `json:"sessionId"`
	IsSubagent      bool           `json:"isSubagent"`
	IsSynthetic     bool           `json:"isSynthetic"`
	ParentSessionID string         `json:"parentSessionId,omitempty"`
	Title           string         `json:"title"`
	NativeTitle     string         `json:"nativeTitle,omitempty"`
	HasTitle        bool           `json:"-"`
	WorkspacePath   string         `json:"workspacePath"`
	LastActivity    time.Time      `json:"lastActivity"` // Zero means unknown (matches .NET DateTime.MinValue)
	Model           string         `json:"model"`
	HasModel        bool           `json:"-"`
	Status          string         `json:"status"`
	IsDeleted       bool           `json:"isDeleted"`
	Tokens          TokenBreakdown `json:"tokenBreakdown"`
	TokenSource     string         `json:"tokenSource"` // "transcript" | "used_fallback"
	Credits         *float64       `json:"credits"`
	ActualCredits   *float64       `json:"actualCredits"`
	Requests        int64          `json:"requests"`
	Turns           int64          `json:"turns"`
	TranscriptPath  string         `json:"transcriptPath"`
	ResumeCommand   string         `json:"resumeCommand"`

	// Host-adoption & Orca logical-chain metadata
	AdoptedFrom      string            `json:"adoptedFrom,omitempty"`
	OrcaSessionID    string            `json:"orcaSessionId,omitempty"`
	OrcaTitle        string            `json:"-"`
	OrcaActive       bool              `json:"orcaActive,omitempty"`
	OrcaRewound      bool              `json:"orcaRewound,omitempty"`
	OrcaSegmentCount int               `json:"orcaSegmentCount,omitempty"`
	OrcaSwitches     []OrcaSwitchEvent `json:"orcaSwitches,omitempty"`

	// Kettu logical-session metadata
	KettuSessionID string `json:"kettuSessionId,omitempty"`
	KettuTitle     string `json:"-"`
	KettuActive    bool   `json:"kettuActive,omitempty"`

	// Source-specific fields (also serialized cleanly into extra_json in SQLite cache)
	Lane           string `json:"lane,omitempty"`           // Codex: Codex | OMX
	ThreadName     string `json:"threadName,omitempty"`     // Codex raw thread name
	HasThreadName  bool   `json:"-"`                        // Codex nullable distinction
	GitBranch      string `json:"gitBranch,omitempty"`      // Claude
	HasGitBranch   bool   `json:"-"`                        // Claude nullable
	Mode           string `json:"mode,omitempty"`           // Claude / WorkBuddy
	HasMode        bool   `json:"-"`                        // Claude nullable
	MessageCount   *int64 `json:"messageCount,omitempty"`   // Claude
	RoutingName    string `json:"routingName,omitempty"`    // Claude
	Type           string `json:"type,omitempty"`           // WorkBuddy: 任务 | 空间
	SourceMode     string `json:"sourceMode,omitempty"`     // WorkBuddy
	PermissionMode string `json:"permissionMode,omitempty"` // WorkBuddy
}

// SourceHealth represents the 3-state source detection contract.
type SourceHealth struct {
	Source      string
	Label       string
	DataDir     string
	Exists      bool
	RecordCount int
}

// QuerySpec is the unified query specification shared by CLI and future Web API.
type QuerySpec struct {
	Sources               []string
	Engines               []string
	Hosts                 []string
	Global                bool
	IncludeSubdirectories bool
	WorkspacePath         string
	Query                 string // -q: fuzzy match SessionID / Title / WorkspacePath
	TitleLike             string // -t: fuzzy match Title
	SessionID             string // -s: exact -> substring -> short-id lookup
	TypeFilter            string // -Type: 任务 | 空间 (WorkBuddy)
	WithinStart           *time.Time
	WithinEnd             *time.Time
	MainOnly              bool   // --main-only: exclude subagents
	SortBy                string // LastActivity | WorkspacePath | Tokens | Credits
	Limit                 int    // 0 means unlimited (for JSON export); screen cap applied by caller
	Offset                int
	NoCache               bool
}

// QueryResult holds filtered sessions plus pre-limit total matched count.
type QueryResult struct {
	Sessions             []Session
	MatchedCount         int
	TokenFallbackWarning bool
	CacheHits            int
	CacheUpdated         int
}

// FormatListSessionID implements the canonical v1.7.1+ list short ID rule:
// - Full or len <= 12: original ID
// - agent-<rest>: "ag-" + first 6 chars of <rest>
// - regular: first 8 chars
func FormatListSessionID(id string, full bool) string {
	if id == "" {
		return ""
	}
	if full || len(id) <= 12 {
		return id
	}
	if len(id) >= 6 && strings.EqualFold(id[:6], "agent-") {
		rest := id[6:]
		if len(rest) > 6 {
			rest = rest[:6]
		}
		return "ag-" + rest
	}
	if len(id) > 8 && strings.EqualFold(id[:8], "session_") {
		rest := id[8:]
		if len(rest) > 8 {
			rest = rest[:8]
		}
		return rest
	}
	if len(id) > 5 && strings.EqualFold(id[:5], "conv-") {
		rest := id[5:]
		if len(rest) > 8 {
			rest = rest[:8]
		}
		return rest
	}
	return id[:8]
}

// DisplayModel converts WorkBuddy "custom-local:<name>" into "BYOK:<name>" for UI views.
func DisplayModel(raw string) string {
	if strings.HasPrefix(raw, "custom-local:") {
		return "BYOK:" + raw[len("custom-local:"):]
	}
	return raw
}

// NormalizeWindowsPath unifies '/' to '\' on Windows without altering path semantics.
func NormalizeWindowsPath(p string) string {
	if p == "" {
		return ""
	}
	return strings.ReplaceAll(p, "/", `\`)
}
