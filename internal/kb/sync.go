package kb

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"meshmind/internal/store"
)

// SyncMaterial carries both metadata and raw file text for P2P KB synchronization.
type SyncMaterial struct {
	Meta    store.MaterialMeta `json:"meta"`
	Content string             `json:"content"`
}

// SyncBundle is exchanged between P2P peers to keep taxonomy, materials, edges, and deletions in sync.
type SyncBundle struct {
	NodeID           string               `json:"nodeId"`
	Categories       []store.Category     `json:"categories"`
	Topics           []store.Topic        `json:"topics"`
	Materials        []SyncMaterial       `json:"materials"`
	DeletedMaterials map[string]time.Time `json:"deletedMaterials,omitempty"`
	CustomEdges      []store.CustomEdge   `json:"customEdges,omitempty"`
	HiddenEdges      []string             `json:"hiddenEdges,omitempty"`
}

// BuildSyncBundle packages all categories, topics, materials, tombstones, and graph edges for P2P sharing.
func (m *Manager) BuildSyncBundle(nodeID string) SyncBundle {
	docs := m.indexer.Snapshot().Docs
	m.ReconcileWithDocs(docs)
	st := m.store.Snapshot()

	mats := make([]SyncMaterial, 0, len(docs))
	for _, d := range docs {
		if _, deleted := st.DeletedMaterials[d.ID]; deleted {
			continue
		}
		meta := st.Materials[d.ID]
		mats = append(mats, SyncMaterial{
			Meta:    meta,
			Content: d.Content,
		})
	}
	return SyncBundle{
		NodeID:           nodeID,
		Categories:       st.Categories,
		Topics:           st.Topics,
		Materials:        mats,
		DeletedMaterials: st.DeletedMaterials,
		CustomEdges:      st.CustomEdges,
		HiddenEdges:      st.HiddenEdges,
	}
}

// MergeSyncBundle applies incoming categories, topics, materials, tombstones, and edges from a P2P peer.
func (m *Manager) MergeSyncBundle(bundle SyncBundle) (int, error) {
	updatedCount := 0

	err := m.store.Update(func(st *store.DBState) {
		catByID := make(map[string]bool, len(st.Categories))
		for _, c := range st.Categories {
			catByID[c.ID] = true
		}
		for _, c := range bundle.Categories {
			if !catByID[c.ID] {
				st.Categories = append(st.Categories, c)
				catByID[c.ID] = true
			}
		}

		topByID := make(map[string]bool, len(st.Topics))
		for _, t := range st.Topics {
			topByID[t.ID] = true
		}
		for _, t := range bundle.Topics {
			if !topByID[t.ID] {
				st.Topics = append(st.Topics, t)
				topByID[t.ID] = true
			}
		}

		for delID, delAt := range bundle.DeletedMaterials {
			localMeta, hasLocal := st.Materials[delID]
			if hasLocal && localMeta.UpdatedAt.After(delAt) {
				continue
			}
			if prevDel, ok := st.DeletedMaterials[delID]; !ok || delAt.After(prevDel) {
				st.DeletedMaterials[delID] = delAt
			}
			if hasLocal {
				if localMeta.RelPath != "" {
					_ = os.Remove(filepath.Join(m.vaultDir, filepath.FromSlash(localMeta.RelPath)))
				}
				delete(st.Materials, delID)
				updatedCount++
			}
		}

		for _, incoming := range bundle.Materials {
			meta := incoming.Meta
			if meta.RelPath == "" {
				continue
			}
			if delAt, deleted := st.DeletedMaterials[meta.ID]; deleted && !meta.UpdatedAt.After(delAt) {
				continue
			}
			cleanRel := filepath.ToSlash(filepath.Clean(meta.RelPath))
			if strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) {
				continue
			}

			local, exists := st.Materials[meta.ID]
			if !exists || incoming.Meta.UpdatedAt.After(local.UpdatedAt) {
				diskPath := filepath.Join(m.vaultDir, filepath.FromSlash(cleanRel))
				if mkErr := os.MkdirAll(filepath.Dir(diskPath), 0o755); mkErr == nil {
					if wErr := os.WriteFile(diskPath, []byte(incoming.Content), 0o644); wErr == nil {
						if exists {
							meta.AuthorID = local.AuthorID
							meta.AuthorName = local.AuthorName
							meta.CreatedAt = local.CreatedAt
						}
						meta.RelPath = cleanRel
						delete(st.DeletedMaterials, meta.ID)
						st.Materials[meta.ID] = meta
						updatedCount++
					}
				}
			}
		}

		edgeIdx := make(map[string]int, len(st.CustomEdges))
		for i, e := range st.CustomEdges {
			edgeIdx[e.ID] = i
		}
		for _, ce := range bundle.CustomEdges {
			if _, srcDel := st.DeletedMaterials[ce.Source]; srcDel {
				continue
			}
			if _, dstDel := st.DeletedMaterials[ce.Target]; dstDel {
				continue
			}
			if idx, ok := edgeIdx[ce.ID]; ok {
				if ce.UpdatedAt.After(st.CustomEdges[idx].UpdatedAt) {
					st.CustomEdges[idx] = ce
					updatedCount++
				}
			} else {
				st.CustomEdges = append(st.CustomEdges, ce)
				edgeIdx[ce.ID] = len(st.CustomEdges) - 1
				updatedCount++
			}
		}

		hiddenSet := make(map[string]bool, len(st.HiddenEdges))
		for _, h := range st.HiddenEdges {
			hiddenSet[h] = true
		}
		for _, h := range bundle.HiddenEdges {
			if !hiddenSet[h] {
				st.HiddenEdges = append(st.HiddenEdges, h)
				hiddenSet[h] = true
			}
		}
	})
	if err != nil {
		return 0, err
	}

	if updatedCount > 0 {
		_, _ = m.indexer.ScanOnce()
	}
	return updatedCount, nil
}
