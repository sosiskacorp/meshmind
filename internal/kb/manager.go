package kb

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"meshmind/internal/indexer"
	"meshmind/internal/search"
	"meshmind/internal/store"
)

var nonSlugRe = regexp.MustCompile(`[^a-zA-Z0-9а-яА-ЯёЁ_-]+`)

// FilterParams defines simultaneous multi-filter criteria for KB materials & visual graph.
type FilterParams struct {
	Query      string
	CategoryID string
	TopicID    string
	AuthorID   string
	Tags       []string
	DateFrom   string
	DateTo     string
}

// AuthorSummary represents a unique author for filter dropdowns.
type AuthorSummary struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// TaxonomyResponse groups all categories, topics, authors, and tags.
type TaxonomyResponse struct {
	Categories []store.Category `json:"categories"`
	Topics     []store.Topic    `json:"topics"`
	Authors    []AuthorSummary  `json:"authors"`
	Tags       []string         `json:"tags"`
}

// MaterialView combines indexed document content with full persisted KB metadata.
type MaterialView struct {
	ID             string    `json:"id"`
	Title          string    `json:"title"`
	Name           string    `json:"name"`
	RelPath        string    `json:"relPath"`
	Ext            string    `json:"ext"`
	Content        string    `json:"content"`
	Hash           string    `json:"hash"`
	WordCount      int       `json:"wordCount"`
	AuthorID       string    `json:"authorId"`
	AuthorName     string    `json:"authorName"`
	CreatedAt      time.Time `json:"createdAt"`
	LastEditorID   string    `json:"lastEditorId"`
	LastEditorName string    `json:"lastEditorName"`
	UpdatedAt      time.Time `json:"updatedAt"`
	CategoryID     string    `json:"categoryId"`
	CategoryName   string    `json:"categoryName"`
	TopicID        string    `json:"topicId"`
	TopicName      string    `json:"topicName"`
	Tags           []string  `json:"tags"`
}

// CreateMaterialReq holds inputs for creating a new material.
type CreateMaterialReq struct {
	Title      string   `json:"title"`
	Content    string   `json:"content"`
	CategoryID string   `json:"categoryId"`
	TopicID    string   `json:"topicId"`
	Tags       []string `json:"tags"`
	AuthorID   string   `json:"authorId"`
	AuthorName string   `json:"authorName"`
}

// UpdateMaterialReq holds inputs for editing an existing material.
type UpdateMaterialReq struct {
	Title      string   `json:"title"`
	Content    string   `json:"content"`
	CategoryID string   `json:"categoryId"`
	TopicID    string   `json:"topicId"`
	Tags       []string `json:"tags"`
	EditorID   string   `json:"editorId"`
	EditorName string   `json:"editorName"`
}

// SyncMaterial carries both metadata and raw file text for P2P KB synchronization.
type SyncMaterial struct {
	Meta    store.MaterialMeta `json:"meta"`
	Content string             `json:"content"`
}

// SyncBundle is exchanged between P2P peers to keep taxonomy & materials in sync.
type SyncBundle struct {
	NodeID     string           `json:"nodeId"`
	Categories []store.Category `json:"categories"`
	Topics     []store.Topic    `json:"topics"`
	Materials  []SyncMaterial   `json:"materials"`
}

// Manager coordinates KB taxonomy, material CRUD, multi-filtering, and P2P sync.
type Manager struct {
	vaultDir string
	store    *store.Store
	indexer  *indexer.Indexer
}

func NewManager(vaultDir string, st *store.Store, idx *indexer.Indexer) *Manager {
	m := &Manager{
		vaultDir: vaultDir,
		store:    st,
		indexer:  idx,
	}
	m.ensureDefaults()
	return m
}

func (m *Manager) ensureDefaults() {
	snap := m.store.Snapshot()
	if len(snap.Categories) == 0 {
		now := time.Now()
		cats := []store.Category{
			{ID: "cat-arch", Name: "Архитектура", Color: "#38bdf8", CreatedAt: now},
			{ID: "cat-dev", Name: "Разработка", Color: "#34d399", CreatedAt: now},
			{ID: "cat-sec", Name: "Безопасность", Color: "#fbbf24", CreatedAt: now},
			{ID: "cat-ai", Name: "AI / ML", Color: "#818cf8", CreatedAt: now},
			{ID: "cat-notes", Name: "Заметки", Color: "#f472b6", CreatedAt: now},
		}
		tops := []store.Topic{
			{ID: "top-p2p", Name: "P2P и сети", CategoryID: "cat-arch", CreatedAt: now},
			{ID: "top-go", Name: "Go и бэкенд", CategoryID: "cat-dev", CreatedAt: now},
			{ID: "top-e2ee", Name: "Шифрование E2EE", CategoryID: "cat-sec", CreatedAt: now},
			{ID: "top-rag", Name: "Поиск и RAG", CategoryID: "cat-ai", CreatedAt: now},
			{ID: "top-general", Name: "Общие материалы", CategoryID: "cat-notes", CreatedAt: now},
		}
		_ = m.store.Update(func(st *store.DBState) {
			st.Categories = cats
			st.Topics = tops
		})
	}
	m.ReconcileWithDocs(m.indexer.Snapshot().Docs)
}

// ReconcileWithDocs ensures every indexed vault file has KB metadata in the persistent store.
func (m *Manager) ReconcileWithDocs(docs []indexer.Document) {
	_ = m.store.Update(func(st *store.DBState) {
		for _, d := range docs {
			if _, ok := st.Materials[d.ID]; ok {
				continue
			}
			catID, topID, tags := inferDefaults(d.RelPath, d.Content)
			title := extractTitle(d.Name, d.Content)
			st.Materials[d.ID] = store.MaterialMeta{
				ID:             d.ID,
				Title:          title,
				RelPath:        d.RelPath,
				AuthorID:       "system-seed",
				AuthorName:     "Система",
				CreatedAt:      d.UpdatedAt,
				LastEditorID:   "system-seed",
				LastEditorName: "Система",
				UpdatedAt:      d.UpdatedAt,
				CategoryID:     catID,
				TopicID:        topID,
				Tags:           tags,
			}
		}
	})
}

func (m *Manager) CreateCategory(name, color string) (store.Category, error) {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return store.Category{}, fmt.Errorf("название категории не может быть пустым")
	}
	if color == "" {
		color = "#38bdf8"
	}
	cat := store.Category{
		ID:        "cat-" + shortHash(strings.ToLower(clean)+time.Now().String()),
		Name:      clean,
		Color:     color,
		CreatedAt: time.Now(),
	}
	err := m.store.Update(func(st *store.DBState) {
		for _, existing := range st.Categories {
			if strings.EqualFold(existing.Name, clean) {
				cat = existing
				return
			}
		}
		st.Categories = append(st.Categories, cat)
	})
	return cat, err
}

func (m *Manager) CreateTopic(name, categoryID string) (store.Topic, error) {
	clean := strings.TrimSpace(name)
	if clean == "" {
		return store.Topic{}, fmt.Errorf("название темы не может быть пустым")
	}
	if categoryID == "" {
		categoryID = "cat-notes"
	}
	top := store.Topic{
		ID:         "top-" + shortHash(categoryID+strings.ToLower(clean)+time.Now().String()),
		Name:       clean,
		CategoryID: categoryID,
		CreatedAt:  time.Now(),
	}
	err := m.store.Update(func(st *store.DBState) {
		for _, existing := range st.Topics {
			if strings.EqualFold(existing.Name, clean) && existing.CategoryID == categoryID {
				top = existing
				return
			}
		}
		st.Topics = append(st.Topics, top)
	})
	return top, err
}

func (m *Manager) Taxonomy() TaxonomyResponse {
	st := m.store.Snapshot()
	authorMap := make(map[string]string)
	tagSet := make(map[string]bool)

	for _, meta := range st.Materials {
		if meta.AuthorID != "" {
			authorMap[meta.AuthorID] = meta.AuthorName
		}
		for _, t := range meta.Tags {
			if strings.TrimSpace(t) != "" {
				tagSet[strings.TrimSpace(t)] = true
			}
		}
	}

	authors := make([]AuthorSummary, 0, len(authorMap))
	for id, name := range authorMap {
		authors = append(authors, AuthorSummary{ID: id, Name: name})
	}
	sort.Slice(authors, func(i, j int) bool { return authors[i].Name < authors[j].Name })

	tags := make([]string, 0, len(tagSet))
	for t := range tagSet {
		tags = append(tags, t)
	}
	sort.Strings(tags)

	return TaxonomyResponse{
		Categories: st.Categories,
		Topics:     st.Topics,
		Authors:    authors,
		Tags:       tags,
	}
}

// CreateMaterial writes a new markdown file, assigns author & creation time automatically, and indexes it.
func (m *Manager) CreateMaterial(req CreateMaterialReq) (MaterialView, error) {
	title := strings.TrimSpace(req.Title)
	if title == "" {
		return MaterialView{}, fmt.Errorf("название материала не может быть пустым")
	}
	authorID := strings.TrimSpace(req.AuthorID)
	authorName := strings.TrimSpace(req.AuthorName)
	if authorID == "" {
		authorID = "anon"
	}
	if authorName == "" {
		authorName = "Участник"
	}

	slug := sanitizeFilename(title)
	relPath := slug + ".md"
	fullPath := filepath.Join(m.vaultDir, relPath)
	if _, err := os.Stat(fullPath); err == nil {
		relPath = fmt.Sprintf("%s_%s.md", slug, shortHash(title+time.Now().String())[:4])
		fullPath = filepath.Join(m.vaultDir, relPath)
	}

	content := strings.TrimSpace(req.Content)
	if content == "" {
		content = "# " + title + "\n"
	}
	if err := os.WriteFile(fullPath, []byte(content), 0o644); err != nil {
		return MaterialView{}, err
	}

	docID := shortDocID(relPath)
	now := time.Now()
	catID := req.CategoryID
	if catID == "" {
		catID = "cat-notes"
	}
	topID := req.TopicID
	if topID == "" {
		topID = "top-general"
	}

	meta := store.MaterialMeta{
		ID:             docID,
		Title:          title,
		RelPath:        relPath,
		AuthorID:       authorID,
		AuthorName:     authorName,
		CreatedAt:      now,
		LastEditorID:   authorID,
		LastEditorName: authorName,
		UpdatedAt:      now,
		CategoryID:     catID,
		TopicID:        topID,
		Tags:           cleanTags(req.Tags),
	}

	if err := m.store.Update(func(st *store.DBState) {
		st.Materials[docID] = meta
	}); err != nil {
		return MaterialView{}, err
	}

	_, _ = m.indexer.ScanOnce()
	view, _ := m.GetMaterial(docID)
	return view, nil
}

// UpdateMaterial edits content/taxonomy while strictly preserving original AuthorID, AuthorName, and CreatedAt.
func (m *Manager) UpdateMaterial(id string, req UpdateMaterialReq) (MaterialView, error) {
	doc, ok := m.indexer.GetDocument(id)
	if !ok {
		return MaterialView{}, fmt.Errorf("материал не найден")
	}

	fullPath := filepath.Join(m.vaultDir, filepath.FromSlash(doc.RelPath))
	if err := os.WriteFile(fullPath, []byte(req.Content), 0o644); err != nil {
		return MaterialView{}, err
	}

	editorID := strings.TrimSpace(req.EditorID)
	editorName := strings.TrimSpace(req.EditorName)
	if editorID == "" {
		editorID = "anon"
	}
	if editorName == "" {
		editorName = "Участник"
	}

	now := time.Now()
	if err := m.store.Update(func(st *store.DBState) {
		existing, exists := st.Materials[id]
		if !exists {
			existing = store.MaterialMeta{
				ID:         id,
				Title:      extractTitle(doc.Name, req.Content),
				RelPath:    doc.RelPath,
				AuthorID:   editorID,
				AuthorName: editorName,
				CreatedAt:  doc.UpdatedAt,
			}
		}
		if strings.TrimSpace(req.Title) != "" {
			existing.Title = strings.TrimSpace(req.Title)
		}
		if req.CategoryID != "" {
			existing.CategoryID = req.CategoryID
		}
		if req.TopicID != "" {
			existing.TopicID = req.TopicID
		}
		if req.Tags != nil {
			existing.Tags = cleanTags(req.Tags)
		}
		// Original AuthorID, AuthorName, CreatedAt are intentionally preserved!
		existing.LastEditorID = editorID
		existing.LastEditorName = editorName
		existing.UpdatedAt = now
		st.Materials[id] = existing
	}); err != nil {
		return MaterialView{}, err
	}

	_, _ = m.indexer.ScanOnce()
	view, _ := m.GetMaterial(id)
	return view, nil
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

	var out []MaterialView
	for _, d := range docs {
		meta := st.Materials[d.ID]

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

// FilterGraph restricts a Knowledge Graph to nodes matching the active filters and edges between them.
func FilterGraph(full search.GraphData, filtered []MaterialView) search.GraphData {
	allowed := make(map[string]bool, len(filtered))
	for _, m := range filtered {
		allowed[m.ID] = true
	}

	nodes := make([]search.GraphNode, 0, len(filtered))
	for _, n := range full.Nodes {
		if allowed[n.ID] {
			nodes = append(nodes, n)
		}
	}

	edges := make([]search.GraphEdge, 0)
	for _, e := range full.Edges {
		if allowed[e.Source] && allowed[e.Target] {
			edges = append(edges, e)
		}
	}
	return search.GraphData{Nodes: nodes, Edges: edges}
}

// BuildSyncBundle packages all categories, topics, and materials (metadata + contents) for P2P sharing.
func (m *Manager) BuildSyncBundle(nodeID string) SyncBundle {
	docs := m.indexer.Snapshot().Docs
	m.ReconcileWithDocs(docs)
	st := m.store.Snapshot()

	mats := make([]SyncMaterial, 0, len(docs))
	for _, d := range docs {
		meta := st.Materials[d.ID]
		mats = append(mats, SyncMaterial{
			Meta:    meta,
			Content: d.Content,
		})
	}
	return SyncBundle{
		NodeID:     nodeID,
		Categories: st.Categories,
		Topics:     st.Topics,
		Materials:  mats,
	}
}

// MergeSyncBundle applies incoming categories, topics, and materials from a P2P peer (LWW by UpdatedAt,
// preserving original Author & CreatedAt) and writes synced files to disk.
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

		for _, incoming := range bundle.Materials {
			meta := incoming.Meta
			if meta.RelPath == "" {
				continue
			}
			// Guard against path traversal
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
						st.Materials[meta.ID] = meta
						updatedCount++
					}
				}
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

func cleanTags(tags []string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, t := range tags {
		c := strings.TrimSpace(strings.TrimPrefix(t, "#"))
		if c != "" && !seen[strings.ToLower(c)] {
			seen[strings.ToLower(c)] = true
			out = append(out, c)
		}
	}
	return out
}

func sanitizeFilename(title string) string {
	s := strings.TrimSpace(nonSlugRe.ReplaceAllString(title, "_"))
	s = strings.Trim(s, "_")
	if s == "" {
		return "material_" + shortHash(title)[:6]
	}
	runes := []rune(s)
	if len(runes) > 48 {
		s = string(runes[:48])
	}
	return s
}

func shortDocID(rel string) string {
	sum := sha256.Sum256([]byte(rel))
	return hex.EncodeToString(sum[:6])
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:4])
}

func extractTitle(fallbackName, content string) string {
	for _, line := range strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n") {
		trim := strings.TrimSpace(line)
		if strings.HasPrefix(trim, "# ") {
			return strings.TrimSpace(strings.TrimPrefix(trim, "# "))
		}
	}
	return strings.TrimSuffix(fallbackName, filepath.Ext(fallbackName))
}

func inferDefaults(relPath, content string) (string, string, []string) {
	lower := strings.ToLower(relPath + " " + content)
	switch {
	case strings.Contains(lower, "e2ee") || strings.Contains(lower, "x25519"):
		return "cat-sec", "top-e2ee", []string{"e2ee", "x25519", "crypto"}
	case strings.Contains(lower, "rag") || strings.Contains(lower, "bm25") || strings.Contains(lower, "ollama"):
		return "cat-ai", "top-rag", []string{"rag", "bm25", "ollama"}
	case strings.HasSuffix(relPath, ".go") || strings.Contains(lower, "concurrency"):
		return "cat-dev", "top-go", []string{"go", "concurrency"}
	case strings.Contains(lower, "discovery") || strings.Contains(lower, "lan"):
		return "cat-arch", "top-p2p", []string{"p2p", "lan", "discovery"}
	default:
		return "cat-notes", "top-general", []string{"база знаний"}
	}
}
