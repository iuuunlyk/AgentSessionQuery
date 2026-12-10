package adapter

import (
	"sort"
	"strings"

	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/mirameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/orcameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/t3meta"
)

// HostedMeta holds resolved host attribution (T3 Code, Orca, or Mira) for a session.
type HostedMeta struct {
	Matched       bool
	Source        string
	Title         string
	FallbackTitle string
	Workdir       string
	Status        string
	AdoptedFrom   string
}

type hostCandidate struct {
	hostName      string
	source        string
	title         string
	fallbackTitle string
	workdir       string
	status        string
	updatedAtMS   int64
	adopted       bool
	priority      int
}

func gatherHostCandidates(
	provider string,
	id string,
	orcaSrc string,
	t3Src string,
	miraSrc string,
	t3Idx *t3meta.Index,
	orcaIdx *orcameta.Index,
	miraIdx *mirameta.Index,
) []hostCandidate {
	var cands []hostCandidate
	if orcaIdx != nil && orcaSrc != "" {
		if info, ok := orcaIdx.Lookup(provider, id); ok {
			cands = append(cands, hostCandidate{
				hostName:    "orca",
				source:      orcaSrc,
				title:       info.Title,
				status:      info.Status,
				updatedAtMS: info.UpdatedAtMS,
				adopted:     info.Origin == "adopted",
				priority:    2,
			})
		}
	}
	if miraIdx != nil && miraSrc != "" {
		if info, ok := miraIdx.Lookup(provider, id); ok {
			cands = append(cands, hostCandidate{
				hostName:      "mira",
				source:        miraSrc,
				title:         info.Title,
				fallbackTitle: info.FallbackTitle,
				workdir:       info.Workdir,
				status:        info.Status,
				updatedAtMS:   info.UpdatedAtMS,
				priority:      3,
			})
		}
	}
	if t3Idx != nil && t3Src != "" {
		if info, ok := t3Idx.Lookup(provider, id); ok {
			cands = append(cands, hostCandidate{
				hostName: "t3",
				source:   t3Src,
				title:    info.Title,
				status:   info.Status,
				priority: 1,
			})
		}
	}
	return cands
}

func pickWinningHost(cands []hostCandidate) hostCandidate {
	sorted := make([]hostCandidate, len(cands))
	copy(sorted, cands)
	sort.SliceStable(sorted, func(i, j int) bool {
		a, b := sorted[i], sorted[j]
		aRun, bRun := a.status == "running", b.status == "running"
		if aRun != bRun {
			return aRun
		}
		if a.updatedAtMS != b.updatedAtMS {
			return a.updatedAtMS > b.updatedAtMS
		}
		return a.priority > b.priority
	})
	return sorted[0]
}

// ResolveHostedMeta resolves whether a session (or its subagent parent) belongs to Orca, Mira, or T3 Code.
// When multiple hosts have records for the same native session ID, the actively running or most recently
// updated host wins, and prior host hops are preserved in AdoptedFrom.
func ResolveHostedMeta(
	provider string,
	sessionID string,
	parentID string,
	isSubagent bool,
	nativeSrc string,
	t3Src string,
	orcaSrc string,
	miraSrc string,
	t3Idx *t3meta.Index,
	orcaIdx *orcameta.Index,
	miraIdx *mirameta.Index,
) HostedMeta {
	cands := gatherHostCandidates(provider, sessionID, orcaSrc, t3Src, miraSrc, t3Idx, orcaIdx, miraIdx)
	if len(cands) == 0 && isSubagent && parentID != "" {
		cands = gatherHostCandidates(provider, parentID, orcaSrc, t3Src, miraSrc, t3Idx, orcaIdx, miraIdx)
		if len(cands) > 0 {
			winner := pickWinningHost(cands)
			return HostedMeta{Matched: true, Source: winner.source}
		}
		return HostedMeta{Source: nativeSrc}
	}
	if len(cands) == 0 {
		return HostedMeta{Source: nativeSrc}
	}

	winner := pickWinningHost(cands)
	out := HostedMeta{
		Matched: true,
		Source:  winner.source,
	}
	if isSubagent {
		return out
	}

	out.Title = winner.title
	out.FallbackTitle = winner.fallbackTitle
	out.Workdir = winner.workdir
	out.Status = winner.status

	if len(cands) == 1 {
		if winner.adopted {
			out.AdoptedFrom = nativeSrc + " -> " + winner.hostName
		}
		return out
	}

	// Multi-host history: order prior hosts chronologically then append winner.
	var priors []hostCandidate
	for _, c := range cands {
		if c.hostName != winner.hostName {
			priors = append(priors, c)
		}
	}
	sort.SliceStable(priors, func(i, j int) bool {
		if priors[i].updatedAtMS != priors[j].updatedAtMS {
			return priors[i].updatedAtMS < priors[j].updatedAtMS
		}
		return priors[i].priority < priors[j].priority
	})
	var trail []string
	if len(priors) > 0 && priors[0].adopted {
		trail = append(trail, nativeSrc)
	}
	for _, p := range priors {
		trail = append(trail, p.hostName)
	}
	trail = append(trail, winner.hostName)
	out.AdoptedFrom = strings.Join(trail, " -> ")
	return out
}
