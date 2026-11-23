package workflow

import (
	"context"

	"dianying.local/backend/internal/kernel"
)

type CompositionSource struct {
	GraphID string
	Scope   DAGScope
	Node    DAGNodeSpec
}

func IsCompositionJobKind(kind string) bool {
	return kind == "compose" || kind == TaskWaitRecoveryCompose
}

// CompositionSourceTx identifies the immutable logical node, excluding the
// mutable recovery head and physical job identity.
func CompositionSourceTx(ctx context.Context, s DAGStore, wid, graph, key string) (CompositionSource, error) {
	if s == nil || !runUUID.MatchString(wid) || !runUUID.MatchString(graph) || !dagKey.MatchString(key) {
		return CompositionSource{}, kernel.ErrInvalid
	}
	g, err := s.ReadDAG(ctx, wid, graph)
	if err != nil {
		return CompositionSource{}, err
	}
	p, err := readDAGPlan(ctx, s, g)
	if err != nil {
		return CompositionSource{}, err
	}
	for _, node := range p.Nodes {
		if node.Key == key {
			if !IsCompositionJobKind(node.Kind) {
				return CompositionSource{}, kernel.ErrConflict
			}
			return CompositionSource{GraphID: g.ID, Scope: g.Scope, Node: node}, nil
		}
	}
	return CompositionSource{}, kernel.ErrNotFound
}
