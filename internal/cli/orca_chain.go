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

// OrcaChain represents one aggregated Orca logical session and all its underlying provider segments.
type OrcaChain struct {
	OrcaSessionID string
	Title         string
	WorkspacePath string
	CurrentEngine string
	FirstActivity time.Time
	LastActivity  time.Time
	TotalTokens   model.TokenBreakdown
	TotalCredits  *float64
	TotalRequests int64
	TotalTurns    int64
	Switches      []model.OrcaSwitchEvent
	Segments      []model.Session
}

func displaySwitchAgent(raw string) string {
	low := strings.ToLower(strings.TrimSpace(raw))
	if low == "antigravity" {
		return model.EngineAgy
	}
	return low
}

// BuildOrcaChains finds all main sessions matching query against OrcaSessionID
// (exact match first, then case-insensitive substring) and groups them into chronological chains.
func BuildOrcaChains(all []model.Session, query string) []OrcaChain {
	target := strings.ToLower(strings.TrimSpace(query))
	if target == "" {
		return nil
	}

	var matched []model.Session
	for _, s := range all {
		if s.IsSubagent || s.OrcaSessionID == "" {
			continue
		}
		if strings.ToLower(s.OrcaSessionID) == target {
			matched = append(matched, s)
		}
	}
	if len(matched) == 0 {
		for _, s := range all {
			if s.IsSubagent || s.OrcaSessionID == "" {
				continue
			}
			if strings.Contains(strings.ToLower(s.OrcaSessionID), target) {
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
		if _, exists := byID[s.OrcaSessionID]; !exists {
			order = append(order, s.OrcaSessionID)
		}
		byID[s.OrcaSessionID] = append(byID[s.OrcaSessionID], s)
	}

	chains := make([]OrcaChain, 0, len(order))
	for _, oid := range order {
		segs := byID[oid]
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

		c := OrcaChain{
			OrcaSessionID: oid,
			Segments:      segs,
		}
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
			if c.Title == "" && s.OrcaTitle != "" {
				c.Title = s.OrcaTitle
			}
			if s.OrcaActive {
				if s.Title != "" && c.Title == "" {
					c.Title = s.Title
				}
				if s.WorkspacePath != "" {
					c.WorkspacePath = s.WorkspacePath
				}
				c.CurrentEngine = model.SessionEngine(s)
			}
			if len(c.Switches) == 0 && len(s.OrcaSwitches) > 0 {
				c.Switches = append([]model.OrcaSwitchEvent(nil), s.OrcaSwitches...)
			}
		}
		if hasCredits {
			v := sumCredits
			c.TotalCredits = &v
		}
		if c.Title == "" {
			for i := len(segs) - 1; i >= 0; i-- {
				if segs[i].Title != "" {
					c.Title = segs[i].Title
					break
				}
			}
		}
		if c.WorkspacePath == "" {
			for i := len(segs) - 1; i >= 0; i-- {
				if segs[i].WorkspacePath != "" {
					c.WorkspacePath = segs[i].WorkspacePath
					break
				}
			}
		}
		if c.CurrentEngine == "" && len(segs) > 0 {
			c.CurrentEngine = model.SessionEngine(segs[len(segs)-1])
		}
		chains = append(chains, c)
	}

	sort.SliceStable(chains, func(i, j int) bool {
		if !chains[i].LastActivity.Equal(chains[j].LastActivity) {
			return chains[i].LastActivity.After(chains[j].LastActivity)
		}
		return chains[i].OrcaSessionID < chains[j].OrcaSessionID
	})
	return chains
}

func RenderOrcaChains(w io.Writer, chains []OrcaChain, fullSessionID bool) {
	st := newStyler(w)
	writeKV := func(label, val string) {
		fmt.Fprintf(w, "%s %s\n", st.key(fmt.Sprintf("%-17s", label)), val)
	}
	for ci, c := range chains {
		if ci > 0 {
			fmt.Fprintln(w)
		}
		fmt.Fprintln(w, st.muted(strings.Repeat("=", 80)))
		fmt.Fprintln(w, st.heading("Orca 逻辑会话全链路汇总"))
		fmt.Fprintln(w, st.muted(strings.Repeat("-", 80)))
		writeKV("OrcaSessionId:", st.accent(c.OrcaSessionID))
		if c.Title != "" {
			writeKV("Title:", st.bold(c.Title))
		}
		if c.WorkspacePath != "" {
			writeKV("WorkspacePath:", c.WorkspacePath)
		}
		summary := fmt.Sprintf("共 %d 段", len(c.Segments))
		if len(c.Switches) > 0 {
			summary += fmt.Sprintf("，%d 次引擎切换", len(c.Switches))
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
		fmt.Fprintln(w, st.heading(fmt.Sprintf("链路时间线（按时间先后，共 %d 段）:", len(c.Segments))))

		// Pre-measure column widths for neat timeline alignment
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

		writeSwitch := func(sw model.OrcaSwitchEvent) {
			fromA := displaySwitchAgent(sw.FromAgent)
			toA := displaySwitchAgent(sw.ToAgent)
			modelHint := ""
			if sw.ToModel != "" {
				modelHint = " (" + sw.ToModel + ")"
			}
			atPart := ""
			if sw.At != "" {
				atPart = " @ " + sw.At
			}
			fmt.Fprintln(w, st.warn(fmt.Sprintf("    --- 切换：%s -> %s%s%s ---", fromA, toA, modelHint, atPart)))
		}

		swIdx := 0
		for i, s := range c.Segments {
			if i > 0 && !s.LastActivity.IsZero() {
				segMS := s.LastActivity.UnixMilli()
				for swIdx < len(c.Switches) {
					if c.Switches[swIdx].AtMS > 0 && c.Switches[swIdx].AtMS <= segMS {
						writeSwitch(c.Switches[swIdx])
						swIdx++
					} else {
						break
					}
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
			if s.OrcaActive {
				tags = append(tags, st.badge("[当前]"))
			}
			if s.OrcaRewound {
				tags = append(tags, st.badge("[已回退]"))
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
			if s.OrcaActive {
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
		for swIdx < len(c.Switches) {
			writeSwitch(c.Switches[swIdx])
			swIdx++
		}
		fmt.Fprintln(w, st.muted(strings.Repeat("=", 80)))
	}
	fmt.Fprintln(w, st.muted("提示：运行 asq -s <段SessionId> -g 查看任意单段完整详情与恢复命令。"))
}

type orcaChainSegmentJSON struct {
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
	OrcaActive       bool     `json:"OrcaActive"`
	OrcaRewound      bool     `json:"OrcaRewound"`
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

type orcaChainJSON struct {
	OrcaSessionId    string                  `json:"OrcaSessionId"`
	Title            string                  `json:"Title"`
	WorkspacePath    string                  `json:"WorkspacePath"`
	CurrentEngine    string                  `json:"CurrentEngine"`
	SegmentCount     int                     `json:"SegmentCount"`
	SwitchCount      int                     `json:"SwitchCount"`
	FirstActivity    string                  `json:"FirstActivity"`
	LastActivity     string                  `json:"LastActivity"`
	Tokens           int64                   `json:"Tokens"`
	InputTokens      int64                   `json:"InputTokens"`
	OutputTokens     int64                   `json:"OutputTokens"`
	CacheReadTokens  int64                   `json:"CacheReadTokens"`
	CacheWriteTokens int64                   `json:"CacheWriteTokens"`
	ReasoningTokens  int64                   `json:"ReasoningTokens"`
	Credits          *float64                `json:"Credits,omitempty"`
	Requests         int64                   `json:"Requests"`
	Turns            int64                   `json:"Turns"`
	Switches         []model.OrcaSwitchEvent `json:"Switches"`
	Segments         []orcaChainSegmentJSON  `json:"Segments"`
}

func RenderOrcaChainsJSON(w io.Writer, chains []OrcaChain) error {
	out := make([]orcaChainJSON, 0, len(chains))
	for _, c := range chains {
		switches := make([]model.OrcaSwitchEvent, 0, len(c.Switches))
		for _, sw := range c.Switches {
			sw.FromAgent = displaySwitchAgent(sw.FromAgent)
			sw.ToAgent = displaySwitchAgent(sw.ToAgent)
			switches = append(switches, sw)
		}
		segs := make([]orcaChainSegmentJSON, 0, len(c.Segments))
		for _, s := range c.Segments {
			segs = append(segs, orcaChainSegmentJSON{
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
				OrcaActive:       s.OrcaActive,
				OrcaRewound:      s.OrcaRewound,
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
		out = append(out, orcaChainJSON{
			OrcaSessionId:    c.OrcaSessionID,
			Title:            c.Title,
			WorkspacePath:    c.WorkspacePath,
			CurrentEngine:    c.CurrentEngine,
			SegmentCount:     len(c.Segments),
			SwitchCount:      len(switches),
			FirstActivity:    formatTime(c.FirstActivity, "2006-01-02 15:04:05"),
			LastActivity:     formatTime(c.LastActivity, "2006-01-02 15:04:05"),
			Tokens:           c.TotalTokens.Total,
			InputTokens:      c.TotalTokens.Input,
			OutputTokens:     c.TotalTokens.Output,
			CacheReadTokens:  c.TotalTokens.CacheRead,
			CacheWriteTokens: c.TotalTokens.CacheWrite,
			ReasoningTokens:  c.TotalTokens.Reasoning,
			Credits:          c.TotalCredits,
			Requests:         c.TotalRequests,
			Turns:            c.TotalTurns,
			Switches:         switches,
			Segments:         segs,
		})
	}
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(out)
}
