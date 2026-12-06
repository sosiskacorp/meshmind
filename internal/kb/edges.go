package kb

import (
	"fmt"
	"strings"
	"time"

	"meshmind/internal/store"
)

// CreateEdge creates or updates a custom directional relationship edge between two knowledge nodes.
func (m *Manager) CreateEdge(source, target, label, creator string) (store.CustomEdge, error) {
	if source == "" || target == "" || source == target {
		return store.CustomEdge{}, fmt.Errorf("укажите два разных узла для связи")
	}
	cleanLabel := strings.TrimSpace(label)
	if cleanLabel == "" {
		cleanLabel = "связан с"
	}
	if strings.TrimSpace(creator) == "" {
		creator = "Участник"
	}
	now := time.Now()
	edge := store.CustomEdge{
		ID:        "edge-" + shortHash(source+target+cleanLabel+now.String()),
		Source:    source,
		Target:    target,
		Label:     cleanLabel,
		CreatedBy: creator,
		CreatedAt: now,
		UpdatedAt: now,
	}

	err := m.store.Update(func(st *store.DBState) {
		for i, existing := range st.CustomEdges {
			if (existing.Source == source && existing.Target == target) ||
				(existing.Source == target && existing.Target == source) {
				existing.Label = cleanLabel
				existing.UpdatedAt = now
				st.CustomEdges[i] = existing
				edge = existing
				return
			}
		}
		st.CustomEdges = append(st.CustomEdges, edge)
	})
	return edge, err
}

// UpdateEdge renames an existing manual edge label.
func (m *Manager) UpdateEdge(edgeID, label string) (store.CustomEdge, error) {
	clean := strings.TrimSpace(label)
	if clean == "" {
		return store.CustomEdge{}, fmt.Errorf("подпись связи не может быть пустой")
	}
	var updated store.CustomEdge
	found := false
	err := m.store.Update(func(st *store.DBState) {
		for i, e := range st.CustomEdges {
			if e.ID == edgeID {
				e.Label = clean
				e.UpdatedAt = time.Now()
				st.CustomEdges[i] = e
				updated = e
				found = true
				return
			}
		}
	})
	if err != nil {
		return store.CustomEdge{}, err
	}
	if !found {
		return store.CustomEdge{}, fmt.Errorf("связь не найдена")
	}
	return updated, nil
}

// DeleteEdge deletes a manual edge by ID, or hides an auto-generated semantic edge by source/target pair.
func (m *Manager) DeleteEdge(edgeID, source, target string) error {
	return m.store.Update(func(st *store.DBState) {
		if edgeID != "" {
			next := make([]store.CustomEdge, 0, len(st.CustomEdges))
			removed := false
			for _, e := range st.CustomEdges {
				if e.ID == edgeID {
					removed = true
					continue
				}
				next = append(next, e)
			}
			st.CustomEdges = next
			if removed {
				return
			}
		}
		if source != "" && target != "" {
			pair := normalizePair(source, target)
			for _, h := range st.HiddenEdges {
				if h == pair {
					return
				}
			}
			st.HiddenEdges = append(st.HiddenEdges, pair)
		}
	})
}

func normalizePair(a, b string) string {
	if a <= b {
		return a + "|" + b
	}
	return b + "|" + a
}
