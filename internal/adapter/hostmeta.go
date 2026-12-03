package adapter

import (
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/orcameta"
	"github.com/iuuunlyk/AgentSessionQuery/internal/adapter/t3meta"
)

// HostedMeta holds resolved host attribution (Orca or T3 Code) for a session.
type HostedMeta struct {
	Matched     bool
	Source      string
	Title       string
	Status      string
	AdoptedFrom string
}

// ResolveHostedMeta resolves whether a session (or its subagent parent) belongs to Orca or T3 Code.
func ResolveHostedMeta(
	provider string,
	sessionID string,
	parentID string,
	isSubagent bool,
	nativeSrc string,
	t3Src string,
	orcaSrc string,
	t3Idx *t3meta.Index,
	orcaIdx *orcameta.Index,
) HostedMeta {
	if orcaIdx != nil {
		if info, ok := orcaIdx.Lookup(provider, sessionID); ok {
			out := HostedMeta{
				Matched: true,
				Source:  orcaSrc,
			}
			if !isSubagent {
				out.Title = info.Title
				out.Status = info.Status
				if info.Origin == "adopted" {
					out.AdoptedFrom = nativeSrc + " -> orca"
				}
			}
			return out
		}
		if isSubagent && parentID != "" {
			if _, ok := orcaIdx.Lookup(provider, parentID); ok {
				return HostedMeta{Matched: true, Source: orcaSrc}
			}
		}
	}

	if t3Idx != nil {
		if info, ok := t3Idx.Lookup(provider, sessionID); ok {
			out := HostedMeta{
				Matched: true,
				Source:  t3Src,
			}
			if !isSubagent {
				out.Title = info.Title
				out.Status = info.Status
			}
			return out
		}
		if isSubagent && parentID != "" {
			if _, ok := t3Idx.Lookup(provider, parentID); ok {
				return HostedMeta{Matched: true, Source: t3Src}
			}
		}
	}

	return HostedMeta{Source: nativeSrc}
}
