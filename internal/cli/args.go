package cli

import (
	"fmt"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
)

const AppVersion = "v2.7.0"

type Options struct {
	Subcommand string // "" | "cache"
	CacheOp    string // "status" | "rebuild"

	Source                string
	SourceOmitted         bool
	Engines               []string
	Hosts                 []string
	RawAi                 string
	RawHost               string
	RootPath              string
	DbPath                string
	Limit                 int
	LimitRaw              string
	LimitSet              bool
	ShowCommands          bool
	SessionIDLike         string
	TitleLike             string
	Global                bool
	IncludeSubdirectories bool
	WorkspacePath         string
	SessionID             string
	SortBy                string
	TypeFilter            string

	// Optional list column toggles
	HideStatus    bool
	Tokens        bool
	Credits       bool
	ActualCredits bool
	NativeTitle   bool
	Turns         bool
	Requests      bool

	FullSessionID bool
	WithinDaysRaw string
	WithinStart   *time.Time
	WithinEnd     *time.Time

	NoCache   bool
	CachePath string
	MainOnly  bool
	AsJson    bool
	Help      bool
	Version   bool

	UsedSwitches []string
}

type paramSpec struct {
	name        string
	aliases     []string
	isSwitch    bool
	position    int // -1 if named-only
	validValues []string
	example     string
}

var canonicalSources = []string{
	// Family & entry query selectors
	"codex", "claude", "workbuddy", "codebuddy", "agy", "antigravity", "kimi", "gemini",
	"sh", "app", "t3", "orca", "mira", "kettu", "all",
	// Concrete v4.4 <entry>.<harness> sources
	"sh.codex", "sh.claude", "sh.codebuddy", "sh.agy", "sh.kimi", "sh.gemini",
	"app.workbuddy", "app.agy", "app.kimiwork",
	"t3.agy", "t3.claude", "t3.codex", "t3.codebuddy", "t3.kimi",
	"orca.agy", "orca.claude", "orca.codex", "orca.codebuddy", "orca.kimi",
	"mira.agy", "mira.claude", "mira.codex", "mira.kimi",
	"kettu.agy", "kettu.claude", "kettu.codex", "kettu.codebuddy", "kettu.kimi",
}

// sourceAliases maps legacy names, short forms, and normalized slash forms (after '/' -> '.')
// to canonical v4.4 <entry>.<harness> or family/entry selectors.
var sourceAliases = map[string]string{
	// Entry-level positional aliases
	"cli":     "sh",
	"desktop": "app",
	// T3 legacy & short aliases
	"t3-claude":      "t3.claude",
	"t3-cld":         "t3.claude",
	"t3.cld":         "t3.claude",
	"t3-codex":       "t3.codex",
	"t3-cdx":         "t3.codex",
	"t3.cdx":         "t3.codex",
	"t3-cb":          "t3.codebuddy",
	"t3-cdb":         "t3.codebuddy",
	"t3-codebuddy":   "t3.codebuddy",
	"t3.cb":          "t3.codebuddy",
	"t3.cdb":         "t3.codebuddy",
	"t3-agy":         "t3.agy",
	"t3-antigravity": "t3.agy",
	"t3.antigravity": "t3.agy",
	"t3-kim":         "t3.kimi",
	"t3-kimi":        "t3.kimi",
	"t3.kim":         "t3.kimi",

	// Orca legacy & short aliases
	"or":               "orca",
	"or-cld":           "orca.claude",
	"or-claude":        "orca.claude",
	"orca-claude":      "orca.claude",
	"orca-cld":         "orca.claude",
	"or.cld":           "orca.claude",
	"or.claude":        "orca.claude",
	"orca.cld":         "orca.claude",
	"or-cdx":           "orca.codex",
	"or-codex":         "orca.codex",
	"orca-codex":       "orca.codex",
	"orca-cdx":         "orca.codex",
	"or.cdx":           "orca.codex",
	"or.codex":         "orca.codex",
	"orca.cdx":         "orca.codex",
	"or-cdb":           "orca.codebuddy",
	"or-cb":            "orca.codebuddy",
	"or-codebuddy":     "orca.codebuddy",
	"orca-codebuddy":   "orca.codebuddy",
	"orca-cb":          "orca.codebuddy",
	"orca-cdb":         "orca.codebuddy",
	"or.cdb":           "orca.codebuddy",
	"or.cb":            "orca.codebuddy",
	"or.codebuddy":     "orca.codebuddy",
	"orca.cb":          "orca.codebuddy",
	"orca.cdb":         "orca.codebuddy",
	"or-agy":           "orca.agy",
	"or-antigravity":   "orca.agy",
	"orca-agy":         "orca.agy",
	"orca-antigravity": "orca.agy",
	"or.agy":           "orca.agy",
	"or.antigravity":   "orca.agy",
	"orca.antigravity": "orca.agy",
	"or-kim":           "orca.kimi",
	"or-kimi":          "orca.kimi",
	"orca-kimi":        "orca.kimi",
	"orca-kim":         "orca.kimi",
	"or.kim":           "orca.kimi",
	"or.kimi":          "orca.kimi",
	"orca.kim":         "orca.kimi",

	// Mira legacy & short aliases
	"mr":               "mira",
	"mirasim":          "mira",
	"mr-cld":           "mira.claude",
	"mr-claude":        "mira.claude",
	"mira-claude":      "mira.claude",
	"mira-cld":         "mira.claude",
	"mr.cld":           "mira.claude",
	"mr.claude":        "mira.claude",
	"mira.cld":         "mira.claude",
	"mr-cdx":           "mira.codex",
	"mr-codex":         "mira.codex",
	"mira-codex":       "mira.codex",
	"mira-cdx":         "mira.codex",
	"mr.cdx":           "mira.codex",
	"mr.codex":         "mira.codex",
	"mira.cdx":         "mira.codex",
	"mr-agy":           "mira.agy",
	"mr-antigravity":   "mira.agy",
	"mira-agy":         "mira.agy",
	"mira-antigravity": "mira.agy",
	"mr.agy":           "mira.agy",
	"mr.antigravity":   "mira.agy",
	"mira.antigravity": "mira.agy",
	"mr-kim":           "mira.kimi",
	"mr-kimi":          "mira.kimi",
	"mira-kimi":        "mira.kimi",
	"mira-kim":         "mira.kimi",
	"mr.kim":           "mira.kimi",
	"mr.kimi":          "mira.kimi",
	"mira.kim":         "mira.kimi",

	// Kettu legacy & short aliases
	"kt":                "kettu",
	"kt-cld":            "kettu.claude",
	"kt-claude":         "kettu.claude",
	"kettu-claude":      "kettu.claude",
	"kettu-cld":         "kettu.claude",
	"kt.cld":            "kettu.claude",
	"kt.claude":         "kettu.claude",
	"kettu.cld":         "kettu.claude",
	"kt-cdx":            "kettu.codex",
	"kt-codex":          "kettu.codex",
	"kettu-codex":       "kettu.codex",
	"kettu-cdx":         "kettu.codex",
	"kt.cdx":            "kettu.codex",
	"kt.codex":          "kettu.codex",
	"kettu.cdx":         "kettu.codex",
	"kt-cb":             "kettu.codebuddy",
	"kt-cdb":            "kettu.codebuddy",
	"kt-codebuddy":      "kettu.codebuddy",
	"kettu-codebuddy":   "kettu.codebuddy",
	"kettu-cb":          "kettu.codebuddy",
	"kettu-cdb":         "kettu.codebuddy",
	"kt.cb":             "kettu.codebuddy",
	"kt.cdb":            "kettu.codebuddy",
	"kt.codebuddy":      "kettu.codebuddy",
	"kettu.cb":          "kettu.codebuddy",
	"kettu.cdb":         "kettu.codebuddy",
	"kt-agy":            "kettu.agy",
	"kt-antigravity":    "kettu.agy",
	"kettu-agy":         "kettu.agy",
	"kettu-antigravity": "kettu.agy",
	"kt.agy":            "kettu.agy",
	"kt.antigravity":    "kettu.agy",
	"kettu.antigravity": "kettu.agy",
	"kt-kim":            "kettu.kimi",
	"kt-kimi":           "kettu.kimi",
	"kettu-kimi":        "kettu.kimi",
	"kettu-kim":         "kettu.kimi",
	"kt.kim":            "kettu.kimi",
	"kt.kimi":           "kettu.kimi",
	"kettu.kim":         "kettu.kimi",

	// Native CLI (sh.*) & Desktop (app.*) aliases
	"sh.antigravity":      "sh.agy",
	"cli.agy":             "sh.agy",
	"cli.antigravity":     "sh.agy",
	"sh.cld":              "sh.claude",
	"cli.claude":          "sh.claude",
	"cli.cld":             "sh.claude",
	"sh.cdx":              "sh.codex",
	"cli.codex":           "sh.codex",
	"cli.cdx":             "sh.codex",
	"sh.cdb":              "sh.codebuddy",
	"sh.cb":               "sh.codebuddy",
	"cli.codebuddy":       "sh.codebuddy",
	"cli.cdb":             "sh.codebuddy",
	"cli.cb":              "sh.codebuddy",
	"sh.kim":              "sh.kimi",
	"cli.kimi":            "sh.kimi",
	"cli.kim":             "sh.kimi",
	"sh.gem":              "sh.gemini",
	"cli.gemini":          "sh.gemini",
	"cli.gem":             "sh.gemini",
	"agy-desktop":         "app.agy",
	"agy-app":             "app.agy",
	"agy-desk":            "app.agy",
	"antigravity-desktop": "app.agy",
	"antigravity-app":     "app.agy",
	"antigravity-desk":    "app.agy",
	"app.antigravity":     "app.agy",
	"desktop.agy":         "app.agy",
	"kimi-code":           "kimi",
	"kimi-desktop":        "app.kimiwork",
	"km-desk":             "app.kimiwork",
	"kimi-desk":           "app.kimiwork",
	"kimi-app":            "app.kimiwork",
	"app.kimi":            "app.kimiwork",
	"app.kimi-desktop":    "app.kimiwork",
	"desktop.kimi":        "app.kimiwork",
	"desktop.kimiwork":    "app.kimiwork",
	"app.wkb":             "app.workbuddy",
	"desktop.workbuddy":   "app.workbuddy",
}

var hostAliases = map[string]string{
	"sh":      model.HostSh,
	"cli":     model.HostSh,
	"app":     model.HostApp,
	"desktop": model.HostApp,
	"t3":      model.HostT3,
	"orca":    model.HostOrca,
	"or":      model.HostOrca,
	"mira":    model.HostMira,
	"mr":      model.HostMira,
	"mirasim": model.HostMira,
	"kettu":   model.HostKettu,
	"kt":      model.HostKettu,
}

var engineAliases = map[string]string{
	"codex":       model.EngineCodex,
	"cdx":         model.EngineCodex,
	"claude":      model.EngineClaude,
	"cld":         model.EngineClaude,
	"workbuddy":   model.EngineWorkBuddy,
	"wkb":         model.EngineWorkBuddy,
	"codebuddy":   model.EngineCodeBuddy,
	"cdb":         model.EngineCodeBuddy,
	"agy":         model.EngineAgy,
	"antigravity": model.EngineAgy,
	"kimi":        model.EngineKimi,
	"kimiwork":    model.EngineKimi,
	"kim":         model.EngineKimi,
	"gemini":      model.EngineGemini,
	"gem":         model.EngineGemini,
}

var paramTable = []paramSpec{
	{name: "Source", position: 0, validValues: canonicalSources},
	{name: "Limit", aliases: []string{"n"}, position: 1, example: "例如 -n 20"},
	{name: "Host", position: -1, example: "例如 -host sh 或 -host sh,app"},
	{name: "Ai", aliases: []string{"engine", "agent"}, position: -1, example: "例如 -ai kimi 或 -ai claude,codex"},
	{name: "RootPath", position: -1, example: `例如 -RootPath D:\sessions`},
	{name: "DbPath", position: -1, example: `例如 -DbPath C:\Users\me\.workbuddy\workbuddy.db`},
	{name: "ShowCommands", aliases: []string{"c"}, isSwitch: true, position: -1},
	{name: "SessionIdLike", aliases: []string{"q"}, position: -1, example: "例如 -q 1f2e"},
	{name: "TitleLike", aliases: []string{"t"}, position: -1, example: "例如 -t 论文"},
	{name: "Global", aliases: []string{"g"}, isSwitch: true, position: -1},
	{name: "IncludeSubdirectories", aliases: []string{"r"}, isSwitch: true, position: -1},
	{name: "WorkspacePath", position: -1, example: `例如 -WorkspacePath D:\Work\Demo`},
	{name: "SessionId", aliases: []string{"s"}, position: -1, example: "例如 -s 1f2e3d"},
	{name: "SortBy", aliases: []string{"o"}, position: -1, validValues: []string{"LastActivity", "WorkspacePath", "Tokens", "Credits"}, example: "例如 -o LastActivity"},
	{name: "Type", position: -1, validValues: []string{"任务", "空间"}, example: "例如 -Type 任务"},
	{name: "HideStatus", isSwitch: true, position: -1},
	{name: "Tokens", isSwitch: true, position: -1},
	{name: "Credits", isSwitch: true, position: -1},
	{name: "ActualCredits", isSwitch: true, position: -1},
	{name: "NativeTitle", aliases: []string{"native-title", "cli-title"}, isSwitch: true, position: -1},
	{name: "Turns", isSwitch: true, position: -1},
	{name: "Requests", isSwitch: true, position: -1},
	{name: "FullSessionId", isSwitch: true, position: -1},
	{name: "WithinDays", aliases: []string{"d"}, position: -1, example: "例如 -d 7 或 -d 7d"},
	{name: "NoCache", aliases: []string{"no-cache"}, isSwitch: true, position: -1},
	{name: "CachePath", aliases: []string{"cache-path"}, position: -1, example: `例如 -CachePath D:\tmp\cache.db`},
	{name: "MainOnly", aliases: []string{"main-only", "no-subagents"}, isSwitch: true, position: -1},
	{name: "AsJson", aliases: []string{"json"}, isSwitch: true, position: -1},
	{name: "Help", aliases: []string{"h", "?"}, isSwitch: true, position: -1},
	{name: "Version", aliases: []string{"v"}, isSwitch: true, position: -1},
}

var (
	reNegNum   = regexp.MustCompile(`^-\d`)
	reInlineKV = regexp.MustCompile(`^([^:=]+)[:=](.*)$`)
	reDaysNum  = regexp.MustCompile(`^(\d+)d?$`)
)

// ArgError represents a user-facing Chinese argument validation error (exit code 1).
type ArgError struct {
	Msg string
}

func (e *ArgError) Error() string {
	t := strings.TrimSpace(e.Msg)
	if !strings.HasSuffix(t, "。") {
		t += "。"
	}
	return t + "运行 asq -h 查看完整参数说明。"
}

func argErr(format string, args ...any) error {
	return &ArgError{Msg: fmt.Sprintf(format, args...)}
}

func editDistance(a, b string) int {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	la, lb := len(ra), len(rb)
	if la == 0 {
		return lb
	}
	if lb == 0 {
		return la
	}
	prev := make([]int, lb+1)
	curr := make([]int, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = j
	}
	for i := 1; i <= la; i++ {
		curr[0] = i
		for j := 1; j <= lb; j++ {
			cost := 0
			if ra[i-1] != rb[j-1] {
				cost = 1
			}
			del := prev[j] + 1
			ins := curr[j-1] + 1
			sub := prev[j-1] + cost
			m := del
			if ins < m {
				m = ins
			}
			if sub < m {
				m = sub
			}
			curr[j] = m
		}
		prev, curr = curr, prev
	}
	return prev[lb]
}

type resolvedParam struct {
	kind       string // "Exact" | "Ambiguous" | "Missing"
	spec       *paramSpec
	candidates []string
}

func resolveParamToken(token string) resolvedParam {
	low := strings.ToLower(token)

	// 1) Exact match on name or alias
	for i := range paramTable {
		p := &paramTable[i]
		if strings.ToLower(p.name) == low {
			return resolvedParam{kind: "Exact", spec: p}
		}
		for _, al := range p.aliases {
			if strings.ToLower(al) == low {
				return resolvedParam{kind: "Exact", spec: p}
			}
		}
	}

	// 2) Prefix match on name or alias (PowerShell style)
	var prefixHits []*paramSpec
	seen := make(map[string]struct{})
	for i := range paramTable {
		p := &paramTable[i]
		if strings.HasPrefix(strings.ToLower(p.name), low) {
			if _, ok := seen[p.name]; !ok {
				seen[p.name] = struct{}{}
				prefixHits = append(prefixHits, p)
			}
			continue
		}
		for _, al := range p.aliases {
			if len(al) > 1 && strings.HasPrefix(strings.ToLower(al), low) {
				if _, ok := seen[p.name]; !ok {
					seen[p.name] = struct{}{}
					prefixHits = append(prefixHits, p)
				}
				break
			}
		}
	}
	if len(prefixHits) == 1 {
		return resolvedParam{kind: "Exact", spec: prefixHits[0]}
	}
	if len(prefixHits) > 1 {
		cands := make([]string, 0, len(prefixHits))
		for _, p := range prefixHits {
			cands = append(cands, p.name)
		}
		sort.Strings(cands)
		return resolvedParam{kind: "Ambiguous", candidates: cands}
	}

	// 3) Similar candidates via edit distance
	type scored struct {
		name string
		dist int
	}
	var best []scored
	minDist := 999
	for i := range paramTable {
		p := &paramTable[i]
		d := editDistance(low, p.name)
		for _, al := range p.aliases {
			if len(al) > 1 {
				if da := editDistance(low, al); da < d {
					d = da
				}
			}
		}
		maxAllowed := 2
		if len(low) >= 6 {
			maxAllowed = 3
		}
		if d <= maxAllowed {
			if d < minDist {
				minDist = d
				best = []scored{{name: p.name, dist: d}}
			} else if d == minDist {
				best = append(best, scored{name: p.name, dist: d})
			}
		}
	}
	cands := make([]string, 0, len(best))
	for _, s := range best {
		cands = append(cands, s.name)
	}
	sort.Strings(cands)
	if len(cands) > 3 {
		cands = cands[:3]
	}
	return resolvedParam{kind: "Missing", candidates: cands}
}

func isOptionToken(tok string) bool {
	return len(tok) > 1 && strings.HasPrefix(tok, "-") && !reNegNum.MatchString(tok)
}

func findValidCI(valid []string, val string) (string, bool) {
	for _, v := range valid {
		if strings.EqualFold(v, val) {
			return v, true
		}
	}
	return "", false
}

func validateSpecValue(spec *paramSpec, val string) (string, bool) {
	if canon, ok := findValidCI(spec.validValues, val); ok {
		return canon, true
	}
	if spec.name == "Source" {
		norm := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(val)), "/", ".")
		if canon, ok := findValidCI(spec.validValues, norm); ok {
			return canon, true
		}
		if mapped, ok := sourceAliases[norm]; ok {
			return mapped, true
		}
	}
	return "", false
}

func invalidSpecValueError(spec *paramSpec, label string) error {
	if spec.name == "Source" {
		return argErr(
			"%s 只能是：家族（codex / claude / workbuddy / codebuddy / agy / kimi / gemini）、入口（sh / app / t3 / orca / mira / kettu / all，兼容 cli / desktop / or / mr / kt）或细分来源（<入口>.<内核>，如 orca.agy、sh.codex、app.kimiwork、kettu.codebuddy；兼容斜杠与旧缩写）",
			label,
		)
	}
	return argErr("%s 只能填：%s", label, strings.Join(spec.validValues, " / "))
}

// ParseArgs parses CLI arguments with v1.7.5-compatible Chinese guardrails.
func ParseArgs(rawArgs []string, now time.Time) (*Options, error) {
	cwd, _ := os.Getwd()
	opts := &Options{
		Limit:         20,
		SortBy:        "LastActivity",
		WorkspacePath: cwd,
	}

	// Clean empty tokens
	args := make([]string, 0, len(rawArgs))
	for _, a := range rawArgs {
		if strings.TrimSpace(a) != "" {
			args = append(args, a)
		}
	}

	if len(args) == 0 {
		opts.Help = true
		return opts, nil
	}

	// Subcommand: asq cache <status|rebuild>
	if strings.EqualFold(args[0], "cache") {
		opts.Subcommand = "cache"
		opts.CacheOp = "status"
		for i := 1; i < len(args); i++ {
			t := strings.ToLower(args[i])
			switch {
			case t == "status" || t == "rebuild" || t == "clear":
				opts.CacheOp = t
			case t == "-h" || t == "--help" || t == "help" || t == "-?":
				opts.Help = true
				return opts, nil
			case (t == "-cachepath" || t == "--cache-path" || t == "-cache-path") && i+1 < len(args):
				opts.CachePath = args[i+1]
				i++
			default:
				return nil, argErr("cache 子命令只支持 status / rebuild（收到：%s）", args[i])
			}
		}
		return opts, nil
	}

	// Bare help/version words anywhere in positional slots
	named := make(map[string]string)
	seenTok := make(map[string]string)
	fromPos := make(map[string]bool)
	var usedSwitches []string

	posSlots := []*paramSpec{&paramTable[0], &paramTable[1]}
	posIdx := 0

	for i := 0; i < len(args); {
		tok := args[i]

		// Passthrough bare help / version words
		lowTok := strings.ToLower(tok)
		if lowTok == "help" || lowTok == "-?" || lowTok == "--help" || lowTok == "-help" || lowTok == "-h" {
			opts.Help = true
			i++
			continue
		}
		if lowTok == "version" || lowTok == "--version" || lowTok == "-version" || lowTok == "-v" {
			opts.Version = true
			i++
			continue
		}

		if !isOptionToken(tok) {
			for posIdx < len(posSlots) {
				if _, already := named[posSlots[posIdx].name]; already {
					posIdx++
				} else {
					break
				}
			}
			if posIdx < len(posSlots) {
				slot := posSlots[posIdx]
				if len(slot.validValues) > 0 {
					canon, ok := validateSpecValue(slot, tok)
					if !ok {
						return nil, invalidSpecValueError(slot, slot.name)
					}
					tok = canon
				}
				named[slot.name] = tok
				fromPos[slot.name] = true
				posIdx++
			} else {
				return nil, argErr("多余的位置参数「%s」，请检查参数写法", tok)
			}
			i++
			continue
		}

		body := strings.TrimPrefix(tok, "-")
		body = strings.TrimPrefix(body, "-")
		var inlineVal *string
		if m := reInlineKV.FindStringSubmatch(body); len(m) == 3 {
			body = m[1]
			v := m[2]
			inlineVal = &v
		}

		res := resolveParamToken(body)
		if res.kind == "Ambiguous" {
			prefixed := make([]string, len(res.candidates))
			for k, c := range res.candidates {
				prefixed[k] = "-" + c
			}
			return nil, argErr("参数 -%s 有多种可能的匹配：%s。请写出完整参数名", body, strings.Join(prefixed, "、"))
		}
		if res.kind == "Missing" {
			if len(res.candidates) > 0 {
				prefixed := make([]string, len(res.candidates))
				for k, c := range res.candidates {
					prefixed[k] = "-" + c
				}
				return nil, argErr("没有 -%s 这个参数；最接近的是 %s", body, strings.Join(prefixed, "、"))
			}
			return nil, argErr("没有 -%s 这个参数", body)
		}

		spec := res.spec
		if fromPos[spec.name] {
			return nil, argErr("%s 已经用位置参数写过一次了，又用 %s 写了一遍。两者只用一种写法即可", spec.name, tok)
		}
		if prevTok, dup := seenTok[spec.name]; dup {
			return nil, argErr("%s 与 %s 是同一个参数（参数名不分大小写、允许缩写），只写一次即可", prevTok, tok)
		}
		seenTok[spec.name] = tok

		if spec.isSwitch {
			val := "true"
			if inlineVal != nil {
				lv := strings.ToLower(*inlineVal)
				if lv == "false" || lv == "$false" || lv == "0" {
					val = "false"
				}
			}
			named[spec.name] = val
			if val == "true" {
				usedSwitches = append(usedSwitches, tok)
			}
			i++
			continue
		}

		var val string
		if inlineVal != nil {
			val = *inlineVal
			i++
		} else {
			if i+1 >= len(args) {
				return nil, argErr("%s 后面需要一个值，但命令到此结束。%s", tok, spec.example)
			}
			nextTok := args[i+1]
			if isOptionToken(nextTok) {
				return nil, argErr("%s 后面需要一个值，但它后面紧跟的是 %s（另一个参数）。%s", tok, nextTok, spec.example)
			}
			val = nextTok
			i += 2
		}

		if len(spec.validValues) > 0 {
			canon, ok := validateSpecValue(spec, val)
			if !ok {
				return nil, invalidSpecValueError(spec, tok)
			}
			val = canon
		}
		named[spec.name] = val
	}

	opts.UsedSwitches = usedSwitches

	if opts.Help || opts.Version {
		return opts, nil
	}

	// Apply parsed named values
	opts.Source = strings.ToLower(named["Source"])
	opts.RawHost = strings.TrimSpace(named["Host"])
	opts.RawAi = strings.TrimSpace(named["Ai"])
	opts.RootPath = named["RootPath"]
	opts.DbPath = named["DbPath"]
	opts.ShowCommands = named["ShowCommands"] == "true"
	opts.SessionIDLike = named["SessionIdLike"]
	opts.TitleLike = named["TitleLike"]
	opts.Global = named["Global"] == "true"
	opts.IncludeSubdirectories = named["IncludeSubdirectories"] == "true"
	if v, ok := named["WorkspacePath"]; ok && v != "" {
		opts.WorkspacePath = v
	}
	opts.SessionID = named["SessionId"]
	if v, ok := named["SortBy"]; ok && v != "" {
		opts.SortBy = v
	}
	opts.TypeFilter = named["Type"]
	opts.HideStatus = named["HideStatus"] == "true"
	opts.Tokens = named["Tokens"] == "true"
	opts.Credits = named["Credits"] == "true"
	opts.ActualCredits = named["ActualCredits"] == "true"
	opts.NativeTitle = named["NativeTitle"] == "true"
	opts.Turns = named["Turns"] == "true"
	opts.Requests = named["Requests"] == "true"
	opts.FullSessionID = named["FullSessionId"] == "true"
	opts.WithinDaysRaw = named["WithinDays"]
	opts.NoCache = named["NoCache"] == "true"
	opts.CachePath = named["CachePath"]
	opts.MainOnly = named["MainOnly"] == "true"
	opts.AsJson = named["AsJson"] == "true"

	if opts.Source == "" {
		opts.Source = model.SourceAll
		opts.SourceOmitted = true
	}

	if err := resolveDimensions(opts); err != nil {
		return nil, err
	}

	// Validate Limit (match v1.7.5 friendly error when a stray word lands in Limit slot)
	if rawLim, ok := named["Limit"]; ok {
		opts.LimitRaw = rawLim
		opts.LimitSet = true
		n, err := strconv.Atoi(strings.TrimSpace(rawLim))
		if err != nil {
			prefix := ""
			if len(usedSwitches) > 0 {
				prefix = strings.Join(usedSwitches, "、") + " "
			}
			return nil, argErr("%s参数错误：只接受数字条数（例如 -n 20），但收到「%s」。若要按关键词搜索请用 -q \"%s\"", prefix, rawLim, rawLim)
		}
		if n < 0 {
			return nil, argErr("-Limit / -n 不能为负数（收到：%d）", n)
		}
		opts.Limit = n
	}

	// Validate WithinDays (-d)
	if strings.TrimSpace(opts.WithinDaysRaw) != "" {
		start, end, err := parseWithinDays(opts.WithinDaysRaw, now)
		if err != nil {
			return nil, err
		}
		opts.WithinStart = start
		opts.WithinEnd = end
	}

	return opts, nil
}

func parseWithinDays(raw string, now time.Time) (*time.Time, *time.Time, error) {
	tok := strings.ToLower(strings.TrimSpace(raw))
	loc := now.Location()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)

	switch tok {
	case "today":
		s := today
		e := today.AddDate(0, 0, 1)
		return &s, &e, nil
	case "yesterday":
		s := today.AddDate(0, 0, -1)
		e := today
		return &s, &e, nil
	case "week":
		// Monday 00:00 (inclusive) -> next Monday 00:00 (exclusive)
		daysSinceMon := (int(now.Weekday()) + 6) % 7
		s := today.AddDate(0, 0, -daysSinceMon)
		e := s.AddDate(0, 0, 7)
		return &s, &e, nil
	case "month":
		s := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
		e := s.AddDate(0, 1, 0)
		return &s, &e, nil
	}

	if m := reDaysNum.FindStringSubmatch(tok); len(m) == 2 {
		days, err := strconv.Atoi(m[1])
		if err != nil || days < 1 {
			return nil, nil, argErr("-d 参数错误：天数需为不小于 1 的整数；本次输入：%s。可选 7 / 7d（滚动近 N 天）、today、yesterday、week、month", tok)
		}
		s := now.Add(-time.Duration(days) * 24 * time.Hour)
		return &s, nil, nil
	}
	return nil, nil, argErr("-d 参数错误：只接受天数（7 / 7d，滚动近 N 天）或关键字——today（今日）、yesterday（昨日）、week（本周，周一起）、month（本月，1 号起）；本次输入：%s", tok)
}

func HelpText() string {
	return fmt.Sprintf(`asq (%s) - 本机 Codex / Claude / WorkBuddy / CodeBuddy / Antigravity / Kimi / T3 Code / Orca / Mira / Kettu / Gemini 历史会话统一查询命令

用法:
  asq [来源] [条数] [选项]       （可省略来源，默认 all；裸敲 asq 显示帮助）
  asq cache <status|rebuild>

正交双维筛选（参数不区分大小写，支持逗号多选，可省略来源直接使用）:
  -host <入口>    按交互入口/宿主筛选：sh（别名 cli）/ app（别名 desktop）/ t3 / orca（别名 or）/ mira（别名 mr）/ kettu（别名 kt）
  -ai <内核>      按智能体内核筛选：codex / claude / workbuddy / codebuddy / agy / kimi / gemini
                  （兼容 -engine / -agent 别名，及 antigravity / kimiwork / cld / cdx / cdb / kim / gem / wkb 简写）

家族与快捷来源（与 -host / -ai 完全兼容）:
  codex        查询本机全部 Codex 会话（sh.codex / t3.codex / orca.codex / mira.codex / kettu.codex）
  claude       查询本机全部 Claude Code 会话（sh.claude / t3.claude / orca.claude / mira.claude / kettu.claude）
  workbuddy    查询本机 WorkBuddy 桌面端会话（app.workbuddy，~/.workbuddy/workbuddy.db 只读）
  codebuddy    查询本机全部 CodeBuddy 会话（sh.codebuddy / t3.codebuddy / orca.codebuddy / kettu.codebuddy）
  agy          查询本机全部 Antigravity 会话（sh.agy / app.agy / t3.agy / orca.agy / mira.agy / kettu.agy）
  antigravity  同 agy，查询全部 Antigravity 会话（仅查纯原生终端请用 asq sh.agy 或 asq agy -host sh）
  kimi         查询本机全部 Kimi 会话（sh.kimi / app.kimiwork / t3.kimi / orca.kimi / mira.kimi / kettu.kimi）
  gemini       查询本机 Google Gemini CLI 会话（sh.gemini，~/.gemini/tmp）
  sh, cli      全部终端直连 CLI 会话（sh.codex / sh.claude / sh.codebuddy / sh.agy / sh.kimi / sh.gemini）
  app, desktop 全部官方桌面端会话（app.workbuddy / app.agy / app.kimiwork）
  t3           T3 Code 下全部会话（t3.claude / t3.codex / t3.codebuddy / t3.agy / t3.kimi）
  orca, or     Orca 下全部会话（orca.claude / orca.codex / orca.codebuddy / orca.agy / orca.kimi）
  mira, mr     Mira 下全部托管会话（mira.claude / mira.codex / mira.agy / mira.kimi）
  kettu, kt    Kettu 下已关联原生会话（kettu.claude / kettu.codex / kettu.codebuddy / kettu.agy / kettu.kimi）
  all          跨客户端联合查询全部已安装数据源（传入任意 -选项 时可省略）

规范细分来源（零字典 <入口>.<内核>；输入同时兼容 <入口>/<内核> 与 or-*/mr-*/t3-*/kt-*/kimi-desktop 等别名）:
  终端直连:    sh.codex / sh.claude / sh.codebuddy / sh.agy / sh.kimi / sh.gemini
  官方桌面端:  app.workbuddy / app.agy / app.kimiwork
  工作台挂载:  t3.<内核> / orca.<内核> / mira.<内核> / kettu.<内核>（如 orca.agy、orca.codebuddy、kettu.kimi）

常用选项:
  -n, -Limit <N>             输出条数（默认 20；屏幕视图上限 200，-AsJson 导出无上限）
  -g, -Global                全局查询，不按当前工作目录筛选
  -r, -IncludeSubdirectories 当前目录及子目录
  -WorkspacePath <路径>      指定工作区筛选路径（默认当前目录）
  -q <词>                    按 SessionId / OrcaSessionId / KettuSessionId / Title / WorkspacePath 统一模糊检索
  -t, -TitleLike <词>        仅按 Title 模糊检索
  -s, -SessionId <id>        跨项目查看指定会话完整详情；传入 Orca 或 Kettu 会话编号时展示对应逻辑会话整链汇总
  -d, -WithinDays <值>       按最后活动时间筛选：today / yesterday / week / month / N / Nd
  -o, -SortBy <字段>         排序：LastActivity（默认）/ WorkspacePath / Tokens / Credits
  -c, -ShowCommands          详细视图（含路径、恢复命令与 6 字段 Token 明细）
  -AsJson                    输出紧凑 JSON 合约供脚本集成
  -FullSessionId             列表显示完整 SessionId（默认列头 ShortId 显示前缀缩写；开启后列头 FullSessionId 显示完整编号）
  -MainOnly, --main-only     仅显示主会话，隐藏子智能体（列表与 -s 查询均生效）
  -NoCache, --no-cache       绕过本地增量缓存直扫源文件
  -h, -?, --help             显示帮助
  -v, -Version               显示版本号

可选列表列开关:
  -Turns                     列表显示轮次数列 Turns（全来源支持，默认隐藏）
  -Requests                  列表显示请求数列 Requests（全来源支持，默认隐藏）
  -Credits                   列表显示显示积分列 Credits（WorkBuddy / CodeBuddy / t3 / orca / all，默认隐藏）
  -ActualCredits             列表显示实际积分列 ACredits（WorkBuddy / CodeBuddy / t3 / orca / all，默认隐藏）
  -NativeTitle               列表显示底层 CLI 原生标题列 NativeTitle（全来源支持，默认隐藏）
  -HideStatus                列表隐藏 Status 列（全来源支持，默认显示）
  -Tokens                    WorkBuddy 列表显示 Tokens 列（其余来源默认已显示）

WorkBuddy 专属选项:
  -Type <任务|空间>          按会话类型筛选
  -DbPath <路径>             指定 workbuddy.db 路径

数据源路径覆盖:
  -RootPath <路径>           指定单一数据根目录（测试隔离模式下同样限定元数据搜索范围）

示例:
  asq -g -n 10                       省略 all，直接查全局最近 10 条会话
  asq sh -g                          只看全部终端直连 CLI 会话（兼容 asq cli -g / -host sh）
  asq app -g                         只看全部官方桌面端（兼容 asq desktop -g / -host app）
  asq orca.agy -g                    仅查 Orca 下的 Antigravity 会话（兼容 orca/agy、or-agy）
  asq kettu -g                       查看 Kettu 下已关联原生会话（兼容 asq kt -g / -host kettu）
  asq app.kimiwork -g                仅查 Kimi Desktop 桌面端会话（兼容 kimi-desktop）
  asq orca -ai kimi,agy -g           只看 Orca 下的 Kimi 与 Antigravity 会话
  asq -s 6cacc3da -g                 传入 Orca 会话编号，查看跨引擎切换全链路与汇总 Tokens
  asq -s <kettu_session_id> -g       传入 Kettu 会话编号，查看其关联原生段整链汇总
  asq -s d6529f05 -g                 传入底层会话编号，查看单段完整详情与宿主归属
  asq workbuddy -g -Tokens -Credits  WorkBuddy 列表同时展示 Token 与显示积分
  asq cache status                   查看本地增量索引缓存状态

参数写错提示示例:
  缺值：asq workbuddy -n             -> 提示 -n 后面需要一个值（例如 -n 20）
  重复：asq workbuddy -Credits -cr   -> 提示二者为同一参数、只写一次
  拼错：asq workbuddy -tokn          -> 提示没有该参数，并给出最接近的 -Tokens
`, AppVersion)
}
