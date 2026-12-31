package codex

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/kettumeta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/mirameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/orcameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/t3meta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/index"
	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
)

type Adapter struct{}

func New() *Adapter { return &Adapter{} }

func (a *Adapter) Name() string  { return model.SourceCodex }
func (a *Adapter) Label() string { return "Codex" }

var (
	reCodexUUID       = regexp.MustCompile(`(?i)([0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})\.jsonl$`)
	reIndexFallback   = regexp.MustCompile(`"id":"([0-9a-fA-F-]{36})".*?"thread_name":"((?:\\.|[^"])*)".*?"updated_at":"([^"]+)"`)
	reMojibakeSuspect = regexp.MustCompile(`\x{FFFD}|妞ゅ|娲伴|椤|鍗|鍐呴儴|浣庤|璧勬枡|鏍囧噯|鍘嗗彶|绾跨▼|閸|鏉|惃|鍤|顖|妫€|淇|浠樺|姒傝堪|鍏抽敭|闃屾柟`)
	reCJK             = regexp.MustCompile(`[\x{4E00}-\x{9FA5}]`)
	reLineTimestamp   = regexp.MustCompile(`^\{"timestamp":"([^"]+)"`)
)

// codexCachePayloadVersion gates one-time re-parse when the cached payload schema evolves.
// v2 adds LastEventNS so cached sessions also resolve LastActivity from transcript events.
const codexCachePayloadVersion = 2

// RepairMojibake fixes historical GBK-decoded-as-UTF-8 mojibake only when suspicious patterns appear.
func RepairMojibake(value string) string {
	if strings.TrimSpace(value) == "" {
		return value
	}
	if !reMojibakeSuspect.MatchString(value) {
		return value
	}
	gbkBytes, ok := encodeCP936(value)
	if !ok {
		return value
	}
	if !utf8.Valid(gbkBytes) {
		return value
	}
	candidate := string(gbkBytes)
	if strings.TrimSpace(candidate) != "" && !strings.ContainsRune(candidate, '\uFFFD') && reCJK.MatchString(candidate) {
		return candidate
	}
	return value
}

type indexEntry struct {
	ThreadName string
	UpdatedAt  time.Time
}

func loadSessionIndex(rootPath string) map[string]indexEntry {
	out := make(map[string]indexEntry)
	indexPath := filepath.Join(rootPath, "session_index.jsonl")
	_ = adapter.ScanLines(indexPath, func(line []byte) {
		if len(bytes.TrimSpace(line)) == 0 {
			return
		}
		var sid, threadName, updatedText string
		var obj struct {
			ID         string `json:"id"`
			ThreadName string `json:"thread_name"`
			UpdatedAt  string `json:"updated_at"`
		}
		if err := json.Unmarshal(line, &obj); err == nil && obj.ID != "" {
			sid = strings.ToLower(obj.ID)
			threadName = obj.ThreadName
			updatedText = obj.UpdatedAt
		} else if m := reIndexFallback.FindSubmatch(line); len(m) == 4 {
			sid = strings.ToLower(string(m[1]))
			rawThread := `"` + string(m[2]) + `"`
			var unescaped string
			if err := json.Unmarshal([]byte(rawThread), &unescaped); err == nil {
				threadName = unescaped
			} else {
				threadName = string(m[2])
			}
			updatedText = string(m[3])
		} else {
			return
		}
		threadName = RepairMojibake(threadName)
		var updatedAt time.Time
		if t, err := time.Parse(time.RFC3339Nano, updatedText); err == nil {
			updatedAt = t
		} else if t, err := time.Parse(time.RFC3339, updatedText); err == nil {
			updatedAt = t
		}
		prev, exists := out[sid]
		if !exists || !updatedAt.Before(prev.UpdatedAt) {
			out[sid] = indexEntry{
				ThreadName: threadName,
				UpdatedAt:  updatedAt,
			}
		}
	})
	return out
}

type cachedCodexFile struct {
	V             int                  `json:"v"`
	SessionID     string               `json:"sid"`
	Lane          string               `json:"lane"`
	WorkspacePath string               `json:"cwd"`
	Model         string               `json:"model"`
	HasModel      bool                 `json:"has_model"`
	Tokens        model.TokenBreakdown `json:"tokens"`
	Requests      int64                `json:"requests"`
	Turns         int64                `json:"turns"`
	LastEventNS   int64                `json:"last_event_ns,omitempty"`
}

type codexTotals struct {
	input     int64
	output    int64
	cached    int64
	reasoning int64
}

func parseCodexTotals(u map[string]any) *codexTotals {
	if u == nil {
		return nil
	}
	inp, _ := adapter.FirstMapInt64(u, "input_tokens", "inputTokens", "prompt_tokens")
	outp, _ := adapter.FirstMapInt64(u, "output_tokens", "outputTokens", "completion_tokens")
	cit, _ := adapter.FirstMapInt64(u, "cached_input_tokens")
	cri, _ := adapter.FirstMapInt64(u, "cache_read_input_tokens")
	cachedRaw := cit
	if cri > cachedRaw {
		cachedRaw = cri
	}
	reason, _ := adapter.FirstMapInt64(u, "reasoning_output_tokens", "reasoningTokens")
	if inp < 0 {
		inp = 0
	}
	if outp < 0 {
		outp = 0
	}
	if cachedRaw < 0 {
		cachedRaw = 0
	}
	if reason < 0 {
		reason = 0
	}
	return &codexTotals{
		input:     inp,
		output:    outp,
		cached:    cachedRaw,
		reasoning: reason,
	}
}

func totalsEqual(a, b *codexTotals) bool {
	return a.input == b.input && a.output == b.output && a.cached == b.cached && a.reasoning == b.reasoning
}

func totalsDelta(cur, prev *codexTotals) *codexTotals {
	if cur.input < prev.input || cur.output < prev.output || cur.cached < prev.cached || cur.reasoning < prev.reasoning {
		return nil
	}
	return &codexTotals{
		input:     cur.input - prev.input,
		output:    cur.output - prev.output,
		cached:    cur.cached - prev.cached,
		reasoning: cur.reasoning - prev.reasoning,
	}
}

func isStaleRegression(cur, prev, last *codexTotals) bool {
	pt := prev.input + prev.output + prev.cached + prev.reasoning
	ct := cur.input + cur.output + cur.cached + cur.reasoning
	lt := last.input + last.output + last.cached + last.reasoning
	if pt <= 0 || ct <= 0 || lt <= 0 {
		return false
	}
	return (ct*100 >= pt*98) || (ct+lt*2 >= pt)
}

func toCodexBreakdown(t *codexTotals) (inp, outp, cacheRead, reasoning int64) {
	clamped := t.cached
	if t.input < clamped {
		clamped = t.input
	}
	if clamped < 0 {
		clamped = 0
	}
	inp = t.input - clamped
	if inp < 0 {
		inp = 0
	}
	outp = t.output
	if outp < 0 {
		outp = 0
	}
	cacheRead = clamped
	reasoning = t.reasoning
	if reasoning < 0 {
		reasoning = 0
	}
	return
}

func addCodexTotals(a, b *codexTotals) *codexTotals {
	return &codexTotals{
		input:     a.input + b.input,
		output:    a.output + b.output,
		cached:    a.cached + b.cached,
		reasoning: a.reasoning + b.reasoning,
	}
}

// parseCodexTranscript performs a single-pass streaming scan of one Codex JSONL transcript,
// replacing the 3 separate file reads in PowerShell v1.7.5.
func parseCodexTranscript(path, sessionID string) cachedCodexFile {
	res := cachedCodexFile{
		V:         codexCachePayloadVersion,
		SessionID: sessionID,
		Lane:      "Codex",
	}

	var metaFound bool
	var lineNum int
	var turnModel, fallbackModel string
	var prev *codexTotals
	var aggInput, aggOutput, aggCacheRead, aggReasoning int64
	var requestsCount, taskStartedTurns, turnContextTurns int64
	var lastEventNS int64

	_ = adapter.ScanLines(path, func(line []byte) {
		lineNum++
		if m := reLineTimestamp.FindSubmatch(line); len(m) == 2 {
			if t, err := time.Parse(time.RFC3339Nano, string(m[1])); err == nil {
				if ns := t.UnixNano(); ns > lastEventNS {
					lastEventNS = ns
				}
			}
		}
		wantMeta := !metaFound && lineNum <= 20 && bytes.Contains(line, []byte(`"session_meta"`))
		wantModel := bytes.Contains(line, []byte(`"model"`))
		wantToken := bytes.Contains(line, []byte(`token_count`))
		wantTurn := bytes.Contains(line, []byte(`"task_started"`)) || bytes.Contains(line, []byte(`"turn_context"`))
		if !wantMeta && !wantModel && !wantToken && !wantTurn {
			return
		}

		var obj map[string]any
		if err := json.Unmarshal(line, &obj); err != nil || obj == nil {
			return
		}
		topType, _ := obj["type"].(string)
		payload, _ := obj["payload"].(map[string]any)

		if topType == "turn_context" {
			turnContextTurns++
		} else if topType == "event_msg" && payload != nil {
			if pt, _ := payload["type"].(string); pt == "task_started" {
				taskStartedTurns++
			}
		}

		// 1) session_meta (first 20 lines)
		if wantMeta && topType == "session_meta" && payload != nil {
			metaFound = true
			if cwd, ok := payload["cwd"].(string); ok && cwd != "" {
				res.WorkspacePath = model.NormalizeWindowsPath(RepairMojibake(cwd))
			}
			if bi, ok := payload["base_instructions"].(map[string]any); ok {
				if text, ok := bi["text"].(string); ok {
					low := strings.ToLower(text)
					if strings.Contains(low, "oh-my-codex") ||
						strings.Contains(low, "omx:generated:agents-md") ||
						strings.Contains(text, "OMX") || strings.Contains(low, "omx") {
						// Match PowerShell -match (case-insensitive) on oh-my-codex / omx:generated:agents-md / OMX
						res.Lane = "OMX"
					}
				}
			}
		}

		// 2) model extraction
		if wantModel {
			var m string
			if v, ok := obj["model"].(string); ok {
				m = v
			} else if payload != nil {
				if v, ok := payload["model"].(string); ok {
					m = v
				}
			}
			if strings.TrimSpace(m) != "" {
				low := strings.ToLower(m)
				if m != "<synthetic>" && !strings.Contains(low, "image") && !strings.Contains(low, "openrouter/free") {
					if topType == "turn_context" {
						turnModel = m
					} else {
						fallbackModel = m
					}
				}
			}
		}

		// 3) stateful-delta token accounting (tokscale codex.rs parity)
		if wantToken && payload != nil {
			if pType, _ := payload["type"].(string); pType == "token_count" {
				info, _ := payload["info"].(map[string]any)
				if info != nil {
					var totalUsage, lastUsage *codexTotals
					if tu, ok := info["total_token_usage"].(map[string]any); ok && len(tu) > 0 {
						totalUsage = parseCodexTotals(tu)
					}
					if lu, ok := info["last_token_usage"].(map[string]any); ok && len(lu) > 0 {
						lastUsage = parseCodexTotals(lu)
					}
					if totalUsage == nil && lastUsage == nil {
						return
					}

					var delta *codexTotals
					var nextTotals *codexTotals
					switch {
					case totalUsage != nil && lastUsage != nil && prev != nil:
						if totalsEqual(totalUsage, prev) {
							return
						}
						d := totalsDelta(totalUsage, prev)
						if d == nil && isStaleRegression(totalUsage, prev, lastUsage) {
							return
						}
						delta = lastUsage
						nextTotals = totalUsage
					case totalUsage != nil && lastUsage != nil && prev == nil:
						delta = lastUsage
						nextTotals = totalUsage
					case totalUsage != nil && lastUsage == nil && prev != nil:
						if totalsEqual(totalUsage, prev) {
							return
						}
						d := totalsDelta(totalUsage, prev)
						if d != nil {
							delta = d
							nextTotals = totalUsage
						} else {
							prev = totalUsage
							return
						}
					case totalUsage != nil && lastUsage == nil && prev == nil:
						delta = totalUsage
						nextTotals = totalUsage
					case totalUsage == nil && lastUsage != nil && prev != nil:
						delta = lastUsage
						nextTotals = addCodexTotals(prev, lastUsage)
					case totalUsage == nil && lastUsage != nil && prev == nil:
						delta = lastUsage
						nextTotals = nil
					default:
						return
					}

					ti, to, tc, tr := toCodexBreakdown(delta)
					if ti == 0 && to == 0 && tc == 0 && tr == 0 {
						return
					}
					prev = nextTotals
					aggInput += ti
					aggOutput += to
					aggCacheRead += tc
					aggReasoning += tr
					requestsCount++
				}
			}
		}
	})

	if turnModel != "" {
		res.Model = turnModel
		res.HasModel = true
	} else if fallbackModel != "" {
		res.Model = fallbackModel
		res.HasModel = true
	}

	res.Tokens = model.TokenBreakdown{
		Total:      aggInput + aggOutput + aggCacheRead + aggReasoning,
		Input:      aggInput,
		Output:     aggOutput,
		CacheRead:  aggCacheRead,
		CacheWrite: 0,
		Reasoning:  aggReasoning,
	}
	res.Requests = requestsCount
	if taskStartedTurns > 0 {
		res.Turns = taskStartedTurns
	} else {
		res.Turns = turnContextTurns
	}
	res.LastEventNS = lastEventNS
	return res
}

func (a *Adapter) Collect(opts adapter.CollectOptions) (adapter.CollectResult, error) {
	rootPath := opts.RootPath
	if rootPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return adapter.CollectResult{}, err
		}
		rootPath = filepath.Join(home, ".codex")
	}
	absRoot, err := filepath.Abs(rootPath)
	if err == nil {
		rootPath = absRoot
	}

	health := model.SourceHealth{
		Source:  model.SourceCodex,
		Label:   a.Label(),
		DataDir: rootPath,
	}
	if _, err := os.Stat(rootPath); err != nil {
		return adapter.CollectResult{Health: health}, nil
	}
	health.Exists = true

	indexMap := loadSessionIndex(rootPath)
	t3Idx := t3meta.Load(opts.RootPath == "", rootPath)
	orcaIdx := orcameta.Load(opts.RootPath == "", rootPath)
	miraIdx := mirameta.Load(opts.RootPath == "", rootPath)
	kettuIdx := kettumeta.Load(opts.RootPath == "", rootPath)
	sessionsDir := filepath.Join(rootPath, "sessions")
	if _, err := os.Stat(sessionsDir); err != nil {
		return adapter.CollectResult{Health: health}, nil
	}

	var existingCache map[string]index.CachedEntry
	if opts.Cache != nil && !opts.NoCache {
		existingCache, _ = opts.Cache.LoadFileCache(model.SourceCodex, strings.ToLower(rootPath))
	}
	if existingCache == nil {
		existingCache = make(map[string]index.CachedEntry)
	}

	seenPaths := make(map[string]struct{})
	var upserts []index.FileCacheUpdate
	var rawRecords []model.Session
	var cacheHits, cacheUpdated int

	_ = filepath.WalkDir(sessionsDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.IsDir() {
			return nil
		}
		if !strings.HasSuffix(strings.ToLower(d.Name()), ".jsonl") {
			return nil
		}
		m := reCodexUUID.FindStringSubmatch(d.Name())
		if len(m) < 2 {
			return nil
		}
		sessionID := strings.ToLower(m[1])
		info, err := d.Info()
		if err != nil {
			return nil
		}
		normPath := model.NormalizeWindowsPath(path)
		mtimeNS := info.ModTime().UnixNano()
		size := info.Size()
		seenPaths[normPath] = struct{}{}

		var parsed cachedCodexFile
		if ce, ok := existingCache[normPath]; ok && ce.MtimeNS == mtimeNS && ce.Size == size {
			if err := json.Unmarshal(ce.PayloadJSON, &parsed); err == nil && parsed.SessionID != "" && parsed.V >= codexCachePayloadVersion {
				cacheHits++
			} else {
				parsed = parseCodexTranscript(path, sessionID)
				if payload, err := index.MarshalPayload(parsed); err == nil {
					upserts = append(upserts, index.FileCacheUpdate{
						FilePath: normPath, MtimeNS: mtimeNS, Size: size, PayloadJSON: payload,
					})
				}
				cacheUpdated++
			}
		} else {
			parsed = parseCodexTranscript(path, sessionID)
			if payload, err := index.MarshalPayload(parsed); err == nil {
				upserts = append(upserts, index.FileCacheUpdate{
					FilePath: normPath, MtimeNS: mtimeNS, Size: size, PayloadJSON: payload,
				})
			}
			cacheUpdated++
		}

		var title, threadName string
		var hasTitle bool
		// LastActivity = max(transcript last event timestamp, session_index updated_at);
		// fall back to file ModTime only when neither source yields a timestamp.
		lastActivity := info.ModTime().Local()
		var activityCandidates []time.Time
		if idx, ok := indexMap[sessionID]; ok {
			title = idx.ThreadName
			threadName = idx.ThreadName
			hasTitle = true
			if !idx.UpdatedAt.IsZero() {
				activityCandidates = append(activityCandidates, idx.UpdatedAt.Local())
			}
		}
		if parsed.LastEventNS > 0 {
			activityCandidates = append(activityCandidates, time.Unix(0, parsed.LastEventNS).Local())
		}
		if len(activityCandidates) > 0 {
			lastActivity = activityCandidates[0]
			for _, candidate := range activityCandidates[1:] {
				if candidate.After(lastActivity) {
					lastActivity = candidate
				}
			}
		}

		nativeTitle := title
		wsPath := parsed.WorkspacePath
		hm := adapter.ResolveHostedMeta(
			"codex", sessionID, "", false,
			model.SourceCodex, model.SourceT3Codex, model.SourceOrcaCodex, model.SourceMiraCodex,
			t3Idx, orcaIdx, miraIdx,
			model.SourceKettuCodex, kettuIdx,
		)
		src := hm.Source
		status := ""
		if hm.Title != "" {
			title = hm.Title
			hasTitle = true
		} else if !hasTitle && hm.FallbackTitle != "" {
			title = hm.FallbackTitle
			hasTitle = true
		}
		if hm.Workdir != "" && (hm.HostName == model.HostKettu || wsPath == "") {
			wsPath = model.NormalizeWindowsPath(hm.Workdir)
		}
		if hm.Status != "" {
			status = hm.Status
		}

		rawRecords = append(rawRecords, model.Session{
			Source:           src,
			SessionID:        sessionID,
			Lane:             parsed.Lane,
			Title:            title,
			NativeTitle:      nativeTitle,
			HasTitle:         hasTitle,
			ThreadName:       threadName,
			HasThreadName:    nativeTitle != "",
			LastActivity:     lastActivity,
			WorkspacePath:    wsPath,
			Model:            parsed.Model,
			HasModel:         parsed.HasModel,
			Status:           status,
			AdoptedFrom:      hm.AdoptedFrom,
			OrcaSessionID:    hm.OrcaSessionID,
			OrcaTitle:        hm.OrcaTitle,
			OrcaActive:       hm.OrcaActive,
			OrcaRewound:      hm.OrcaRewound,
			OrcaSegmentCount: hm.OrcaSegmentCount,
			OrcaSwitches:     hm.OrcaSwitches,
			KettuSessionID:   hm.KettuSessionID,
			KettuTitle:       hm.KettuTitle,
			KettuActive:      hm.KettuActive,
			Tokens:           parsed.Tokens,
			TokenSource:      "transcript",
			Requests:         parsed.Requests,
			Turns:            parsed.Turns,
			TranscriptPath:   normPath,
			ResumeCommand:    "codex resume " + sessionID + " --dangerously-bypass-approvals-and-sandbox",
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
		_ = opts.Cache.CommitFileCache(model.SourceCodex, strings.ToLower(rootPath), upserts, deletes)
	}

	// Deduplicate by SessionID keeping newest LastActivity (matches PowerShell v1.7.5)
	sort.SliceStable(rawRecords, func(i, j int) bool {
		if !rawRecords[i].LastActivity.Equal(rawRecords[j].LastActivity) {
			return rawRecords[i].LastActivity.After(rawRecords[j].LastActivity)
		}
		return rawRecords[i].SessionID > rawRecords[j].SessionID
	})
	seenID := make(map[string]struct{}, len(rawRecords))
	deduped := make([]model.Session, 0, len(rawRecords))
	for _, r := range rawRecords {
		if _, ok := seenID[r.SessionID]; ok {
			continue
		}
		seenID[r.SessionID] = struct{}{}
		deduped = append(deduped, r)
	}

	health.RecordCount = len(deduped)
	return adapter.CollectResult{
		Health:       health,
		Sessions:     deduped,
		CacheHits:    cacheHits,
		CacheUpdated: cacheUpdated,
	}, nil
}
