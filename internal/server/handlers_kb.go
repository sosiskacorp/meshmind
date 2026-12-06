package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"meshmind/internal/discovery"
	"meshmind/internal/kb"
	"meshmind/internal/search"
	"meshmind/internal/store"
)

func parseFilterParams(r *http.Request) kb.FilterParams {
	q := r.URL.Query()
	var tags []string
	if rawTags := strings.TrimSpace(q.Get("tags")); rawTags != "" {
		for _, t := range strings.Split(rawTags, ",") {
			if c := strings.TrimSpace(t); c != "" {
				tags = append(tags, c)
			}
		}
	}
	return kb.FilterParams{
		SessionID:  store.NormalizeSessionID(q.Get("sessionId")),
		Query:      strings.TrimSpace(q.Get("q")),
		CategoryID: strings.TrimSpace(q.Get("categoryId")),
		TopicID:    strings.TrimSpace(q.Get("topicId")),
		AuthorID:   strings.TrimSpace(q.Get("authorId")),
		Tags:       tags,
		DateFrom:   strings.TrimSpace(q.Get("dateFrom")),
		DateTo:     strings.TrimSpace(q.Get("dateTo")),
	}
}

func (s *Server) handleDocs(w http.ResponseWriter, r *http.Request) {
	snap := s.indexer.Snapshot()
	type docSummary struct {
		ID        string    `json:"id"`
		Name      string    `json:"name"`
		RelPath   string    `json:"relPath"`
		Ext       string    `json:"ext"`
		WordCount int       `json:"wordCount"`
		UpdatedAt time.Time `json:"updatedAt"`
	}
	out := make([]docSummary, 0, len(snap.Docs))
	for _, d := range snap.Docs {
		out = append(out, docSummary{
			ID:        d.ID,
			Name:      d.Name,
			RelPath:   d.RelPath,
			Ext:       d.Ext,
			WordCount: d.WordCount,
			UpdatedAt: d.UpdatedAt,
		})
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleDocByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/docs/")
	if mat, ok := s.kb.GetMaterial(id); ok {
		writeJSON(w, http.StatusOK, mat)
		return
	}
	doc, ok := s.indexer.GetDocument(id)
	if !ok {
		http.Error(w, "document not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, doc)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	sid := s.sessionIDFromQuery(r)
	if !s.requireSessionAccess(w, r, sid) {
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	allowedIDs := s.kb.SessionDocIDs(sid)
	rawHits := s.search.Search(q, 30)
	hits := make([]search.SearchHit, 0, 10)
	for _, h := range rawHits {
		if allowedIDs[h.Chunk.DocID] {
			hits = append(hits, h)
			if len(hits) >= 10 {
				break
			}
		}
	}
	writeJSON(w, http.StatusOK, hits)
}

func (s *Server) handleGraph(w http.ResponseWriter, r *http.Request) {
	fp := parseFilterParams(r)
	if !s.requireSessionAccess(w, r, fp.SessionID) {
		return
	}
	filtered := s.kb.FilterMaterials(fp)
	writeJSON(w, http.StatusOK, s.kb.FilterGraph(s.search.Graph(), filtered))
}

func (s *Server) handleKBTaxonomy(w http.ResponseWriter, r *http.Request) {
	sid := s.sessionIDFromQuery(r)
	if !s.requireSessionAccess(w, r, sid) {
		return
	}
	writeJSON(w, http.StatusOK, s.kb.TaxonomyBySession(sid))
}

func (s *Server) handleKBCategories(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	cat, err := s.kb.CreateCategory(req.Name, req.Color)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.BroadcastEvent("kb_updated", map[string]string{"kind": "category", "id": cat.ID})
	go s.pushBundleToPeers()
	writeJSON(w, http.StatusOK, cat)
}

func (s *Server) handleKBTopics(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		Name       string `json:"name"`
		CategoryID string `json:"categoryId"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	top, err := s.kb.CreateTopic(req.Name, req.CategoryID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	s.BroadcastEvent("kb_updated", map[string]string{"kind": "topic", "id": top.ID})
	go s.pushBundleToPeers()
	writeJSON(w, http.StatusOK, top)
}

func (s *Server) handleKBMaterials(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		fp := parseFilterParams(r)
		if !s.requireSessionAccess(w, r, fp.SessionID) {
			return
		}
		list := s.kb.FilterMaterials(fp)
		if list == nil {
			list = []kb.MaterialView{}
		}
		writeJSON(w, http.StatusOK, list)
	case http.MethodPost:
		var req kb.CreateMaterialReq
		if !decodeJSON(w, r, &req) {
			return
		}
		if strings.TrimSpace(req.SessionID) == "" {
			req.SessionID = r.URL.Query().Get("sessionId")
		}
		req.SessionID = store.NormalizeSessionID(req.SessionID)
		if !s.requireSessionAccess(w, r, req.SessionID) {
			return
		}
		mat, err := s.kb.CreateMaterial(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.BroadcastEvent("kb_updated", map[string]string{
			"kind":      "material_created",
			"id":        mat.ID,
			"sessionId": req.SessionID,
			"title":     mat.Title,
			"author":    mat.AuthorName,
		})
		go s.pushBundleToPeers()
		writeJSON(w, http.StatusOK, mat)
	case http.MethodDelete:
		sid := s.sessionIDFromQuery(r)
		if !s.requireSessionManage(w, r, sid) {
			return
		}
		count, err := s.kb.ClearSessionMaterials(sid)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		actor := s.actorNameFromRequest(r)
		notice := store.ChatMessage{
			ID:        fmt.Sprintf("sys-%d", time.Now().UnixNano()),
			SessionID: sid,
			Sender:    "MeshMind",
			Text:      fmt.Sprintf("%s очистил базу знаний сессии (%d матер.)", actor, count),
			Encrypted: true,
			CreatedAt: time.Now(),
		}
		_ = s.store.AppendChat(notice)
		s.BroadcastSessionEvent(sid, "chat", notice)
		s.BroadcastEvent("kb_updated", map[string]any{
			"kind":      "kb_cleared",
			"sessionId": sid,
			"clearedBy": actor,
			"count":     count,
		})
		go s.pushBundleToPeers()
		writeJSON(w, http.StatusOK, map[string]any{"cleared": count, "notice": notice})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleKBMaterialByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/kb/materials/")
	switch r.Method {
	case http.MethodGet:
		mat, ok := s.kb.GetMaterial(id)
		if !ok {
			http.Error(w, "material not found", http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, mat)
	case http.MethodPut:
		var req kb.UpdateMaterialReq
		if !decodeJSON(w, r, &req) {
			return
		}
		mat, err := s.kb.UpdateMaterial(id, req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.BroadcastEvent("kb_updated", map[string]string{
			"kind":   "material_updated",
			"id":     mat.ID,
			"title":  mat.Title,
			"editor": mat.LastEditorName,
		})
		go s.pushBundleToPeers()
		writeJSON(w, http.StatusOK, mat)
	case http.MethodDelete:
		if err := s.kb.DeleteMaterial(id); err != nil {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		s.BroadcastEvent("kb_updated", map[string]string{"kind": "material_deleted", "id": id})
		go s.pushBundleToPeers()
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleKBImportProject(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	if err := r.ParseMultipartForm(64 << 20); err != nil {
		http.Error(w, "Превышен размер запроса или число файлов в одном пакете — попробуйте меньшую папку или .zip", http.StatusBadRequest)
		return
	}

	sid := store.NormalizeSessionID(r.FormValue("sessionId"))
	if !s.requireSessionAccess(w, r, sid) {
		return
	}
	projectName := strings.TrimSpace(r.FormValue("projectName"))
	categoryID := strings.TrimSpace(r.FormValue("categoryId"))
	authorID := strings.TrimSpace(r.FormValue("authorId"))
	authorName := strings.TrimSpace(r.FormValue("authorName"))
	finalize := r.FormValue("finalize") != "false"

	var tags []string
	if rawTags := strings.TrimSpace(r.FormValue("tags")); rawTags != "" {
		for _, t := range strings.Split(rawTags, ",") {
			if c := strings.TrimSpace(t); c != "" {
				tags = append(tags, c)
			}
		}
	}

	headers := r.MultipartForm.File["files"]
	relPaths := r.MultipartForm.Value["paths"]
	var inputs []kb.ProjectFileInput
	zipSkipped := 0

	for i, hdr := range headers {
		f, err := hdr.Open()
		if err != nil {
			zipSkipped++
			continue
		}
		raw, readErr := io.ReadAll(io.LimitReader(f, 32<<20))
		_ = f.Close()
		if readErr != nil {
			zipSkipped++
			continue
		}

		if strings.HasSuffix(strings.ToLower(hdr.Filename), ".zip") {
			if projectName == "" {
				projectName = strings.TrimSuffix(hdr.Filename, filepath.Ext(hdr.Filename))
			}
			expanded, sk, zErr := kb.ExpandZipBytes(raw)
			if zErr != nil {
				http.Error(w, zErr.Error(), http.StatusBadRequest)
				return
			}
			inputs = append(inputs, expanded...)
			zipSkipped += sk
			continue
		}

		rel := hdr.Filename
		if i < len(relPaths) && strings.TrimSpace(relPaths[i]) != "" {
			rel = relPaths[i]
		}
		inputs = append(inputs, kb.ProjectFileInput{RelPath: rel, Data: raw})
	}

	res, err := s.kb.ImportProject(kb.ImportProjectReq{
		SessionID:   sid,
		ProjectName: projectName,
		CategoryID:  categoryID,
		Tags:        tags,
		AuthorID:    authorID,
		AuthorName:  authorName,
		Files:       inputs,
		SkipScan:    !finalize,
	})
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	res.SkippedFiles += zipSkipped

	if finalize {
		// Count auto-generated graph edges scoped to this newly imported project topic.
		filtered := s.kb.FilterMaterials(kb.FilterParams{SessionID: sid, TopicID: res.TopicID})
		gr := s.kb.FilterGraph(s.search.Graph(), filtered)
		res.AutoEdges = len(gr.Edges)

		s.BroadcastEvent("kb_updated", map[string]any{
			"kind":          "project_imported",
			"sessionId":     sid,
			"projectName":   res.ProjectName,
			"importedFiles": res.ImportedFiles,
			"autoEdges":     res.AutoEdges,
		})
		go s.pushBundleToPeers()
	}
	writeJSON(w, http.StatusOK, res)
}

func (s *Server) handleKBEdges(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		var req struct {
			Source  string `json:"source"`
			Target  string `json:"target"`
			Label   string `json:"label"`
			Creator string `json:"creator"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		edge, err := s.kb.CreateEdge(req.Source, req.Target, req.Label, req.Creator)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.BroadcastEvent("kb_updated", map[string]string{"kind": "edge_created", "id": edge.ID})
		go s.pushBundleToPeers()
		writeJSON(w, http.StatusOK, edge)
	case http.MethodDelete:
		q := r.URL.Query()
		if err := s.kb.DeleteEdge(q.Get("id"), q.Get("source"), q.Get("target")); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.BroadcastEvent("kb_updated", map[string]string{"kind": "edge_deleted"})
		go s.pushBundleToPeers()
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleKBEdgeByID(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/kb/edges/")
	switch r.Method {
	case http.MethodPut:
		var req struct {
			Label string `json:"label"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		edge, err := s.kb.UpdateEdge(id, req.Label)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.BroadcastEvent("kb_updated", map[string]string{"kind": "edge_updated", "id": edge.ID})
		go s.pushBundleToPeers()
		writeJSON(w, http.StatusOK, edge)
	case http.MethodDelete:
		q := r.URL.Query()
		if err := s.kb.DeleteEdge(id, q.Get("source"), q.Get("target")); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.BroadcastEvent("kb_updated", map[string]string{"kind": "edge_deleted", "id": id})
		go s.pushBundleToPeers()
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleSyncBundle(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.kb.BuildSyncBundle(s.discovery.Self().ID))
}

func (s *Server) handleSyncPush(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var bundle kb.SyncBundle
	if !decodeJSON(w, r, &bundle) {
		return
	}
	merged, err := s.kb.MergeSyncBundle(bundle)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if merged > 0 {
		s.BroadcastEvent("kb_updated", map[string]any{"kind": "sync", "merged": merged})
	}
	writeJSON(w, http.StatusOK, map[string]int{"merged": merged})
}

func (s *Server) handleSyncPull(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"merged": s.pullAndPushAllPeers()})
}

func (s *Server) pushBundleToPeers() {
	if s.discovery == nil {
		return
	}
	peers := s.discovery.Peers()
	if len(peers) == 0 {
		return
	}
	raw, err := json.Marshal(s.kb.BuildSyncBundle(s.discovery.Self().ID))
	if err != nil {
		return
	}
	client := &http.Client{Timeout: 4 * time.Second}
	for _, p := range peers {
		u := discovery.ResolvePeerURL(p) + "/api/sync/push"
		if resp, err := client.Post(u, "application/json", bytes.NewReader(raw)); err == nil {
			_ = resp.Body.Close()
		}
	}
}

func (s *Server) pullAndPushAllPeers() int {
	if s.discovery == nil {
		return 0
	}
	peers := s.discovery.Peers()
	client := &http.Client{Timeout: 4 * time.Second}
	totalMerged := 0
	for _, p := range peers {
		base := discovery.ResolvePeerURL(p)
		resp, err := client.Get(base + "/api/sync/bundle")
		if err != nil {
			continue
		}
		var bundle kb.SyncBundle
		if json.NewDecoder(resp.Body).Decode(&bundle) == nil {
			if n, mErr := s.kb.MergeSyncBundle(bundle); mErr == nil {
				totalMerged += n
			}
		}
		_ = resp.Body.Close()
	}
	s.pushBundleToPeers()
	if totalMerged > 0 {
		s.BroadcastEvent("kb_updated", map[string]any{"kind": "sync", "merged": totalMerged})
	}
	return totalMerged
}
