package cli

import (
	"strings"

	"github.com/iuuunlyk/AgentSessionQuery/internal/model"
)

func toStringSet(items []string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[it] = true
	}
	return m
}

func intersectOrdered(canonicalOrder, a, b []string) []string {
	setA := toStringSet(a)
	setB := toStringSet(b)
	var out []string
	for _, c := range canonicalOrder {
		if setA[c] && setB[c] {
			out = append(out, c)
		}
	}
	return out
}

func parseMultiFilter(raw string, aliases map[string]string, canonicalOrder []string, flagName, validHint string) ([]string, error) {
	cleaned := strings.ReplaceAll(strings.TrimSpace(raw), "，", ",")
	if cleaned == "" {
		return nil, argErr("%s 后面需要一个值（可选：%s，支持逗号多选）", flagName, validHint)
	}
	parts := strings.Split(cleaned, ",")
	picked := make(map[string]bool, len(parts))
	for _, p := range parts {
		tok := strings.ToLower(strings.TrimSpace(p))
		if tok == "" {
			return nil, argErr("%s 参数包含空项（收到：%s），请检查逗号写法", flagName, raw)
		}
		canon, ok := aliases[tok]
		if !ok {
			return nil, argErr("%s 只能填：%s（支持逗号多选）；本次收到：%s", flagName, validHint, strings.TrimSpace(p))
		}
		picked[canon] = true
	}
	var out []string
	for _, c := range canonicalOrder {
		if picked[c] {
			out = append(out, c)
		}
	}
	return out, nil
}

func positionalDimensions(src string) ([]string, []string) {
	switch src {
	case "", model.SourceAll:
		return model.AllEngines, model.AllHosts
	case model.SourceCodex, model.SourceClaude, model.SourceWorkBuddy,
		model.SourceCodeBuddy, model.SourceAgy, model.SourceKimi, model.SourceGemini:
		return []string{src}, model.AllHosts
	case model.SourceAntigravity:
		return []string{model.EngineAgy}, model.AllHosts
	case model.SourceAgyDesktop:
		return []string{model.EngineAgy}, []string{model.HostDesktop}
	case model.SourceKimiDesktop:
		return []string{model.EngineKimi}, []string{model.HostDesktop}
	case model.SourceT3:
		return model.AllEngines, []string{model.HostT3}
	case model.SourceOrca:
		return model.AllEngines, []string{model.HostOrca}
	case model.SourceMira:
		return model.AllEngines, []string{model.HostMira}
	default:
		eng := model.SourceEngine(src)
		host := model.SourceHost(src)
		if eng != "" && host != "" {
			return []string{eng}, []string{host}
		}
		return model.AllEngines, model.AllHosts
	}
}

func resolveDimensions(opts *Options) error {
	effEngines, effHosts := positionalDimensions(opts.Source)

	if opts.RawAi != "" {
		flagEngines, err := parseMultiFilter(
			opts.RawAi,
			engineAliases,
			model.AllEngines,
			"-ai",
			"codex / claude / workbuddy / codebuddy / agy / kimi / gemini",
		)
		if err != nil {
			return err
		}
		inter := intersectOrdered(model.AllEngines, effEngines, flagEngines)
		if len(inter) == 0 {
			return argErr("参数冲突：来源「%s」与 -ai「%s」没有交集", opts.Source, opts.RawAi)
		}
		effEngines = inter
	}

	if opts.RawHost != "" {
		flagHosts, err := parseMultiFilter(
			opts.RawHost,
			hostAliases,
			model.AllHosts,
			"-host",
			"cli / desktop（或 app）/ t3 / orca（或 or）/ mira（或 mr）",
		)
		if err != nil {
			return err
		}
		inter := intersectOrdered(model.AllHosts, effHosts, flagHosts)
		if len(inter) == 0 {
			return argErr("参数冲突：来源「%s」与 -host「%s」没有交集", opts.Source, opts.RawHost)
		}
		effHosts = inter
	}

	engSet := toStringSet(effEngines)
	hostSet := toStringSet(effHosts)
	matchedEng := make(map[string]bool)
	matchedHost := make(map[string]bool)
	matchedCount := 0
	for _, cs := range model.AllConcreteSources {
		e := model.SourceEngine(cs)
		h := model.SourceHost(cs)
		if engSet[e] && hostSet[h] {
			matchedEng[e] = true
			matchedHost[h] = true
			matchedCount++
		}
	}

	if matchedCount == 0 {
		availSet := make(map[string]bool)
		for _, cs := range model.AllConcreteSources {
			if engSet[model.SourceEngine(cs)] {
				availSet[model.SourceHost(cs)] = true
			}
		}
		var availHosts []string
		for _, h := range model.AllHosts {
			if availSet[h] {
				availHosts = append(availHosts, h)
			}
		}
		return argErr(
			"参数组合无匹配数据源：智能体（%s）当前不支持宿主（%s）；可用宿主：%s",
			strings.Join(effEngines, " / "),
			strings.Join(effHosts, " / "),
			strings.Join(availHosts, " / "),
		)
	}

	var finalEngines, finalHosts []string
	for _, e := range model.AllEngines {
		if matchedEng[e] {
			finalEngines = append(finalEngines, e)
		}
	}
	for _, h := range model.AllHosts {
		if matchedHost[h] {
			finalHosts = append(finalHosts, h)
		}
	}
	opts.Engines = finalEngines
	opts.Hosts = finalHosts
	return nil
}

func resolveEmptyTargetLabel(opts *Options) string {
	if opts.RawAi == "" && opts.RawHost == "" {
		switch opts.Source {
		case model.SourceAntigravity:
			return "Antigravity (agy)"
		case model.SourceAgyDesktop:
			return "Antigravity Desktop"
		case model.SourceT3Agy:
			return "T3 Code (Antigravity)"
		case model.SourceT3Claude:
			return "T3 Code (Claude)"
		case model.SourceT3Codex:
			return "T3 Code (Codex)"
		case model.SourceT3CB:
			return "T3 Code (CodeBuddy)"
		case model.SourceT3Kimi:
			return "T3 Code (Kimi)"
		case model.SourceT3:
			return "T3 Code"
		case model.SourceOrcaAgy:
			return "Orca (Antigravity)"
		case model.SourceOrcaClaude:
			return "Orca (Claude)"
		case model.SourceOrcaCodex:
			return "Orca (Codex)"
		case model.SourceOrcaCB:
			return "Orca (CodeBuddy)"
		case model.SourceOrcaKimi:
			return "Orca (Kimi)"
		case model.SourceOrca:
			return "Orca"
		case model.SourceMiraAgy:
			return "Mira (Antigravity)"
		case model.SourceMiraClaude:
			return "Mira (Claude)"
		case model.SourceMiraCodex:
			return "Mira (Codex)"
		case model.SourceMiraKimi:
			return "Mira (Kimi)"
		case model.SourceMira:
			return "Mira"
		case model.SourceKimiDesktop:
			return "Kimi Desktop"
		default:
			return ""
		}
	}
	if len(opts.Engines) == len(model.AllEngines) {
		return strings.Join(opts.Hosts, "/")
	}
	if len(opts.Hosts) == len(model.AllHosts) {
		return strings.Join(opts.Engines, "/")
	}
	return strings.Join(opts.Engines, "/") + " (" + strings.Join(opts.Hosts, "/") + ")"
}
