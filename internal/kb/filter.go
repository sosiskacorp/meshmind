package kb

import (
	"sort"
	"strings"
	"time"

	"meshmind/internal/search"
	"meshmind/internal/store"
)

// SessionDocIDs returns the set of indexed document IDs belonging to sessionID.
func (m *Manager) SessionDocIDs(sessionID string) map[string]bool {
	items := m.FilterMaterials(FilterParams{SessionID: store.NormalizeSessionID(sessionID)})
	out := make(map[string]bool, len(items))
	for _, it := range items {
		out[it.ID] = true
	}
	return out
}

func (m *Manager) GetMaterial(id string) (MaterialView, bool) {
	list := m.FilterMaterials(FilterParams{})
	for _, item := range list {
		if item.ID == id {
			return item, true
		}
	}
	return MaterialView{}, false
}

// FilterMaterials returns materials matching all simultaneously supplied filter criteria.
func (m *Manager) FilterMaterials(f FilterParams) []MaterialView {
	docs := m.indexer.Snapshot().Docs
	m.ReconcileWithDocs(docs)
	st := m.store.Snapshot()

	catNames := make(map[string]string, len(st.Categories))
	for _, c := range st.Categories {
		catNames[c.ID] = c.Name
	}
	topNames := make(map[string]string, len(st.Topics))
	for _, t := range st.Topics {
		topNames[t.ID] = t.Name
	}

	qLower := strings.ToLower(strings.TrimSpace(f.Query))
	var fromTime, toTime time.Time
	hasFrom := false
	hasTo := false
	if f.DateFrom != "" {
		if t, err := time.Parse("2006-01-02", f.DateFrom); err == nil {
			fromTime = t
			hasFrom = true
		}
	}
	if f.DateTo != "" {
		if t, err := time.Parse("2006-01-02", f.DateTo); err == nil {
			toTime = t.Add(24*time.Hour - time.Nanosecond)
			hasTo = true
		}
	}

	filterBySession := strings.TrimSpace(f.SessionID) != ""
	targetSessionID := store.NormalizeSessionID(f.SessionID)

	var out []MaterialView
	for _, d := range docs {
		if _, deleted := st.DeletedMaterials[d.ID]; deleted {
			continue
		}
		meta := st.Materials[d.ID]
		metaSID := store.NormalizeSessionID(meta.SessionID)

		if filterBySession && metaSID != targetSessionID {
			continue
		}
		if f.CategoryID != "" && meta.CategoryID != f.CategoryID {
			continue
		}
		if f.TopicID != "" && meta.TopicID != f.TopicID {
			continue
		}
		if f.AuthorID != "" && meta.AuthorID != f.AuthorID {
			continue
		}
		if hasFrom && meta.CreatedAt.Before(fromTime) {
			continue
		}
		if hasTo && meta.CreatedAt.After(toTime) {
			continue
		}
		if len(f.Tags) > 0 && !hasAllTags(meta.Tags, f.Tags) {
			continue
		}
		if qLower != "" {
			inTitle := strings.Contains(strings.ToLower(meta.Title), qLower) || strings.Contains(strings.ToLower(d.RelPath), qLower)
			inContent := strings.Contains(strings.ToLower(d.Content), qLower)
			if !inTitle && !inContent {
				continue
			}
		}

		out = append(out, MaterialView{
			ID:             d.ID,
			SessionID:      metaSID,
			Title:          meta.Title,
			Name:           d.Name,
			RelPath:        d.RelPath,
			Ext:            d.Ext,
			Content:        d.Content,
			Hash:           d.Hash,
			WordCount:      d.WordCount,
			AuthorID:       meta.AuthorID,
			AuthorName:     meta.AuthorName,
			CreatedAt:      meta.CreatedAt,
			LastEditorID:   meta.LastEditorID,
			LastEditorName: meta.LastEditorName,
			UpdatedAt:      meta.UpdatedAt,
			CategoryID:     meta.CategoryID,
			CategoryName:   catNames[meta.CategoryID],
			TopicID:        meta.TopicID,
			TopicName:      topNames[meta.TopicID],
			Tags:           meta.Tags,
		})
	}

	sort.Slice(out, func(i, j int) bool {
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

// FilterGraph restricts a Knowledge Graph to filtered nodes, removes hidden auto-edges, and merges manual edges.
func (m *Manager) FilterGraph(full search.GraphData, filtered []MaterialView) search.GraphData {
	st := m.store.Snapshot()
	allowed := make(map[string]bool, len(filtered))
	for _, item := range filtered {
		allowed[item.ID] = true
	}

	hiddenSet := make(map[string]bool, len(st.HiddenEdges))
	for _, pair := range st.HiddenEdges {
		hiddenSet[pair] = true
	}

	nodes := make([]search.GraphNode, 0, len(filtered))
	for _, n := range full.Nodes {
		if allowed[n.ID] {
			nodes = append(nodes, n)
		}
	}

	manualPairs := make(map[string]bool, len(st.CustomEdges))
	edges := make([]search.GraphEdge, 0)

	for _, ce := range st.CustomEdges {
		if allowed[ce.Source] && allowed[ce.Target] {
			manualPairs[normalizePair(ce.Source, ce.Target)] = true
			edges = append(edges, search.GraphEdge{
				ID:     ce.ID,
				Source: ce.Source,
				Target: ce.Target,
				Weight: 1.0,
				Label:  ce.Label,
				Manual: true,
			})
		}
	}

	for _, e := range full.Edges {
		if !allowed[e.Source] || !allowed[e.Target] {
			continue
		}
		pair := normalizePair(e.Source, e.Target)
		if hiddenSet[pair] || manualPairs[pair] {
			continue
		}
		edges = append(edges, e)
	}

	return search.GraphData{Nodes: nodes, Edges: edges}
}

func hasAllTags(docTags []string, required []string) bool {
	set := make(map[string]bool, len(docTags))
	for _, t := range docTags {
		set[strings.ToLower(strings.TrimSpace(t))] = true
	}
	for _, req := range required {
		r := strings.ToLower(strings.TrimSpace(req))
		if r != "" && !set[r] {
			return false
		}
	}
	return true
}
