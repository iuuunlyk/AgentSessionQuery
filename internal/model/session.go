package model

import (
	"strings"
	"time"
)

const (
	SourceCodex       = "codex"
	SourceClaude      = "claude"
	SourceWorkBuddy   = "workbuddy"
	SourceAgy         = "agy"          // query selector: antigravity + agy-desktop + t3-agy + or-agy + mr-agy
	SourceAntigravity = "antigravity"  // native Antigravity CLI (query selector aliases to agy family)
	SourceAgyDesktop  = "agy-desktop"  // Antigravity Desktop App / IDE (~/.gemini/antigravity)
	SourceCodeBuddy   = "codebuddy"    // native CodeBuddy CLI (and family query selector)
	SourceKimi        = "kimi"         // native Kimi Code CLI (and family query selector)
	SourceKimiDesktop = "kimi-desktop" // Kimi Desktop App (Daimon embedded runtime)
	SourceGemini      = "gemini"

	SourceT3       = "t3"     // query selector: all T3-managed sessions
	SourceT3Agy    = "t3-agy" // T3 Code -> Antigravity
	SourceT3Claude = "t3-cld" // T3 Code -> Claude Code
	SourceT3Codex  = "t3-cdx" // T3 Code -> Codex
	SourceT3CB     = "t3-cdb" // T3 Code -> CodeBuddy
	SourceT3Kimi   = "t3-kim" // T3 Code -> Kimi Code (reserved)

	SourceOrca       = "orca"   // query selector: all Orca-managed sessions
	SourceOrcaAgy    = "or-agy" // Orca -> Antigravity
	SourceOrcaClaude = "or-cld" // Orca -> Claude Code
	SourceOrcaCodex  = "or-cdx" // Orca -> Codex
	SourceOrcaCB     = "or-cdb" // Orca -> CodeBuddy
	SourceOrcaKimi   = "or-kim" // Orca -> Kimi Code

	SourceMira       = "mira"   // query selector: all Mira-managed sessions
	SourceMiraAgy    = "mr-agy" // Mira -> Antigravity
	SourceMiraClaude = "mr-cld" // Mira -> Claude Code
	SourceMiraCodex  = "mr-cdx" // Mira -> Codex
	SourceMiraKimi   = "mr-kim" // Mira -> Kimi Code

	SourceAll = "all"

	// Canonical Engine values (dimension 1: underlying agent/CLI kernel)
	EngineCodex     = "codex"
	EngineClaude    = "claude"
	EngineWorkBuddy = "workbuddy"
	EngineCodeBuddy = "codebuddy"
	EngineAgy       = "agy"
	EngineKimi      = "kimi"
	EngineGemini    = "gemini"

	// Canonical Host values (dimension 2: launcher/surface runtime)
	HostCLI     = "cli"
	HostDesktop = "desktop"
	HostT3      = "t3"
	HostOrca    = "orca"
	HostMira    = "mira"
)

var (
	AllEngines = []string{
		EngineCodex, EngineClaude, EngineWorkBuddy, EngineCodeBuddy, EngineAgy, EngineKimi, EngineGemini,
	}
	AllHosts = []string{
		HostCLI, HostDesktop, HostT3, HostOrca, HostMira,
	}
	AllConcreteSources = []string{
		SourceCodex, SourceT3Codex, SourceOrcaCodex, SourceMiraCodex,
		SourceClaude, SourceT3Claude, SourceOrcaClaude, SourceMiraClaude,
		SourceWorkBuddy,
		SourceCodeBuddy, SourceT3CB, SourceOrcaCB,
		SourceAntigravity, SourceAgyDesktop, SourceT3Agy, SourceOrcaAgy, SourceMiraAgy,
		SourceKimi, SourceKimiDesktop, SourceT3Kimi, SourceOrcaKimi, SourceMiraKimi,
		SourceGemini,
	}
)

// SourceEngine derives the canonical Engine dimension from a concrete Source string.
func SourceEngine(src string) string {
	switch {
	case IsCodexFamily(src):
		return EngineCodex
	case IsClaudeFamily(src):
		return EngineClaude
	case src == SourceWorkBuddy:
		return EngineWorkBuddy
	case IsCodeBuddyFamily(src):
		return EngineCodeBuddy
	case IsAgyFamily(src):
		return EngineAgy
	case IsKimiFamily(src):
		return EngineKimi
	case src == SourceGemini:
		return EngineGemini
	default:
		return ""
	}
}

// SourceHost derives the canonical Host/surface dimension from a concrete Source string.
func SourceHost(src string) string {
	switch {
	case IsT3Source(src):
		return HostT3
	case IsOrcaSource(src):
		return HostOrca
	case IsMiraSource(src):
		return HostMira
	case src == SourceWorkBuddy || src == SourceAgyDesktop || src == SourceKimiDesktop:
		return HostDesktop
	case src == SourceCodex || src == SourceClaude || src == SourceCodeBuddy || src == SourceAntigravity || src == SourceKimi || src == SourceGemini:
		return HostCLI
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
	return src == SourceAgy || src == SourceAntigravity || src == SourceAgyDesktop || src == SourceT3Agy || src == SourceOrcaAgy || src == SourceMiraAgy
}

func IsClaudeFamily(src string) bool {
	return src == SourceClaude || src == SourceT3Claude || src == SourceOrcaClaude || src == SourceMiraClaude
}

func IsCodexFamily(src string) bool {
	return src == SourceCodex || src == SourceT3Codex || src == SourceOrcaCodex || src == SourceMiraCodex
}

func IsCodeBuddyFamily(src string) bool {
	return src == SourceCodeBuddy || src == SourceT3CB || src == SourceOrcaCB
}

func IsKimiFamily(src string) bool {
	return src == SourceKimi || src == SourceKimiDesktop || src == SourceT3Kimi || src == SourceOrcaKimi || src == SourceMiraKimi
}

func IsT3Source(src string) bool {
	return strings.HasPrefix(src, "t3-")
}

func IsOrcaSource(src string) bool {
	return strings.HasPrefix(src, "or-")
}

func IsMiraSource(src string) bool {
	return strings.HasPrefix(src, "mr-")
}

func IsHostedSource(src string) bool {
	return IsT3Source(src) || IsOrcaSource(src) || IsMiraSource(src)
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

	// Host-adoption metadata (non-empty when a native session was later adopted by a host like Orca)
	AdoptedFrom string `json:"adoptedFrom,omitempty"`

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
