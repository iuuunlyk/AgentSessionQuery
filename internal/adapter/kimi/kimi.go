package kimi

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/orcameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/t3meta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/index"
	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
)

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string  { return model.SourceKimi }
func (a *Adapter) Label() string { return "Kimi Code" }

func psSingleQuote(v string) string {
	return "'" + strings.ReplaceAll(v, "'", "''") + "'"
}

func buildResumeCommand(sessionID, workspacePath string) string {
	quotedID := psSingleQuote(sessionID)
	if strings.TrimSpace(workspacePath) != "" {
		quotedPath := psSingleQuote(workspacePath)
		return "Set-Location -LiteralPath " + quotedPath + "; kimi -S " + quotedID
	}
	return "kimi -S " + quotedID
}

type kimiState struct {
	ID             string `json:"id"`
	Cwd            string `json:"cwd"`
	Title          string `json:"title"`
	LastTurnReason string `json:"lastTurnReason"`
	CreatedAtMS    int64  `json:"createdAt"`
	UpdatedAtMS    int64  `json:"updatedAt"`
}

type cachedKimiWire struct {
	Model       string               `json:"model"`
	Tokens      model.TokenBreakdown `json:"tokens"`
	Requests    int64                `json:"requests"`
	Turns       int64                `json:"turns"`
	EndedTurns  int64                `json:"ended_turns"`
	FirstPrompt string               `json:"first_prompt"`
	LastReason  string               `json:"last_reason"`
	LastTimeMS  int64                `json:"last_time_ms"`
}

func loadDeletedIndex(rootPath string) map[string]bool {
	out := make(map[string]bool)
	idxPath := filepath.Join(rootPath, "session_index.jsonl")
	_ = adapter.ScanLines(idxPath, func(line []byte) {
		var row struct {
			SessionID string `json:"sessionId"`
			Deleted   bool   `json:"deleted"`
		}
		if err := json.Unmarshal(line, &row); err == nil && strings.TrimSpace(row.SessionID) != "" {
			out[strings.ToLower(strings.TrimSpace(row.SessionID))] = row.Deleted
		}
	})
	return out
}

func cleanSingleLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func normalizeKimiStatus(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	switch s {
	case "canceled":
		return "cancelled"
	case "success":
		return "completed"
	default:
		return s
	}
}

func parseWireFile(path string) cachedKimiWire {
	var res cachedKimiWire
	_ = adapter.ScanLines(path, func(line []byte) {
		if len(bytes.TrimSpace(line)) == 0 {
			return
		}
		var ev struct {
			Type       string         `json:"type"`
			Time       int64          `json:"time"`
			Model      string         `json:"model"`
			ModelAlias string         `json:"modelAlias"`
			ReplyModel string         `json:"replyModel"`
			Reason     string         `json:"reason"`
			Prompt     string         `json:"prompt"`
			Text       string         `json:"text"`
			Usage      map[string]any `json:"usage"`
		}
		if err := json.Unmarshal(line, &ev); err != nil {
			return
		}
		if ev.Time > res.LastTimeMS {
			res.LastTimeMS = ev.Time
		}

		switch ev.Type {
		case "profile.bind":
			if m := strings.TrimSpace(ev.ModelAlias); m != "" && res.Model == "" {
				res.Model = m
			}
		case "turn.prompt":
			res.Turns++
			if res.FirstPrompt == "" {
				txt := strings.TrimSpace(ev.Prompt)
				if txt == "" {
					txt = strings.TrimSpace(ev.Text)
				}
				if txt != "" {
					res.FirstPrompt = cleanSingleLine(txt)
				}
			}
		case "turn.ended":
			res.EndedTurns++
			if m := strings.TrimSpace(ev.ReplyModel); m != "" {
				res.Model = m
			}
			if r := strings.TrimSpace(ev.Reason); r != "" {
				res.LastReason = r
			}
		case "usage.record":
			if m := strings.TrimSpace(ev.Model); m != "" {
				res.Model = m
			}
			if ev.Usage != nil {
				inp, _ := adapter.FirstMapInt64(ev.Usage, "inputOther", "input_tokens", "inputTokens")
				outp, _ := adapter.FirstMapInt64(ev.Usage, "output", "output_tokens", "outputTokens")
				cr, _ := adapter.FirstMapInt64(ev.Usage, "inputCacheRead", "cache_read_input_tokens")
				cw, _ := adapter.FirstMapInt64(ev.Usage, "inputCacheCreation", "cache_creation_input_tokens")
				rs, _ := adapter.FirstMapInt64(ev.Usage, "reasoning", "reasoningTokens")
				if inp < 0 {
					inp = 0
				}
				if outp < 0 {
					outp = 0
				}
				if cr < 0 {
					cr = 0
				}
				if cw < 0 {
					cw = 0
				}
				if rs < 0 {
					rs = 0
				}
				stepTotal := inp + outp + cr + cw + rs
				if stepTotal > 0 {
					res.Tokens.Input += inp
					res.Tokens.Output += outp
					res.Tokens.CacheRead += cr
					res.Tokens.CacheWrite += cw
					res.Tokens.Reasoning += rs
					res.Tokens.Total += stepTotal
					res.Requests++
				}
			}
		}
	})
	if res.Turns == 0 && res.EndedTurns > 0 {
		res.Turns = res.EndedTurns
	}
	return res
}

func (a *Adapter) Collect(opts adapter.CollectOptions) (adapter.CollectResult, error) {
	rootPath := opts.RootPath
	if rootPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return adapter.CollectResult{}, err
		}
		rootPath = filepath.Join(home, ".kimi-code")
	}
	if abs, err := filepath.Abs(rootPath); err == nil {
		rootPath = abs
	}

	health := model.SourceHealth{
		Source:  model.SourceKimi,
		Label:   a.Label(),
		DataDir: rootPath,
	}
	if _, err := os.Stat(rootPath); err != nil {
		return adapter.CollectResult{Health: health}, nil
	}
	health.Exists = true

	sessionsRoot := filepath.Join(rootPath, "sessions")
	if _, err := os.Stat(sessionsRoot); err != nil {
		if opts.RootPath == "" {
			return adapter.CollectResult{Health: health}, nil
		}
		sessionsRoot = rootPath
	}

	deletedMap := loadDeletedIndex(rootPath)
	t3Idx := t3meta.Load(opts.RootPath == "", rootPath)
	orcaIdx := orcameta.Load(opts.RootPath == "", rootPath)

	var existingCache map[string]index.CachedEntry
	if opts.Cache != nil && !opts.NoCache {
		existingCache, _ = opts.Cache.LoadFileCache(model.SourceKimi, strings.ToLower(rootPath))
	}
	if existingCache == nil {
		existingCache = make(map[string]index.CachedEntry)
	}

	seenPaths := make(map[string]struct{})
	var upserts []index.FileCacheUpdate
	var records []model.Session
	var cacheHits, cacheUpdated int

	_ = filepath.WalkDir(sessionsRoot, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := strings.ToLower(d.Name())
			if name == ".index-cache" || name == ".index-dirty" || name == "tasks" || name == "file-history" || name == "notify" || name == "agents" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(d.Name(), "state.json") {
			return nil
		}

		rawState, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		var st kimiState
		if err := json.Unmarshal(rawState, &st); err != nil {
			return nil
		}
		if strings.TrimSpace(st.ID) == "" {
			return nil
		}
		sessionDir := filepath.Dir(path)
		sid := strings.TrimSpace(st.ID)
		if sid == "" || deletedMap[strings.ToLower(sid)] {
			return nil
		}

		wirePath := filepath.Join(sessionDir, "agents", "main", "wire.jsonl")
		var wire cachedKimiWire
		transcriptPath := model.NormalizeWindowsPath(path)

		if fi, err := os.Stat(wirePath); err == nil && !fi.IsDir() {
			normWire := model.NormalizeWindowsPath(wirePath)
			transcriptPath = normWire
			seenPaths[normWire] = struct{}{}
			mtimeNS := fi.ModTime().UnixNano()
			size := fi.Size()

			if ce, ok := existingCache[normWire]; ok && ce.MtimeNS == mtimeNS && ce.Size == size {
				if err := json.Unmarshal(ce.PayloadJSON, &wire); err == nil {
					cacheHits++
				} else {
					wire = parseWireFile(wirePath)
					if payload, err := index.MarshalPayload(wire); err == nil {
						upserts = append(upserts, index.FileCacheUpdate{
							FilePath: normWire, MtimeNS: mtimeNS, Size: size, PayloadJSON: payload,
						})
					}
					cacheUpdated++
				}
			} else {
				wire = parseWireFile(wirePath)
				if payload, err := index.MarshalPayload(wire); err == nil {
					upserts = append(upserts, index.FileCacheUpdate{
						FilePath: normWire, MtimeNS: mtimeNS, Size: size, PayloadJSON: payload,
					})
				}
				cacheUpdated++
			}
		}

		wsPath := model.NormalizeWindowsPath(strings.TrimSpace(st.Cwd))
		title := cleanSingleLine(st.Title)
		if title == "" {
			title = wire.FirstPrompt
		}
		hasTitle := title != ""
		if !hasTitle {
			title = "(无标题会话)"
		}

		status := normalizeKimiStatus(st.LastTurnReason)
		if status == "" {
			status = normalizeKimiStatus(wire.LastReason)
		}

		lastMS := st.UpdatedAtMS
		if wire.LastTimeMS > lastMS {
			lastMS = wire.LastTimeMS
		}
		var lastActivity time.Time
		if lastMS > 0 {
			lastActivity = time.UnixMilli(lastMS).Local()
		} else if fi, err := os.Stat(path); err == nil {
			lastActivity = fi.ModTime().Local()
		}

		hm := adapter.ResolveHostedMeta(
			"kimi", sid, "", false,
			model.SourceKimi, model.SourceT3Kimi, model.SourceOrcaKimi,
			t3Idx, orcaIdx,
		)
		if hm.Title != "" {
			title = hm.Title
			hasTitle = true
		}
		if hm.Status == "running" || (status == "" && hm.Status != "") {
			status = hm.Status
		}

		records = append(records, model.Session{
			Source:         hm.Source,
			SessionID:      sid,
			Title:          title,
			HasTitle:       hasTitle,
			WorkspacePath:  wsPath,
			LastActivity:   lastActivity,
			Model:          wire.Model,
			HasModel:       wire.Model != "",
			Status:         status,
			AdoptedFrom:    hm.AdoptedFrom,
			Tokens:         wire.Tokens,
			TokenSource:    "transcript",
			Requests:       wire.Requests,
			Turns:          wire.Turns,
			TranscriptPath: transcriptPath,
			ResumeCommand:  buildResumeCommand(sid, wsPath),
		})
		return nil
	})

	if opts.Cache != nil && !opts.NoCache {
		var deletes []string
		for oldPath := range existingCache {
			if _, ok := seenPaths[oldPath]; !ok {
				deletes = append(deletes, oldPath)
			}
		}
		_ = opts.Cache.CommitFileCache(model.SourceKimi, strings.ToLower(rootPath), upserts, deletes)
	}

	health.RecordCount = len(records)
	return adapter.CollectResult{
		Health:       health,
		Sessions:     records,
		CacheHits:    cacheHits,
		CacheUpdated: cacheUpdated,
	}, nil
}
