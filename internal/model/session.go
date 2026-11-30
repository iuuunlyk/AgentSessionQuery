package model

import (
	"strings"
	"time"
)

const (
	SourceCodex       = "codex"
	SourceClaude      = "claude"
	SourceWorkBuddy   = "workbuddy"
	SourceAgy         = "agy"         // query selector: antigravity + t3-agy
	SourceAntigravity = "antigravity" // native Antigravity CLI
	SourceT3          = "t3"          // query selector: all T3-managed sessions
	SourceT3Agy       = "t3-agy"      // T3 Code -> Antigravity
	SourceT3Claude    = "t3-claude"   // T3 Code -> Claude Code
	SourceT3Codex     = "t3-codex"    // T3 Code -> Codex
	SourceCodeBuddy   = "codebuddy"   // native CodeBuddy CLI (and family query selector)
	SourceT3CB        = "t3-cb"       // T3 Code -> CodeBuddy
	SourceGemini      = "gemini"
	SourceAll         = "all"
)

func IsAgyFamily(src string) bool {
	return src == SourceAgy || src == SourceAntigravity || src == SourceT3Agy
}

func IsClaudeFamily(src string) bool {
	return src == SourceClaude || src == SourceT3Claude
}

func IsCodexFamily(src string) bool {
	return src == SourceCodex || src == SourceT3Codex
}

func IsCodeBuddyFamily(src string) bool {
	return src == SourceCodeBuddy || src == SourceT3CB
}

func IsT3Source(src string) bool {
	return strings.HasPrefix(src, "t3-")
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
	SessionID       string         `json:"sessionId"`
	IsSubagent      bool           `json:"isSubagent"`
	IsSynthetic     bool           `json:"isSynthetic"`
	ParentSessionID string         `json:"parentSessionId,omitempty"`
	Title           string         `json:"title"`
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
	Global                bool
	IncludeSubdirectories bool
	WorkspacePath         string
	Query                 string // -q: fuzzy match SessionID / Title / WorkspacePath
	TitleLike             string // -t: fuzzy match Title
	SessionID             string // -s: exact -> substring -> short-id lookup
	TypeFilter            string // -Type: 任务 | 空间 (WorkBuddy)
	WithinStart           *time.Time
	WithinEnd             *time.Time
	MainOnly              bool // --main-only: exclude subagents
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
