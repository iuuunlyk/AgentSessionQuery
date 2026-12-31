package cli

import (
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
)

// KettuChain represents one Kettu logical session and all native provider segments linked to it.
type KettuChain struct {
	KettuSessionID string
	Title          string
	WorkspacePath  string
	CurrentEngine  string
	FirstActivity  time.Time
	LastActivity   time.Time
	TotalTokens    model.TokenBreakdown
	TotalCredits   *float64
	TotalRequests  int64
	TotalTurns     int64
	Segments       []model.Session
}

// BuildKettuChains groups main sessions sharing a matching KettuSessionID into chronological chains.
func BuildKettuChains(all []model.Session, query string) []KettuChain {
	target := strings.ToLower(strings.TrimSpace(query))
	if target == "" {
		return nil
	}

	var matched []model.Session
	for _, s := range all {
		if s.IsSubagent || s.KettuSessionID == "" {
			continue
		}
		if strings.ToLower(s.KettuSessionID) == target {
			matched = append(matched, s)
		}
	}
	if len(matched) == 0 {
		for _, s := range all {
			if s.IsSubagent || s.KettuSessionID == "" {
				continue
			}
			if strings.Contains(strings.ToLower(s.KettuSessionID), target) {
				matched = append(matched, s)
			}
		}
	}
	if len(matched) == 0 {
		return nil
	}

	byID := make(map[string][]model.Session)
	var order []string
	for _, s := range matched {
		if _, exists := byID[s.KettuSessionID]; !exists {
			order = append(order, s.KettuSessionID)
		}
		byID[s.KettuSessionID] = append(byID[s.KettuSessionID], s)
	}

	chains := make([]KettuChain, 0, len(order))
	for _, kid := range order {
		rawSegs := byID[kid]
		seenSID := make(map[string]bool, len(rawSegs))
		segs := make([]model.Session, 0, len(rawSegs))
		for _, s := range rawSegs {
			key := strings.ToLower(s.SessionID)
			if seenSID[key] {
				continue
			}
			seenSID[key] = true
			segs = append(segs, s)
		}
		sort.SliceStable(segs, func(i, j int) bool {
			if !segs[i].LastActivity.Equal(segs[j].LastActivity) {
				if segs[i].LastActivity.IsZero() {
					return false
				}
				if segs[j].LastActivity.IsZero() {
					return true
				}
				return segs[i].LastActivity.Before(segs[j].LastActivity)
			}
			return strings.ToLower(segs[i].SessionID) < strings.ToLower(segs[j].SessionID)
		})

		c := KettuChain{KettuSessionID: kid, Segments: segs}
		var sumCredits float64
		hasCredits := false
		for _, s := range segs {
			c.TotalTokens.Total += s.Tokens.Total
			c.TotalTokens.Input += s.Tokens.Input
			c.TotalTokens.Output += s.Tokens.Output
			c.TotalTokens.CacheRead += s.Tokens.CacheRead
			c.TotalTokens.CacheWrite += s.Tokens.CacheWrite
			c.TotalTokens.Reasoning += s.Tokens.Reasoning
			c.TotalRequests += s.Requests
			c.TotalTurns += s.Turns
			if s.Credits != nil {
				sumCredits += *s.Credits
				hasCredits = true
			}
			if !s.LastActivity.IsZero() {
				if c.FirstActivity.IsZero() || s.LastActivity.Before(c.FirstActivity) {
					c.FirstActivity = s.LastActivity
				}
				if c.LastActivity.IsZero() || s.LastActivity.After(c.LastActivity) {
					c.LastActivity = s.LastActivity
				}
			}
			if s.KettuTitle != "" {
				c.Title = s.KettuTitle
			}
			if s.KettuActive {
				if s.Title != "" {
					c.Title = firstNonEmptyStr(c.Title, s.Title)
				}
				if s.WorkspacePath != "" {
					c.WorkspacePath = s.WorkspacePath
				}
				c.CurrentEngine = model.SessionEngine(s)
			}
		}
		if hasCredits {
			v := sumCredits
			c.TotalCredits = &v
		}
		if c.Title == "" || c.WorkspacePath == "" || c.CurrentEngine == "" {
			for i := len(segs) - 1; i >= 0; i-- {
				if c.Title == "" && segs[i].Title != "" {
					c.Title = segs[i].Title
				}
				if c.WorkspacePath == "" && segs[i].WorkspacePath != "" {
					c.WorkspacePath = segs[i].WorkspacePath
				}
				if c.CurrentEngine == "" {
					c.CurrentEngine = model.SessionEngine(segs[i])
				}
			}
		}
		chains = append(chains, c)
	}

	sort.SliceStable(chains, func(i, j int) bool {
		if !chains[i].LastActivity.Equal(chains[j].LastActivity) {
			return chains[i].LastActivity.After(chains[j].LastActivity)
		}
		return chains[i].KettuSessionID < chains[j].KettuSessionID
	})
	return chains
}

func firstNonEmptyStr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func RenderKettuChains(w io.Writer, chains []KettuChain, fullSessionID bool) {
	st := newStyler(w)
	writeKV := func(label, val string) {
		fmt.Fprintf(w, "%s %s\n", st.key(fmt.Sprintf("%-17s", label)), val)
	}
	for ci, c := range chains {
		if ci > 0 {
			fmt.Fprintln(w)
		}
		fmt.Fprintln(w, st.muted(strings.Repeat("=", 80)))
		fmt.Fprintln(w, st.heading("Kettu 逻辑会话全链路汇总"))
		fmt.Fprintln(w, st.muted(strings.Repeat("-", 80)))
		writeKV("KettuSessionId:", st.accent(c.KettuSessionID))
		if c.Title != "" {
			writeKV("Title:", st.bold(c.Title))
		}
		if c.WorkspacePath != "" {
			writeKV("WorkspacePath:", c.WorkspacePath)
		}
		switchCount := 0
		for i := 1; i < len(c.Segments); i++ {
			if model.SessionEngine(c.Segments[i-1]) != model.SessionEngine(c.Segments[i]) {
				switchCount++
			}
		}
		summary := fmt.Sprintf("共 %d 个已关联原生段", len(c.Segments))
		if switchCount > 0 {
			summary += fmt.Sprintf("，%d 次引擎切换", switchCount)
		}
		if c.CurrentEngine != "" {
			writeKV("CurrentEngine:", fmt.Sprintf("%s（%s）", st.accent(c.CurrentEngine), summary))
		} else {
			writeKV("Summary:", summary)
		}
		if !c.FirstActivity.IsZero() && !c.LastActivity.IsZero() {
			writeKV("TimeRange:", fmt.Sprintf("%s %s %s",
				formatTime(c.FirstActivity, "2006-01-02 15:04:05"),
				st.muted("->"),
				formatTime(c.LastActivity, "2006-01-02 15:04:05"),
			))
		}
		fmt.Fprintf(w, "%s %s\n", st.key(fmt.Sprintf("%-22s", "TotalTokens:")), st.bold(fmt.Sprintf("%15s", FormatIntComma(c.TotalTokens.Total))))
		fmt.Fprintf(w, "%s %15s\n", st.muted(fmt.Sprintf("%-22s", "  ├─ InputTokens:")), FormatIntComma(c.TotalTokens.Input))
		fmt.Fprintf(w, "%s %15s\n", st.muted(fmt.Sprintf("%-22s", "  ├─ OutputTokens:")), FormatIntComma(c.TotalTokens.Output))
		fmt.Fprintf(w, "%s %15s\n", st.muted(fmt.Sprintf("%-22s", "  ├─ CacheReadTokens:")), FormatIntComma(c.TotalTokens.CacheRead))
		fmt.Fprintf(w, "%s %15s\n", st.muted(fmt.Sprintf("%-22s", "  ├─ CacheWriteTokens:")), FormatIntComma(c.TotalTokens.CacheWrite))
		fmt.Fprintf(w, "%s %15s\n", st.muted(fmt.Sprintf("%-22s", "  └─ ReasoningTokens:")), FormatIntComma(c.TotalTokens.Reasoning))
		if c.TotalCredits != nil {
			fmt.Fprintf(w, "%s %15s\n", st.key(fmt.Sprintf("%-22s", "TotalCredits:")), FormatFloatComma2(*c.TotalCredits))
		}
		fmt.Fprintf(w, "%s %15s\n", st.key(fmt.Sprintf("%-22s", "TotalRequests:")), FormatIntComma(c.TotalRequests))
		fmt.Fprintf(w, "%s %15s\n", st.key(fmt.Sprintf("%-22s", "TotalTurns:")), FormatIntComma(c.TotalTurns))
		fmt.Fprintln(w, st.muted(strings.Repeat("-", 80)))
		fmt.Fprintln(w, st.heading(fmt.Sprintf("链路时间线（按时间先后，共 %d 个原生段）:", len(c.Segments))))

		srcW, sidW, statusW, tokW := 10, 9, 6, 8
		for _, s := range c.Segments {
			if l := len(s.Source); l > srcW {
				srcW = l
			}
			sid := model.FormatListSessionID(s.SessionID, fullSessionID)
			if l := len(sid); l > sidW {
				sidW = l
			}
			stTxt := s.Status
			if stTxt == "" {
				stTxt = "-"
			}
			if l := len(stTxt); l > statusW {
				statusW = l
			}
			tk := FormatIntComma(s.Tokens.Total)
			if l := len(tk); l > tokW {
				tokW = l
			}
		}

		for i, s := range c.Segments {
			if i > 0 {
				prevEng := displaySwitchAgent(model.SessionEngine(c.Segments[i-1]))
				curEng := displaySwitchAgent(model.SessionEngine(s))
				if prevEng != curEng {
					fmt.Fprintln(w, st.warn(fmt.Sprintf("    --- 切换：%s -> %s ---", prevEng, curEng)))
				}
			}
			sid := model.FormatListSessionID(s.SessionID, fullSessionID)
			stTxt := s.Status
			if stTxt == "" {
				stTxt = "-"
			}
			mod := model.DisplayModel(s.Model)
			if mod == "" {
				mod = "-"
			}
			var tags []string
			if s.KettuActive {
				tags = append(tags, st.badge("[当前]"))
			}
			if s.OrcaSessionID != "" {
				tags = append(tags, st.muted("[含Orca关联]"))
			}
			if s.AdoptedFrom != "" {
				tags = append(tags, st.badge("["+s.AdoptedFrom+"]"))
			}
			tagStr := ""
			if len(tags) > 0 {
				tagStr = "  " + strings.Join(tags, " ")
			}
			srcCell := st.source(fmt.Sprintf("%-*s", srcW, s.Source))
			sidCell := fmt.Sprintf("%-*s", sidW, sid)
			timeCell := st.muted(formatTime(s.LastActivity, "2006-01-02 15:04:05"))
			statusCell := st.status(fmt.Sprintf("%-*s", statusW, stTxt))
			tokCell := fmt.Sprintf("%*s", tokW, FormatIntComma(s.Tokens.Total))
			if s.KettuActive {
				tokCell = st.bold(tokCell)
			}
			fmt.Fprintf(w, "%s %s  %s  %s  %s  %s  %s%s\n",
				st.muted(fmt.Sprintf("[%d]", i+1)),
				srcCell,
				sidCell,
				timeCell,
				statusCell,
				tokCell,
				mod,
				tagStr,
			)
		}
		fmt.Fprintln(w, st.muted(strings.Repeat("=", 80)))
	}
	fmt.Fprintln(w, st.muted("提示：运行 asq -s <段SessionId> -g 查看任意单段完整详情与恢复命令；仅含已有原生转录的段落，纯历史导入副本不重复计入。"))
}

type kettuChainSegmentJSON struct {
	Source           string   `json:"Source"`
	Engine           string   `json:"Engine"`
	Host             string   `json:"Host"`
	SessionId        string   `json:"SessionId"`
	Title            string   `json:"Title"`
	NativeTitle      string   `json:"NativeTitle,omitempty"`
	WorkspacePath    string   `json:"WorkspacePath"`
	Model            string   `json:"Model"`
	Status           string   `json:"Status"`
	AdoptedFrom      string   `json:"AdoptedFrom,omitempty"`
	OrcaSessionId    string   `json:"OrcaSessionId,omitempty"`
	KettuActive      bool     `json:"KettuActive"`
	LastActivity     string   `json:"LastActivity"`
	Tokens           int64    `json:"Tokens"`
	InputTokens      int64    `json:"InputTokens"`
	OutputTokens     int64    `json:"OutputTokens"`
	CacheReadTokens  int64    `json:"CacheReadTokens"`
	CacheWriteTokens int64    `json:"CacheWriteTokens"`
	ReasoningTokens  int64    `json:"ReasoningTokens"`
	Credits          *float64 `json:"Credits,omitempty"`
	Requests         int64    `json:"Requests"`
	Turns            int64    `json:"Turns"`
	TranscriptPath   string   `json:"TranscriptPath"`
	ResumeCommand    string   `json:"ResumeCommand,omitempty"`
}

type kettuChainJSON struct {
	KettuSessionId    string                  `json:"KettuSessionId"`
	Title             string                  `json:"Title"`
	WorkspacePath     string                  `json:"WorkspacePath"`
	CurrentEngine     string                  `json:"CurrentEngine"`
	SegmentCount      int                     `json:"SegmentCount"`
	EngineSwitchCount int                     `json:"EngineSwitchCount"`
	FirstActivity     string                  `json:"FirstActivity"`
	LastActivity      string                  `json:"LastActivity"`
	Tokens            int64                   `json:"Tokens"`
	InputTokens       int64                   `json:"InputTokens"`
	OutputTokens      int64                   `json:"OutputTokens"`
	CacheReadTokens   int64                   `json:"CacheReadTokens"`
	CacheWriteTokens  int64                   `json:"CacheWriteTokens"`
	ReasoningTokens   int64                   `json:"ReasoningTokens"`
	Credits           *float64                `json:"Credits,omitempty"`
	Requests          int64                   `json:"Requests"`
	Turns             int64                   `json:"Turns"`
	Segments          []kettuChainSegmentJSON `json:"Segments"`
}

func RenderKettuChainsJSON(w io.Writer, chains []KettuChain) error {
	out := make([]kettuChainJSON, 0, len(chains))
	for _, c := range chains {
		switchCount := 0
		for i := 1; i < len(c.Segments); i++ {
			if model.SessionEngine(c.Segments[i-1]) != model.SessionEngine(c.Segments[i]) {
				switchCount++
			}
		}
		segs := make([]kettuChainSegmentJSON, 0, len(c.Segments))
		for _, s := range c.Segments {
			segs = append(segs, kettuChainSegmentJSON{
				Source:           s.Source,
				Engine:           model.SessionEngine(s),
				Host:             model.SessionHost(s),
				SessionId:        s.SessionID,
				Title:            s.Title,
				NativeTitle:      s.NativeTitle,
				WorkspacePath:    s.WorkspacePath,
				Model:            s.Model,
				Status:           s.Status,
				AdoptedFrom:      s.AdoptedFrom,
				OrcaSessionId:    s.OrcaSessionID,
				KettuActive:      s.KettuActive,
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
				TranscriptPath:   s.TranscriptPath,
				ResumeCommand:    s.ResumeCommand,
			})
		}
		out = append(out, kettuChainJSON{
			KettuSessionId:    c.KettuSessionID,
			Title:             c.Title,
			WorkspacePath:     c.WorkspacePath,
			CurrentEngine:     c.CurrentEngine,
			SegmentCount:      len(c.Segments),
			EngineSwitchCount: switchCount,
			FirstActivity:     formatTime(c.FirstActivity, "2006-01-02 15:04:05"),
			LastActivity:      formatTime(c.LastActivity, "2006-01-02 15:04:05"),
			Tokens:            c.TotalTokens.Total,
			InputTokens:       c.TotalTokens.Input,
			OutputTokens:      c.TotalTokens.Output,
			CacheReadTokens:   c.TotalTokens.CacheRead,
			CacheWriteTokens:  c.TotalTokens.CacheWrite,
			ReasoningTokens:   c.TotalTokens.Reasoning,
			Credits:           c.TotalCredits,
			Requests:          c.TotalRequests,
			Turns:             c.TotalTurns,
			Segments:          segs,
		})
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(out)
}
