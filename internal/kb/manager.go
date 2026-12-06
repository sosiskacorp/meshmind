package kb

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"meshmind/internal/indexer"
	"meshmind/internal/store"
)

var nonSlugRe = regexp.MustCompile(`[^a-zA-Z0-9а-яА-ЯёЁ_-]+`)

// FilterParams defines simultaneous multi-filter criteria for KB materials & visual graph.
type FilterParams struct {
	SessionID  string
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
	SessionID      string    `json:"sessionId,omitempty"`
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
	SessionID  string   `json:"sessionId"`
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

// Manager coordinates KB taxonomy and material CRUD; edge CRUD, filtering, and sync live in sibling files.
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

func sessionFromRelPath(relPath string) string {
	clean := strings.TrimPrefix(filepath.ToSlash(relPath), "/")
	if strings.HasPrefix(clean, "sessions/") {
		parts := strings.Split(clean, "/")
		if len(parts) >= 2 && strings.TrimSpace(parts[1]) != "" {
			return store.NormalizeSessionID(parts[1])
		}
	}
	return store.DefaultSessionID
}

// ReconcileWithDocs ensures every indexed vault file has KB metadata in the persistent store.
func (m *Manager) ReconcileWithDocs(docs []indexer.Document) {
	_ = m.store.Update(func(st *store.DBState) {
		for _, d := range docs {
			if existing, ok := st.Materials[d.ID]; ok {
				if existing.SessionID == "" {
					existing.SessionID = sessionFromRelPath(d.RelPath)
					st.Materials[d.ID] = existing
				}
				continue
			}
			if _, deleted := st.DeletedMaterials[d.ID]; deleted {
				continue
			}
			catID, topID, tags := inferDefaults(d.RelPath, d.Content)
			title := extractTitle(d.Name, d.Content)
			st.Materials[d.ID] = store.MaterialMeta{
				ID:             d.ID,
				SessionID:      sessionFromRelPath(d.RelPath),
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
	return m.TaxonomyBySession("")
}

// TaxonomyBySession returns categories, topics, and authors/tags filtered to sessionID when non-empty.
func (m *Manager) TaxonomyBySession(sessionID string) TaxonomyResponse {
	st := m.store.Snapshot()
	authorMap := make(map[string]string)
	tagSet := make(map[string]bool)
	filterSID := strings.TrimSpace(sessionID) != ""
	targetSID := store.NormalizeSessionID(sessionID)

	for _, meta := range st.Materials {
		if filterSID && store.NormalizeSessionID(meta.SessionID) != targetSID {
			continue
		}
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

	sid := store.NormalizeSessionID(req.SessionID)
	slug := sanitizeFilename(title)
	relPath := slug + ".md"
	if sid != store.DefaultSessionID {
		relPath = path.Join("sessions", sid, slug+".md")
	}
	fullPath := filepath.Join(m.vaultDir, filepath.FromSlash(relPath))
	if _, err := os.Stat(fullPath); err == nil {
		uniq := fmt.Sprintf("%s_%s.md", slug, shortHash(title+time.Now().String())[:4])
		if sid != store.DefaultSessionID {
			relPath = path.Join("sessions", sid, uniq)
		} else {
			relPath = uniq
		}
		fullPath = filepath.Join(m.vaultDir, filepath.FromSlash(relPath))
	}
	if err := os.MkdirAll(filepath.Dir(fullPath), 0o755); err != nil {
		return MaterialView{}, err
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
		SessionID:      sid,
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
		delete(st.DeletedMaterials, docID)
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

// DeleteMaterial deletes the underlying file, records a P2P tombstone, removes dangling custom edges, and re-indexes.
func (m *Manager) DeleteMaterial(id string) error {
	var relPath string
	if doc, ok := m.indexer.GetDocument(id); ok {
		relPath = doc.RelPath
	} else if meta, ok := m.store.Snapshot().Materials[id]; ok {
		relPath = meta.RelPath
	} else {
		return fmt.Errorf("материал не найден")
	}

	if relPath != "" {
		fullPath := filepath.Join(m.vaultDir, filepath.FromSlash(relPath))
		_ = os.Remove(fullPath)
	}

	now := time.Now()
	if err := m.store.Update(func(st *store.DBState) {
		delete(st.Materials, id)
		st.DeletedMaterials[id] = now

		keptEdges := make([]store.CustomEdge, 0, len(st.CustomEdges))
		for _, e := range st.CustomEdges {
			if e.Source != id && e.Target != id {
				keptEdges = append(keptEdges, e)
			}
		}
		st.CustomEdges = keptEdges
	}); err != nil {
		return err
	}

	_, _ = m.indexer.ScanOnce()
	return nil
}

// ClearSessionMaterials deletes all KB materials belonging to sessionID from disk and store, then re-indexes.
func (m *Manager) ClearSessionMaterials(sessionID string) (int, error) {
	sid := store.NormalizeSessionID(sessionID)
	docs := m.indexer.Snapshot().Docs
	m.ReconcileWithDocs(docs)

	type target struct {
		id      string
		relPath string
	}
	var targets []target
	seen := make(map[string]bool)

	st := m.store.Snapshot()
	for id, meta := range st.Materials {
		if store.NormalizeSessionID(meta.SessionID) == sid {
			targets = append(targets, target{id: id, relPath: meta.RelPath})
			seen[id] = true
		}
	}
	for _, d := range docs {
		if seen[d.ID] {
			continue
		}
		if _, deleted := st.DeletedMaterials[d.ID]; deleted {
			continue
		}
		if sessionFromRelPath(d.RelPath) == sid {
			targets = append(targets, target{id: d.ID, relPath: d.RelPath})
			seen[d.ID] = true
		}
	}

	for _, t := range targets {
		if t.relPath != "" {
			_ = os.Remove(filepath.Join(m.vaultDir, filepath.FromSlash(t.relPath)))
		}
	}
	if sid != store.DefaultSessionID {
		_ = os.RemoveAll(filepath.Join(m.vaultDir, "sessions", sid))
	} else {
		_ = os.RemoveAll(filepath.Join(m.vaultDir, "projects"))
	}

	now := time.Now()
	err := m.store.Update(func(state *store.DBState) {
		for _, t := range targets {
			delete(state.Materials, t.id)
			state.DeletedMaterials[t.id] = now
		}
		keptEdges := make([]store.CustomEdge, 0, len(state.CustomEdges))
		for _, e := range state.CustomEdges {
			if !seen[e.Source] && !seen[e.Target] {
				keptEdges = append(keptEdges, e)
			}
		}
		state.CustomEdges = keptEdges
	})
	if err != nil {
		return 0, err
	}

	_, _ = m.indexer.ScanOnce()
	return len(targets), nil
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
