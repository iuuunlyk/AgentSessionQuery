package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
	"github.com/mattn/go-isatty"
	"golang.org/x/sys/windows"
)

const ScreenLimit = 200

const (
	ansiCyan     = "\x1b[36m"
	ansiDarkGray = "\x1b[90m"
	ansiReset    = "\x1b[0m"
)

func isTerminal(w io.Writer) bool {
	if f, ok := w.(*os.File); ok {
		return isatty.IsTerminal(f.Fd()) || isatty.IsCygwinTerminal(f.Fd())
	}
	return false
}

func consoleWidth() int {
	h, err := windows.GetStdHandle(windows.STD_OUTPUT_HANDLE)
	if err == nil && h != 0 && h != windows.InvalidHandle {
		var info windows.ConsoleScreenBufferInfo
		if err := windows.GetConsoleScreenBufferInfo(h, &info); err == nil {
			w := int(info.Window.Right-info.Window.Left) + 1
			if w >= 80 {
				return w
			}
			if w > 0 {
				return 80
			}
		}
	}
	return 120
}

// FormatIntComma formats int64 with thousands separators (e.g. 1234567 -> "1,234,567").
func FormatIntComma(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		if neg {
			return "-" + s
		}
		return s
	}
	var b strings.Builder
	rem := len(s) % 3
	if rem > 0 {
		b.WriteString(s[:rem])
		if len(s) > rem {
			b.WriteByte(',')
		}
	}
	for i := rem; i < len(s); i += 3 {
		if i > rem {
			b.WriteByte(',')
		}
		b.WriteString(s[i : i+3])
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// FormatFloatComma2 formats float64 with thousands separators and 2 decimals (e.g. 1234.5 -> "1,234.50").
func FormatFloatComma2(v float64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	rounded := math.Round(v*100) / 100
	intPart := int64(rounded)
	frac := int64(math.Round((rounded - float64(intPart)) * 100))
	if frac >= 100 {
		intPart++
		frac -= 100
	}
	out := fmt.Sprintf("%s.%02d", FormatIntComma(intPart), frac)
	if neg {
		return "-" + out
	}
	return out
}

// FormatCreditsDisplay reproduces the exact v1.7.0+ display rule for WorkBuddy credits:
// - Actual: nil -> "-", non-nil -> N2
// - Display: non-nil -> N2; nil && !IsSynthetic && ActualCredits != nil -> "0.00"; else "-"
func FormatCreditsDisplay(s model.Session, actual bool) string {
	if actual {
		if s.ActualCredits != nil {
			return FormatFloatComma2(*s.ActualCredits)
		}
		return "-"
	}
	if s.Credits != nil {
		return FormatFloatComma2(*s.Credits)
	}
	if !s.IsSynthetic && s.ActualCredits != nil {
		return "0.00"
	}
	return "-"
}

func formatTime(t time.Time, layout string) string {
	if t.IsZero() {
		return "0001-01-01 00:00:00"[:len(layout)]
	}
	return t.Format(layout)
}

func writeResultCount(w io.Writer, count, matchedCount int) {
	if count <= 0 {
		return
	}
	base := fmt.Sprintf("共 %d 条会话，本次列出 %d 条", matchedCount, count)
	if matchedCount > count {
		if matchedCount > ScreenLimit {
			base += fmt.Sprintf("（屏幕单次最多 %d 条，用 -AsJson 导出全部）", ScreenLimit)
		} else {
			base += fmt.Sprintf("（参数 '-n %d' 可显示全）", matchedCount)
		}
	}
	if isTerminal(w) {
		fmt.Fprintf(w, "%s>>>>>>>>%s %s %s<<<<<<<<%s\n", ansiCyan, ansiReset, base, ansiCyan, ansiReset)
	} else {
		fmt.Fprintf(w, ">>>>>>>> %s <<<<<<<<\n", base)
	}
}

func writeTokenFallbackWarning(w io.Writer, detected bool) {
	if !detected {
		return
	}
	const msg = "WARNING: 当前结果中部分 WorkBuddy 会话未找到 transcript，Tokens 已退化到 session_usage.used 兜底口径（仅供量级参考，非精确值）。"
	if isTerminal(w) {
		fmt.Fprintf(w, "%s%s%s\n", ansiDarkGray, msg, ansiReset)
	} else {
		fmt.Fprintln(w, msg)
	}
}

func utcOffsetLabel(t time.Time) string {
	_, offset := t.Zone()
	sign := "+"
	if offset < 0 {
		sign = "-"
		offset = -offset
	}
	hours := offset / 3600
	minutes := (offset % 3600) / 60
	if minutes == 0 {
		return fmt.Sprintf("UTC%s%d", sign, hours)
	}
	return fmt.Sprintf("UTC%s%d:%02d", sign, hours, minutes)
}

func writeElapsed(w io.Writer, elapsed time.Duration) {
	totalMs := elapsed.Milliseconds()
	line := fmt.Sprintf("本次查询耗时 %.3f秒", float64(totalMs)/1000.0)
	if totalMs > 60000 {
		mins := totalMs / 60000
		rem := totalMs % 60000
		secs := rem / 1000
		ms := rem % 1000
		line += fmt.Sprintf("（%d分%d秒%d毫秒）", mins, secs, ms)
	}
	now := time.Now()
	line += fmt.Sprintf(" | 查询时间: %s (%s)", now.Format("2006-01-02 15:04:05"), utcOffsetLabel(now))
	fmt.Fprintln(w, line)
}

// ---------- JSON Contract Rendering (v1.7.5 field parity) ----------

func strPtrIf(has bool, v string) *string {
	if !has {
		return nil
	}
	cp := v
	return &cp
}

type codexJSONRow struct {
	Source           string  `json:"Source"`
	Engine           string  `json:"Engine"`
	Host             string  `json:"Host"`
	Lane             string  `json:"Lane"`
	SessionId        string  `json:"SessionId"`
	Title            *string `json:"Title"`
	NativeTitle      string  `json:"NativeTitle,omitempty"`
	ThreadName       *string `json:"ThreadName"`
	LastActivity     string  `json:"LastActivity"`
	WorkspacePath    string  `json:"WorkspacePath"`
	Model            *string `json:"Model"`
	Status           string  `json:"Status,omitempty"`
	AdoptedFrom      string  `json:"AdoptedFrom,omitempty"`
	Tokens           int64   `json:"Tokens"`
	InputTokens      int64   `json:"InputTokens"`
	OutputTokens     int64   `json:"OutputTokens"`
	CacheReadTokens  int64   `json:"CacheReadTokens"`
	CacheWriteTokens int64   `json:"CacheWriteTokens"`
	ReasoningTokens  int64   `json:"ReasoningTokens"`
	TranscriptPath   string  `json:"TranscriptPath"`
	ResumeCommand    string  `json:"ResumeCommand"`
}

type claudeJSONRow struct {
	Source           string  `json:"Source"`
	Engine           string  `json:"Engine"`
	Host             string  `json:"Host"`
	SessionId        string  `json:"SessionId"`
	Title            *string `json:"Title"`
	NativeTitle      string  `json:"NativeTitle,omitempty"`
	WorkspacePath    string  `json:"WorkspacePath"`
	GitBranch        *string `json:"GitBranch"`
	Mode             *string `json:"Mode"`
	LastActivity     string  `json:"LastActivity"`
	MessageCount     *int64  `json:"MessageCount"`
	RoutingName      string  `json:"RoutingName"`
	Model            *string `json:"Model"`
	Status           string  `json:"Status,omitempty"`
	AdoptedFrom      string  `json:"AdoptedFrom,omitempty"`
	Tokens           int64   `json:"Tokens"`
	InputTokens      int64   `json:"InputTokens"`
	OutputTokens     int64   `json:"OutputTokens"`
	CacheReadTokens  int64   `json:"CacheReadTokens"`
	CacheWriteTokens int64   `json:"CacheWriteTokens"`
	ReasoningTokens  int64   `json:"ReasoningTokens"`
	TranscriptPath   string  `json:"TranscriptPath"`
	ResumeCommand    *string `json:"ResumeCommand"`
}

type workbuddyJSONRow struct {
	Engine           string   `json:"Engine"`
	Host             string   `json:"Host"`
	SessionId        string   `json:"SessionId"`
	Type             string   `json:"Type"`
	Title            string   `json:"Title"`
	NativeTitle      string   `json:"NativeTitle,omitempty"`
	WorkspacePath    string   `json:"WorkspacePath"`
	Model            *string  `json:"Model"`
	Tokens           int64    `json:"Tokens"`
	TokenSource      string   `json:"TokenSource"`
	InputTokens      int64    `json:"InputTokens"`
	OutputTokens     int64    `json:"OutputTokens"`
	CacheReadTokens  int64    `json:"CacheReadTokens"`
	CacheWriteTokens int64    `json:"CacheWriteTokens"`
	ReasoningTokens  int64    `json:"ReasoningTokens"`
	Credits          *float64 `json:"Credits"`
	ActualCredits    *float64 `json:"ActualCredits"`
	Requests         int64    `json:"Requests"`
	Turns            int64    `json:"Turns"`
	LastActivity     string   `json:"LastActivity"`
	Mode             string   `json:"Mode"`
	SourceMode       string   `json:"SourceMode"`
	PermissionMode   string   `json:"PermissionMode"`
	Status           string   `json:"Status"`
}

type agyJSONRow struct {
	Source           string  `json:"Source"`
	Engine           string  `json:"Engine"`
	Host             string  `json:"Host"`
	SessionId        string  `json:"SessionId"`
	Title            string  `json:"Title"`
	NativeTitle      string  `json:"NativeTitle,omitempty"`
	WorkspacePath    string  `json:"WorkspacePath"`
	Model            *string `json:"Model"`
	Status           string  `json:"Status"`
	AdoptedFrom      string  `json:"AdoptedFrom,omitempty"`
	LastActivity     string  `json:"LastActivity"`
	Tokens           int64   `json:"Tokens"`
	InputTokens      int64   `json:"InputTokens"`
	OutputTokens     int64   `json:"OutputTokens"`
	CacheReadTokens  int64   `json:"CacheReadTokens"`
	CacheWriteTokens int64   `json:"CacheWriteTokens"`
	ReasoningTokens  int64   `json:"ReasoningTokens"`
	Requests         int64   `json:"Requests"`
	Turns            int64   `json:"Turns"`
	IsSubagent       bool    `json:"IsSubagent"`
	ParentSessionId  string  `json:"ParentSessionId,omitempty"`
	TranscriptPath   string  `json:"TranscriptPath"`
}

type codebuddyJSONRow struct {
	Source           string   `json:"Source"`
	Engine           string   `json:"Engine"`
	Host             string   `json:"Host"`
	SessionId        string   `json:"SessionId"`
	Title            string   `json:"Title"`
	NativeTitle      string   `json:"NativeTitle,omitempty"`
	WorkspacePath    string   `json:"WorkspacePath"`
	Model            *string  `json:"Model"`
	Status           string   `json:"Status"`
	AdoptedFrom      string   `json:"AdoptedFrom,omitempty"`
	LastActivity     string   `json:"LastActivity"`
	Tokens           int64    `json:"Tokens"`
	InputTokens      int64    `json:"InputTokens"`
	OutputTokens     int64    `json:"OutputTokens"`
	CacheReadTokens  int64    `json:"CacheReadTokens"`
	CacheWriteTokens int64    `json:"CacheWriteTokens"`
	ReasoningTokens  int64    `json:"ReasoningTokens"`
	Credits          *float64 `json:"Credits"`
	Requests         int64    `json:"Requests"`
	Turns            int64    `json:"Turns"`
	IsSubagent       bool     `json:"IsSubagent"`
	ParentSessionId  string   `json:"ParentSessionId,omitempty"`
	TranscriptPath   string   `json:"TranscriptPath"`
	ResumeCommand    *string  `json:"ResumeCommand"`
}

type geminiJSONRow struct {
	Engine           string  `json:"Engine"`
	Host             string  `json:"Host"`
	SessionId        string  `json:"SessionId"`
	Title            string  `json:"Title"`
	NativeTitle      string  `json:"NativeTitle,omitempty"`
	WorkspacePath    string  `json:"WorkspacePath"`
	Model            *string `json:"Model"`
	LastActivity     string  `json:"LastActivity"`
	Tokens           int64   `json:"Tokens"`
	InputTokens      int64   `json:"InputTokens"`
	OutputTokens     int64   `json:"OutputTokens"`
	CacheReadTokens  int64   `json:"CacheReadTokens"`
	CacheWriteTokens int64   `json:"CacheWriteTokens"`
	ReasoningTokens  int64   `json:"ReasoningTokens"`
	Requests         int64   `json:"Requests"`
	Turns            int64   `json:"Turns"`
	IsSubagent       bool    `json:"IsSubagent"`
	TranscriptPath   string  `json:"TranscriptPath"`
}

type kimiJSONRow struct {
	Source           string  `json:"Source"`
	Engine           string  `json:"Engine"`
	Host             string  `json:"Host"`
	SessionId        string  `json:"SessionId"`
	Title            string  `json:"Title"`
	NativeTitle      string  `json:"NativeTitle,omitempty"`
	WorkspacePath    string  `json:"WorkspacePath"`
	Model            *string `json:"Model"`
	Status           string  `json:"Status"`
	AdoptedFrom      string  `json:"AdoptedFrom,omitempty"`
	LastActivity     string  `json:"LastActivity"`
	Tokens           int64   `json:"Tokens"`
	InputTokens      int64   `json:"InputTokens"`
	OutputTokens     int64   `json:"OutputTokens"`
	CacheReadTokens  int64   `json:"CacheReadTokens"`
	CacheWriteTokens int64   `json:"CacheWriteTokens"`
	ReasoningTokens  int64   `json:"ReasoningTokens"`
	Requests         int64   `json:"Requests"`
	Turns            int64   `json:"Turns"`
	IsSubagent       bool    `json:"IsSubagent"`
	ParentSessionId  string  `json:"ParentSessionId,omitempty"`
	TranscriptPath   string  `json:"TranscriptPath"`
	ResumeCommand    *string `json:"ResumeCommand"`
}

type allJSONRow struct {
	Source           string   `json:"Source"`
	Engine           string   `json:"Engine"`
	Host             string   `json:"Host"`
	SessionId        string   `json:"SessionId"`
	Title            string   `json:"Title"`
	NativeTitle      string   `json:"NativeTitle,omitempty"`
	WorkspacePath    string   `json:"WorkspacePath"`
	Model            string   `json:"Model"`
	LastActivity     string   `json:"LastActivity"`
	Tokens           int64    `json:"Tokens"`
	InputTokens      int64    `json:"InputTokens"`
	OutputTokens     int64    `json:"OutputTokens"`
	CacheReadTokens  int64    `json:"CacheReadTokens"`
	CacheWriteTokens int64    `json:"CacheWriteTokens"`
	ReasoningTokens  int64    `json:"ReasoningTokens"`
	Credits          *float64 `json:"Credits"`
	ActualCredits    *float64 `json:"ActualCredits"`
	Requests         int64    `json:"Requests"`
	Turns            int64    `json:"Turns"`
	Status           string   `json:"Status"`
	AdoptedFrom      string   `json:"AdoptedFrom,omitempty"`
	IsSubagent       bool     `json:"IsSubagent"`
	ParentSessionId  string   `json:"ParentSessionId,omitempty"`
	TranscriptPath   string   `json:"TranscriptPath"`
	ResumeCommand    string   `json:"ResumeCommand"`
}

func RenderJSON(w io.Writer, source string, sessions []model.Session) error {
	var payload any
	switch {
	case model.IsCodexFamily(source):
		rows := make([]codexJSONRow, 0, len(sessions))
		for _, s := range sessions {
			rows = append(rows, codexJSONRow{
				Source:           s.Source,
				Engine:           model.SessionEngine(s),
				Host:             model.SessionHost(s),
				Lane:             s.Lane,
				SessionId:        s.SessionID,
				Title:            strPtrIf(s.HasTitle, s.Title),
				NativeTitle:      s.NativeTitle,
				ThreadName:       strPtrIf(s.HasThreadName, s.ThreadName),
				LastActivity:     formatTime(s.LastActivity, "2006-01-02 15:04:05"),
				WorkspacePath:    s.WorkspacePath,
				Model:            strPtrIf(s.HasModel, s.Model),
				Status:           s.Status,
				AdoptedFrom:      s.AdoptedFrom,
				Tokens:           s.Tokens.Total,
				InputTokens:      s.Tokens.Input,
				OutputTokens:     s.Tokens.Output,
				CacheReadTokens:  s.Tokens.CacheRead,
				CacheWriteTokens: s.Tokens.CacheWrite,
				ReasoningTokens:  s.Tokens.Reasoning,
				TranscriptPath:   s.TranscriptPath,
				ResumeCommand:    s.ResumeCommand,
			})
		}
		payload = rows
	case model.IsClaudeFamily(source):
		rows := make([]claudeJSONRow, 0, len(sessions))
		for _, s := range sessions {
			rows = append(rows, claudeJSONRow{
				Source:           s.Source,
				Engine:           model.SessionEngine(s),
				Host:             model.SessionHost(s),
				SessionId:        s.SessionID,
				Title:            strPtrIf(s.HasTitle, s.Title),
				NativeTitle:      s.NativeTitle,
				WorkspacePath:    s.WorkspacePath,
				GitBranch:        strPtrIf(s.HasGitBranch, s.GitBranch),
				Mode:             strPtrIf(s.HasMode, s.Mode),
				LastActivity:     formatTime(s.LastActivity, "2006-01-02 15:04:05"),
				MessageCount:     s.MessageCount,
				RoutingName:      s.RoutingName,
				Model:            strPtrIf(s.HasModel, s.Model),
				Status:           s.Status,
				AdoptedFrom:      s.AdoptedFrom,
				Tokens:           s.Tokens.Total,
				InputTokens:      s.Tokens.Input,
				OutputTokens:     s.Tokens.Output,
				CacheReadTokens:  s.Tokens.CacheRead,
				CacheWriteTokens: s.Tokens.CacheWrite,
				ReasoningTokens:  s.Tokens.Reasoning,
				TranscriptPath:   s.TranscriptPath,
				ResumeCommand:    strPtrIf(s.ResumeCommand != "", s.ResumeCommand),
			})
		}
		payload = rows
	case source == model.SourceWorkBuddy:
		rows := make([]workbuddyJSONRow, 0, len(sessions))
		for _, s := range sessions {
			rows = append(rows, workbuddyJSONRow{
				Engine:           model.SessionEngine(s),
				Host:             model.SessionHost(s),
				SessionId:        s.SessionID,
				Type:             s.Type,
				Title:            s.Title,
				NativeTitle:      s.NativeTitle,
				WorkspacePath:    s.WorkspacePath,
				Model:            strPtrIf(s.HasModel, s.Model),
				Tokens:           s.Tokens.Total,
				TokenSource:      s.TokenSource,
				InputTokens:      s.Tokens.Input,
				OutputTokens:     s.Tokens.Output,
				CacheReadTokens:  s.Tokens.CacheRead,
				CacheWriteTokens: s.Tokens.CacheWrite,
				ReasoningTokens:  s.Tokens.Reasoning,
				Credits:          s.Credits,
				ActualCredits:    s.ActualCredits,
				Requests:         s.Requests,
				Turns:            s.Turns,
				LastActivity:     formatTime(s.LastActivity, "2006-01-02 15:04:05"),
				Mode:             s.Mode,
				SourceMode:       s.SourceMode,
				PermissionMode:   s.PermissionMode,
				Status:           s.Status,
			})
		}
		payload = rows
	case model.IsAgyFamily(source):
		rows := make([]agyJSONRow, 0, len(sessions))
		for _, s := range sessions {
			rows = append(rows, agyJSONRow{
				Source:           s.Source,
				Engine:           model.SessionEngine(s),
				Host:             model.SessionHost(s),
				SessionId:        s.SessionID,
				Title:            s.Title,
				NativeTitle:      s.NativeTitle,
				WorkspacePath:    s.WorkspacePath,
				Model:            strPtrIf(s.HasModel, s.Model),
				Status:           s.Status,
				AdoptedFrom:      s.AdoptedFrom,
				LastActivity:     formatTime(s.LastActivity, "2006-01-02 15:04:05"),
				Tokens:           s.Tokens.Total,
				InputTokens:      s.Tokens.Input,
				OutputTokens:     s.Tokens.Output,
				CacheReadTokens:  s.Tokens.CacheRead,
				CacheWriteTokens: s.Tokens.CacheWrite,
				ReasoningTokens:  s.Tokens.Reasoning,
				Requests:         s.Requests,
				Turns:            s.Turns,
				IsSubagent:       s.IsSubagent,
				ParentSessionId:  s.ParentSessionID,
				TranscriptPath:   s.TranscriptPath,
			})
		}
		payload = rows
	case model.IsCodeBuddyFamily(source):
		rows := make([]codebuddyJSONRow, 0, len(sessions))
		for _, s := range sessions {
			rows = append(rows, codebuddyJSONRow{
				Source:           s.Source,
				Engine:           model.SessionEngine(s),
				Host:             model.SessionHost(s),
				SessionId:        s.SessionID,
				Title:            s.Title,
				NativeTitle:      s.NativeTitle,
				WorkspacePath:    s.WorkspacePath,
				Model:            strPtrIf(s.HasModel, s.Model),
				Status:           s.Status,
				AdoptedFrom:      s.AdoptedFrom,
				LastActivity:     formatTime(s.LastActivity, "2006-01-02 15:04:05"),
				Tokens:           s.Tokens.Total,
				InputTokens:      s.Tokens.Input,
				OutputTokens:     s.Tokens.Output,
				CacheReadTokens:  s.Tokens.CacheRead,
				CacheWriteTokens: s.Tokens.CacheWrite,
				ReasoningTokens:  s.Tokens.Reasoning,
				Credits:          s.Credits,
				Requests:         s.Requests,
				Turns:            s.Turns,
				IsSubagent:       s.IsSubagent,
				ParentSessionId:  s.ParentSessionID,
				TranscriptPath:   s.TranscriptPath,
				ResumeCommand:    strPtrIf(s.ResumeCommand != "", s.ResumeCommand),
			})
		}
		payload = rows
	case model.IsKimiFamily(source):
		rows := make([]kimiJSONRow, 0, len(sessions))
		for _, s := range sessions {
			rows = append(rows, kimiJSONRow{
				Source:           s.Source,
				Engine:           model.SessionEngine(s),
				Host:             model.SessionHost(s),
				SessionId:        s.SessionID,
				Title:            s.Title,
				NativeTitle:      s.NativeTitle,
				WorkspacePath:    s.WorkspacePath,
				Model:            strPtrIf(s.HasModel, s.Model),
				Status:           s.Status,
				AdoptedFrom:      s.AdoptedFrom,
				LastActivity:     formatTime(s.LastActivity, "2006-01-02 15:04:05"),
				Tokens:           s.Tokens.Total,
				InputTokens:      s.Tokens.Input,
				OutputTokens:     s.Tokens.Output,
				CacheReadTokens:  s.Tokens.CacheRead,
				CacheWriteTokens: s.Tokens.CacheWrite,
				ReasoningTokens:  s.Tokens.Reasoning,
				Requests:         s.Requests,
				Turns:            s.Turns,
				IsSubagent:       s.IsSubagent,
				ParentSessionId:  s.ParentSessionID,
				TranscriptPath:   s.TranscriptPath,
				ResumeCommand:    strPtrIf(s.ResumeCommand != "", s.ResumeCommand),
			})
		}
		payload = rows
	case source == model.SourceGemini:
		rows := make([]geminiJSONRow, 0, len(sessions))
		for _, s := range sessions {
			rows = append(rows, geminiJSONRow{
				Engine:           model.SessionEngine(s),
				Host:             model.SessionHost(s),
				SessionId:        s.SessionID,
				Title:            s.Title,
				NativeTitle:      s.NativeTitle,
				WorkspacePath:    s.WorkspacePath,
				Model:            strPtrIf(s.HasModel, s.Model),
				LastActivity:     formatTime(s.LastActivity, "2006-01-02 15:04:05"),
				Tokens:           s.Tokens.Total,
				InputTokens:      s.Tokens.Input,
				OutputTokens:     s.Tokens.Output,
				CacheReadTokens:  s.Tokens.CacheRead,
				CacheWriteTokens: s.Tokens.CacheWrite,
				ReasoningTokens:  s.Tokens.Reasoning,
				Requests:         s.Requests,
				Turns:            s.Turns,
				IsSubagent:       s.IsSubagent,
				TranscriptPath:   s.TranscriptPath,
			})
		}
		payload = rows
	default:
		rows := make([]allJSONRow, 0, len(sessions))
		for _, s := range sessions {
			rows = append(rows, allJSONRow{
				Source:           s.Source,
				Engine:           model.SessionEngine(s),
				Host:             model.SessionHost(s),
				SessionId:        s.SessionID,
				Title:            s.Title,
				NativeTitle:      s.NativeTitle,
				WorkspacePath:    s.WorkspacePath,
				Model:            s.Model,
				LastActivity:     formatTime(s.LastActivity, "2006-01-02 15:04:05"),
				Tokens:           s.Tokens.Total,
				InputTokens:      s.Tokens.Input,
				OutputTokens:     s.Tokens.Output,
				CacheReadTokens:  s.Tokens.CacheRead,
				CacheWriteTokens: s.Tokens.CacheWrite,
				ReasoningTokens:  s.Tokens.Reasoning,
				Credits:          s.Credits,
				ActualCredits:    s.ActualCredits,
				Requests:         s.Requests,
				Turns:            s.Turns,
				Status:           s.Status,
				AdoptedFrom:      s.AdoptedFrom,
				IsSubagent:       s.IsSubagent,
				ParentSessionId:  s.ParentSessionID,
				TranscriptPath:   s.TranscriptPath,
				ResumeCommand:    s.ResumeCommand,
			})
		}
		payload = rows
	}

	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(payload)
}

// ---------- Detail Rendering (-s / -c) ----------

func writeTitleLines(w io.Writer, s model.Session, showNativeTitle bool) {
	fmt.Fprintf(w, "%-17s %s\n", "Title:", s.Title)
	if strings.TrimSpace(s.NativeTitle) != "" && (showNativeTitle || s.NativeTitle != s.Title) {
		fmt.Fprintf(w, "%-17s %s\n", "NativeTitle:", s.NativeTitle)
	}
}

func writeDetailItem(w io.Writer, s model.Session, showSource, showNativeTitle bool) {
	fmt.Fprintln(w, strings.Repeat("-", 80))
	if showSource || model.IsAgyFamily(s.Source) || model.IsHostedSource(s.Source) || s.Source == model.SourceKimiDesktop {
		fmt.Fprintf(w, "%-17s %s\n", "Source:", s.Source)
	}
	if strings.TrimSpace(s.AdoptedFrom) != "" {
		fmt.Fprintf(w, "%-17s %s\n", "AdoptedFrom:", s.AdoptedFrom)
	}
	switch {
	case model.IsCodexFamily(s.Source):
		fmt.Fprintf(w, "%-17s %s\n", "Lane:", s.Lane)
		fmt.Fprintf(w, "%-17s %s\n", "SessionId:", s.SessionID)
		fmt.Fprintf(w, "%-17s %s\n", "LastActivity:", formatTime(s.LastActivity, "2006-01-02 15:04:05"))
		writeTitleLines(w, s, showNativeTitle)
		fmt.Fprintf(w, "%-17s %s\n", "WorkspacePath:", s.WorkspacePath)
		fmt.Fprintf(w, "%-17s %s\n", "Model:", model.DisplayModel(s.Model))
		if strings.TrimSpace(s.Status) != "" {
			fmt.Fprintf(w, "%-17s %s\n", "Status:", s.Status)
		}
		writeTokenTree(w, s.Tokens)
		fmt.Fprintf(w, "%-22s %15s\n", "Requests:", FormatIntComma(s.Requests))
		fmt.Fprintf(w, "%-22s %15s\n", "Turns:", FormatIntComma(s.Turns))
		fmt.Fprintf(w, "%-17s %s\n", "ResumeCommand:", s.ResumeCommand)
	case model.IsClaudeFamily(s.Source):
		fmt.Fprintf(w, "%-17s %s\n", "SessionId:", s.SessionID)
		fmt.Fprintf(w, "%-17s %s\n", "LastActivity:", formatTime(s.LastActivity, "2006-01-02 15:04:05"))
		writeTitleLines(w, s, showNativeTitle)
		fmt.Fprintf(w, "%-17s %s\n", "WorkspacePath:", s.WorkspacePath)
		fmt.Fprintf(w, "%-17s %s\n", "RoutingName:", s.RoutingName)
		fmt.Fprintf(w, "%-17s %s\n", "Model:", model.DisplayModel(s.Model))
		if strings.TrimSpace(s.Status) != "" {
			fmt.Fprintf(w, "%-17s %s\n", "Status:", s.Status)
		}
		writeTokenTree(w, s.Tokens)
		fmt.Fprintf(w, "%-22s %15s\n", "Requests:", FormatIntComma(s.Requests))
		fmt.Fprintf(w, "%-22s %15s\n", "Turns:", FormatIntComma(s.Turns))
		fmt.Fprintf(w, "%-17s %s\n", "GitBranch:", s.GitBranch)
		fmt.Fprintf(w, "%-17s %s\n", "Mode:", s.Mode)
		msgCnt := ""
		if s.MessageCount != nil {
			msgCnt = strconv.FormatInt(*s.MessageCount, 10)
		}
		fmt.Fprintf(w, "%-17s %s\n", "MessageCount:", msgCnt)
		fmt.Fprintf(w, "%-17s %s\n", "TranscriptPath:", s.TranscriptPath)
		fmt.Fprintf(w, "%-17s %s\n", "ResumeCommand:", s.ResumeCommand)
	case model.IsAgyFamily(s.Source):
		fmt.Fprintf(w, "%-17s %s\n", "SessionId:", s.SessionID)
		fmt.Fprintf(w, "%-17s %s\n", "LastActivity:", formatTime(s.LastActivity, "2006-01-02 15:04:05"))
		writeTitleLines(w, s, showNativeTitle)
		fmt.Fprintf(w, "%-17s %s\n", "WorkspacePath:", s.WorkspacePath)
		fmt.Fprintf(w, "%-17s %s\n", "Model:", model.DisplayModel(s.Model))
		fmt.Fprintf(w, "%-17s %s\n", "Status:", s.Status)
		writeTokenTree(w, s.Tokens)
		fmt.Fprintf(w, "%-22s %15s\n", "Requests:", FormatIntComma(s.Requests))
		fmt.Fprintf(w, "%-22s %15s\n", "Turns:", FormatIntComma(s.Turns))
		if s.ParentSessionID != "" {
			fmt.Fprintf(w, "%-17s %s\n", "ParentSessionId:", s.ParentSessionID)
		}
		fmt.Fprintf(w, "%-17s %s\n", "TranscriptPath:", s.TranscriptPath)
	case model.IsCodeBuddyFamily(s.Source):
		fmt.Fprintf(w, "%-17s %s\n", "SessionId:", s.SessionID)
		fmt.Fprintf(w, "%-17s %s\n", "LastActivity:", formatTime(s.LastActivity, "2006-01-02 15:04:05"))
		writeTitleLines(w, s, showNativeTitle)
		fmt.Fprintf(w, "%-17s %s\n", "WorkspacePath:", s.WorkspacePath)
		fmt.Fprintf(w, "%-17s %s\n", "Model:", model.DisplayModel(s.Model))
		if strings.TrimSpace(s.Status) != "" {
			fmt.Fprintf(w, "%-17s %s\n", "Status:", s.Status)
		}
		writeTokenTree(w, s.Tokens)
		if s.Credits != nil {
			fmt.Fprintf(w, "%-22s %15s\n", "Credits:", FormatCreditsDisplay(s, false))
		}
		fmt.Fprintf(w, "%-22s %15s\n", "Requests:", FormatIntComma(s.Requests))
		fmt.Fprintf(w, "%-22s %15s\n", "Turns:", FormatIntComma(s.Turns))
		if s.ParentSessionID != "" {
			fmt.Fprintf(w, "%-17s %s\n", "ParentSessionId:", s.ParentSessionID)
		}
		fmt.Fprintf(w, "%-17s %s\n", "TranscriptPath:", s.TranscriptPath)
		if s.ResumeCommand != "" {
			fmt.Fprintf(w, "%-17s %s\n", "ResumeCommand:", s.ResumeCommand)
		}
	case model.IsKimiFamily(s.Source):
		fmt.Fprintf(w, "%-17s %s\n", "SessionId:", s.SessionID)
		fmt.Fprintf(w, "%-17s %s\n", "LastActivity:", formatTime(s.LastActivity, "2006-01-02 15:04:05"))
		writeTitleLines(w, s, showNativeTitle)
		fmt.Fprintf(w, "%-17s %s\n", "WorkspacePath:", s.WorkspacePath)
		fmt.Fprintf(w, "%-17s %s\n", "Model:", model.DisplayModel(s.Model))
		if strings.TrimSpace(s.Status) != "" {
			fmt.Fprintf(w, "%-17s %s\n", "Status:", s.Status)
		}
		writeTokenTree(w, s.Tokens)
		fmt.Fprintf(w, "%-22s %15s\n", "Requests:", FormatIntComma(s.Requests))
		fmt.Fprintf(w, "%-22s %15s\n", "Turns:", FormatIntComma(s.Turns))
		if s.ParentSessionID != "" {
			fmt.Fprintf(w, "%-17s %s\n", "ParentSessionId:", s.ParentSessionID)
		}
		fmt.Fprintf(w, "%-17s %s\n", "TranscriptPath:", s.TranscriptPath)
		if s.ResumeCommand != "" {
			fmt.Fprintf(w, "%-17s %s\n", "ResumeCommand:", s.ResumeCommand)
		}
	case s.Source == model.SourceGemini:
		fmt.Fprintf(w, "%-17s %s\n", "SessionId:", s.SessionID)
		fmt.Fprintf(w, "%-17s %s\n", "LastActivity:", formatTime(s.LastActivity, "2006-01-02 15:04:05"))
		writeTitleLines(w, s, showNativeTitle)
		fmt.Fprintf(w, "%-17s %s\n", "WorkspacePath:", s.WorkspacePath)
		fmt.Fprintf(w, "%-17s %s\n", "Model:", model.DisplayModel(s.Model))
		writeTokenTree(w, s.Tokens)
		fmt.Fprintf(w, "%-22s %15s\n", "Requests:", FormatIntComma(s.Requests))
		fmt.Fprintf(w, "%-22s %15s\n", "Turns:", FormatIntComma(s.Turns))
		if s.ParentSessionID != "" {
			fmt.Fprintf(w, "%-17s %s\n", "ParentSessionId:", s.ParentSessionID)
		}
		fmt.Fprintf(w, "%-17s %s\n", "TranscriptPath:", s.TranscriptPath)
	default: // workbuddy
		fmt.Fprintf(w, "%-17s %s\n", "SessionId:", s.SessionID)
		fmt.Fprintf(w, "%-17s %s\n", "Type:", s.Type)
		fmt.Fprintf(w, "%-17s %s\n", "LastActivity:", formatTime(s.LastActivity, "2006-01-02 15:04:05"))
		writeTitleLines(w, s, showNativeTitle)
		fmt.Fprintf(w, "%-17s %s\n", "WorkspacePath:", s.WorkspacePath)
		fmt.Fprintf(w, "%-17s %s\n", "Model:", model.DisplayModel(s.Model))
		writeTokenTree(w, s.Tokens)
		fmt.Fprintf(w, "%-22s %15s\n", "Credits:", FormatCreditsDisplay(s, false))
		fmt.Fprintf(w, "%-22s %15s\n", "ActualCredits:", FormatCreditsDisplay(s, true))
		fmt.Fprintf(w, "%-22s %15s\n", "Requests:", FormatIntComma(s.Requests))
		fmt.Fprintf(w, "%-22s %15s\n", "Turns:", FormatIntComma(s.Turns))
		fmt.Fprintf(w, "%-17s %s\n", "Mode:", s.Mode)
		fmt.Fprintf(w, "%-17s %s\n", "SourceMode:", s.SourceMode)
		fmt.Fprintf(w, "%-17s %s\n", "PermissionMode:", s.PermissionMode)
		fmt.Fprintf(w, "%-17s %s\n", "Status:", s.Status)
	}
}

func writeTokenTree(w io.Writer, t model.TokenBreakdown) {
	fmt.Fprintf(w, "%-22s %15s\n", "Tokens:", FormatIntComma(t.Total))
	fmt.Fprintf(w, "%-22s %15s\n", "  ├─ InputTokens:", FormatIntComma(t.Input))
	fmt.Fprintf(w, "%-22s %15s\n", "  ├─ OutputTokens:", FormatIntComma(t.Output))
	fmt.Fprintf(w, "%-22s %15s\n", "  ├─ CacheReadTokens:", FormatIntComma(t.CacheRead))
	fmt.Fprintf(w, "%-22s %15s\n", "  ├─ CacheWriteTokens:", FormatIntComma(t.CacheWrite))
	fmt.Fprintf(w, "%-22s %15s\n", "  └─ ReasoningTokens:", FormatIntComma(t.Reasoning))
}

// ---------- Declarative Table Renderer ----------

type columnDef struct {
	header     string
	fixedWidth int // >0 for fixed width; 0 for adaptive; -1 for flex Title; -2 for flex WorkspacePath
	maxWidth   int
	minWidth   int
	alignRight bool
	mode       string // "end" | "middle"
	valueFn    func(s model.Session) string
}

func hasAnyNonDefaultSource(sessions []model.Session, defaultSource string) bool {
	for _, s := range sessions {
		if s.Source != defaultSource {
			return true
		}
	}
	return false
}

func buildColumns(opts *Options, sessions []model.Session) []columnDef {
	sourceCol := columnDef{
		header:   "Source",
		minWidth: 6,
		mode:     "end",
		valueFn:  func(s model.Session) string { return s.Source },
	}
	sidCol := columnDef{
		header:   "SessionId",
		minWidth: 9,
		mode:     "end",
		valueFn: func(s model.Session) string {
			return model.FormatListSessionID(s.SessionID, opts.FullSessionID)
		},
	}
	if !opts.FullSessionID {
		sidCol.fixedWidth = 9
	}

	titleCol := columnDef{
		header:     "Title",
		fixedWidth: -1,
		mode:       "end",
		valueFn:    func(s model.Session) string { return s.Title },
	}
	wsCol := columnDef{
		header:     "WorkspacePath",
		fixedWidth: -2,
		mode:       "middle",
		valueFn:    func(s model.Session) string { return s.WorkspacePath },
	}
	timeFullCol := columnDef{
		header:     "LastActivity",
		fixedWidth: 19,
		mode:       "end",
		valueFn:    func(s model.Session) string { return formatTime(s.LastActivity, "2006-01-02 15:04:05") },
	}
	tokensCol := columnDef{
		header:     "Tokens",
		alignRight: true,
		mode:       "end",
		valueFn:    func(s model.Session) string { return FormatIntComma(s.Tokens.Total) },
	}
	turnsCol := columnDef{
		header:     "Turns",
		alignRight: true,
		mode:       "end",
		valueFn:    func(s model.Session) string { return FormatIntComma(s.Turns) },
	}
	requestsCol := columnDef{
		header:     "Requests",
		alignRight: true,
		mode:       "end",
		valueFn:    func(s model.Session) string { return FormatIntComma(s.Requests) },
	}
	appendTitleCols := func(cols []columnDef) []columnDef {
		cols = append(cols, titleCol)
		if opts.NativeTitle {
			cols = append(cols, columnDef{
				header:   "NativeTitle",
				maxWidth: 32,
				mode:     "end",
				valueFn: func(s model.Session) string {
					if strings.TrimSpace(s.NativeTitle) == "" {
						return "-"
					}
					return s.NativeTitle
				},
			})
		}
		return cols
	}
	appendTurnReq := func(cols []columnDef) []columnDef {
		if opts.Turns {
			cols = append(cols, turnsCol)
		}
		if opts.Requests {
			cols = append(cols, requestsCol)
		}
		return cols
	}
	appendStatus := func(cols []columnDef, fixedWidth, maxWidth int) []columnDef {
		if opts.HideStatus {
			return cols
		}
		return append(cols, columnDef{
			header:     "Status",
			fixedWidth: fixedWidth,
			maxWidth:   maxWidth,
			mode:       "end",
			valueFn: func(s model.Session) string {
				if strings.TrimSpace(s.Status) == "" {
					return "-"
				}
				return s.Status
			},
		})
	}

	switch {
	case model.IsCodexFamily(opts.Source):
		var cols []columnDef
		if opts.Source != model.SourceCodex || hasAnyNonDefaultSource(sessions, model.SourceCodex) {
			cols = append(cols, sourceCol)
		}
		cols = append(cols,
			columnDef{header: "Lane", fixedWidth: 5, mode: "end", valueFn: func(s model.Session) string { return s.Lane }},
			sidCol,
			timeFullCol,
		)
		cols = appendTitleCols(cols)
		cols = append(cols, columnDef{header: "Model", maxWidth: 24, mode: "end", valueFn: func(s model.Session) string { return model.DisplayModel(s.Model) }})
		cols = appendStatus(cols, 0, 10)
		cols = append(cols, tokensCol)
		cols = appendTurnReq(cols)
		cols = append(cols, wsCol)
		return cols
	case model.IsClaudeFamily(opts.Source):
		var cols []columnDef
		if opts.Source != model.SourceClaude || hasAnyNonDefaultSource(sessions, model.SourceClaude) {
			cols = append(cols, sourceCol)
		}
		cols = append(cols, sidCol, timeFullCol)
		cols = appendTitleCols(cols)
		cols = append(cols, columnDef{header: "Model", maxWidth: 24, mode: "end", valueFn: func(s model.Session) string { return model.DisplayModel(s.Model) }})
		cols = appendStatus(cols, 0, 10)
		cols = append(cols, tokensCol)
		cols = appendTurnReq(cols)
		cols = append(cols, wsCol)
		return cols
	case opts.Source == model.SourceWorkBuddy:
		cols := []columnDef{
			{header: "Type", fixedWidth: 5, mode: "end", valueFn: func(s model.Session) string { return s.Type }},
			sidCol,
			timeFullCol,
		}
		cols = appendTitleCols(cols)
		cols = append(cols, columnDef{header: "Model", maxWidth: 20, mode: "end", valueFn: func(s model.Session) string { return model.DisplayModel(s.Model) }})
		cols = appendStatus(cols, 10, 0)
		if opts.Tokens {
			cols = append(cols, tokensCol)
		}
		if opts.Credits {
			cols = append(cols, columnDef{
				header:     "Credits",
				alignRight: true,
				mode:       "end",
				valueFn:    func(s model.Session) string { return FormatCreditsDisplay(s, false) },
			})
		}
		if opts.ActualCredits {
			cols = append(cols, columnDef{
				header:     "ACredits",
				alignRight: true,
				mode:       "end",
				valueFn:    func(s model.Session) string { return FormatCreditsDisplay(s, true) },
			})
		}
		cols = appendTurnReq(cols)
		cols = append(cols, wsCol)
		return cols
	case model.IsAgyFamily(opts.Source):
		cols := []columnDef{sourceCol, sidCol, timeFullCol}
		cols = appendTitleCols(cols)
		cols = append(cols, columnDef{header: "Model", maxWidth: 24, mode: "end", valueFn: func(s model.Session) string { return model.DisplayModel(s.Model) }})
		cols = appendStatus(cols, 0, 10)
		cols = append(cols, tokensCol)
		cols = appendTurnReq(cols)
		cols = append(cols, wsCol)
		return cols
	case model.IsCodeBuddyFamily(opts.Source):
		var cols []columnDef
		if opts.Source != model.SourceCodeBuddy || hasAnyNonDefaultSource(sessions, model.SourceCodeBuddy) {
			cols = append(cols, sourceCol)
		}
		cols = append(cols, sidCol, timeFullCol)
		cols = appendTitleCols(cols)
		cols = append(cols, columnDef{header: "Model", maxWidth: 24, mode: "end", valueFn: func(s model.Session) string { return model.DisplayModel(s.Model) }})
		cols = appendStatus(cols, 0, 10)
		cols = append(cols, tokensCol)
		if opts.Credits {
			cols = append(cols, columnDef{
				header:     "Credits",
				alignRight: true,
				mode:       "end",
				valueFn:    func(s model.Session) string { return FormatCreditsDisplay(s, false) },
			})
		}
		if opts.ActualCredits {
			cols = append(cols, columnDef{
				header:     "ACredits",
				alignRight: true,
				mode:       "end",
				valueFn:    func(s model.Session) string { return FormatCreditsDisplay(s, true) },
			})
		}
		cols = appendTurnReq(cols)
		cols = append(cols, wsCol)
		return cols
	case model.IsKimiFamily(opts.Source):
		var cols []columnDef
		if opts.Source != model.SourceKimi || hasAnyNonDefaultSource(sessions, model.SourceKimi) {
			cols = append(cols, sourceCol)
		}
		cols = append(cols, sidCol, timeFullCol)
		cols = appendTitleCols(cols)
		cols = append(cols, columnDef{header: "Model", maxWidth: 24, mode: "end", valueFn: func(s model.Session) string { return model.DisplayModel(s.Model) }})
		cols = appendStatus(cols, 0, 10)
		cols = append(cols, tokensCol)
		cols = appendTurnReq(cols)
		cols = append(cols, wsCol)
		return cols
	case opts.Source == model.SourceGemini:
		cols := []columnDef{sidCol, timeFullCol}
		cols = appendTitleCols(cols)
		cols = append(cols, columnDef{header: "Model", maxWidth: 24, mode: "end", valueFn: func(s model.Session) string { return model.DisplayModel(s.Model) }})
		cols = appendStatus(cols, 0, 10)
		cols = append(cols, tokensCol)
		cols = appendTurnReq(cols)
		cols = append(cols, wsCol)
		return cols
	default: // all & t3 (unified cross-source table)
		cols := []columnDef{sourceCol, sidCol, timeFullCol}
		cols = appendTitleCols(cols)
		cols = append(cols, columnDef{header: "Model", maxWidth: 22, mode: "end", valueFn: func(s model.Session) string { return model.DisplayModel(s.Model) }})
		cols = appendStatus(cols, 0, 10)
		cols = append(cols, tokensCol)
		if opts.Credits {
			cols = append(cols, columnDef{
				header:     "Credits",
				alignRight: true,
				mode:       "end",
				valueFn: func(s model.Session) string {
					if s.Source != model.SourceWorkBuddy && !model.IsCodeBuddyFamily(s.Source) {
						return "-"
					}
					return FormatCreditsDisplay(s, false)
				},
			})
		}
		if opts.ActualCredits {
			cols = append(cols, columnDef{
				header:     "ACredits",
				alignRight: true,
				mode:       "end",
				valueFn: func(s model.Session) string {
					if s.Source != model.SourceWorkBuddy && !model.IsCodeBuddyFamily(s.Source) {
						return "-"
					}
					return FormatCreditsDisplay(s, true)
				},
			})
		}
		cols = appendTurnReq(cols)
		cols = append(cols, wsCol)
		return cols
	}
}

func RenderTable(w io.Writer, opts *Options, sessions []model.Session, searchScope string, hasAnyQuery bool) {
	cols := buildColumns(opts, sessions)
	widths := make([]int, len(cols))

	// Precompute values for adaptive width calculation
	values := make([][]string, len(cols))
	fixedSum := len(cols) - 1 // spaces between columns
	titleIdx, wsIdx := -1, -1

	for ci, col := range cols {
		colVals := make([]string, len(sessions))
		for ri, s := range sessions {
			colVals[ri] = col.valueFn(s)
		}
		values[ci] = colVals

		switch {
		case col.fixedWidth > 0:
			widths[ci] = col.fixedWidth
			fixedSum += widths[ci]
		case col.fixedWidth == -1:
			titleIdx = ci
		case col.fixedWidth == -2:
			wsIdx = ci
		default:
			cw := ColumnWidth(col.header, colVals, col.maxWidth)
			if col.minWidth > 0 && cw < col.minWidth {
				cw = col.minWidth
			}
			widths[ci] = cw
			fixedSum += cw
		}
	}

	cWidth := consoleWidth()
	remaining := cWidth - fixedSum
	if remaining < 56 {
		remaining = 56
	}

	titleMax, titleMin, titleRatio := 32, 18, 0.35
	wsAdj := 0
	if model.IsClaudeFamily(opts.Source) {
		titleMax, titleMin, titleRatio = 40, 20, 0.45
		wsAdj = 2
	}

	titleW := int(math.Floor(float64(remaining) * titleRatio))
	if titleW > titleMax {
		titleW = titleMax
	}
	if titleW < titleMin {
		titleW = titleMin
	}
	wsW := remaining - titleW - wsAdj
	if wsW < 20 {
		wsW = 20
	}
	if titleIdx >= 0 {
		widths[titleIdx] = titleW
	}
	if wsIdx >= 0 {
		widths[wsIdx] = wsW
	}

	if hasAnyQuery {
		fmt.Fprintf(w, "检索范围: %s\n", searchScope)
	}

	headerCells := make([]string, len(cols))
	sepCells := make([]string, len(cols))
	for ci, col := range cols {
		headerCells[ci] = FormatCell(col.header, widths[ci], "end", col.alignRight)
		sepCells[ci] = strings.Repeat("-", widths[ci])
	}
	fmt.Fprintln(w, strings.Join(headerCells, " "))
	fmt.Fprintln(w, strings.Join(sepCells, " "))

	for ri := range sessions {
		rowCells := make([]string, len(cols))
		for ci, col := range cols {
			rowCells[ci] = FormatCell(values[ci][ri], widths[ci], col.mode, col.alignRight)
		}
		fmt.Fprintln(w, strings.Join(rowCells, " "))
	}
}
