package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	qrcode "github.com/skip2/go-qrcode"

	"meshmind/internal/ai"
	"meshmind/internal/crypto"
	"meshmind/internal/discovery"
	"meshmind/internal/indexer"
	"meshmind/internal/kb"
	"meshmind/internal/search"
	"meshmind/internal/store"
	filesync "meshmind/internal/sync"
	"meshmind/internal/tunnel"
	webui "meshmind/web"
)

type Server struct {
	port      int
	lanIP     string
	vaultDir  string
	identity  *crypto.Identity
	store     *store.Store
	kb        *kb.Manager
	discovery *discovery.Manager
	indexer   *indexer.Indexer
	search    *search.Engine
	ollama    *ai.OllamaClient
	tracker   *ai.InferenceTracker
	resources *ai.ResourceManager
	tunnel    *tunnel.Manager
	vault     *filesync.FileVault
	webDir    string
	embedded  fs.FS

	wsMu      sync.Mutex
	wsClients map[*websocket.Conn]bool
}

func New(
	port int,
	vaultDir string,
	identity *crypto.Identity,
	st *store.Store,
	kbMgr *kb.Manager,
	disc *discovery.Manager,
	idx *indexer.Indexer,
	eng *search.Engine,
	ollama *ai.OllamaClient,
	tracker *ai.InferenceTracker,
	resources *ai.ResourceManager,
	tun *tunnel.Manager,
	vault *filesync.FileVault,
	webDir string,
) *Server {
	embeddedDist, _ := fs.Sub(webui.DistFS, "dist")
	return &Server{
		port:      port,
		lanIP:     detectLanIP(),
		vaultDir:  vaultDir,
		identity:  identity,
		store:     st,
		kb:        kbMgr,
		discovery: disc,
		indexer:   idx,
		search:    eng,
		ollama:    ollama,
		tracker:   tracker,
		resources: resources,
		tunnel:    tun,
		vault:     vault,
		webDir:    webDir,
		embedded:  embeddedDist,
		wsClients: make(map[*websocket.Conn]bool),
	}
}

func (s *Server) BroadcastEvent(eventType string, payload any) {
	raw, err := json.Marshal(map[string]any{
		"type":    eventType,
		"payload": payload,
	})
	if err != nil {
		return
	}
	s.wsMu.Lock()
	defer s.wsMu.Unlock()
	for conn := range s.wsClients {
		if err := conn.WriteMessage(websocket.TextMessage, raw); err != nil {
			_ = conn.Close()
			delete(s.wsClients, conn)
		}
	}
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/api/status", s.handleStatus)
	mux.HandleFunc("/api/connect/info", s.handleConnectInfo)
	mux.HandleFunc("/api/docs", s.handleDocs)
	mux.HandleFunc("/api/docs/", s.handleDocByID)
	mux.HandleFunc("/api/search", s.handleSearch)
	mux.HandleFunc("/api/graph", s.handleGraph)

	// Knowledge Base & Graph CRUD
	mux.HandleFunc("/api/kb/taxonomy", s.handleKBTaxonomy)
	mux.HandleFunc("/api/kb/categories", s.handleKBCategories)
	mux.HandleFunc("/api/kb/topics", s.handleKBTopics)
	mux.HandleFunc("/api/kb/materials", s.handleKBMaterials)
	mux.HandleFunc("/api/kb/materials/", s.handleKBMaterialByID)
	mux.HandleFunc("/api/kb/edges", s.handleKBEdges)
	mux.HandleFunc("/api/kb/edges/", s.handleKBEdgeByID)

	// P2P KB Sync
	mux.HandleFunc("/api/sync/bundle", s.handleSyncBundle)
	mux.HandleFunc("/api/sync/push", s.handleSyncPush)
	mux.HandleFunc("/api/sync/pull", s.handleSyncPull)

	// Peers & Files
	mux.HandleFunc("/api/peers", s.handlePeers)
	mux.HandleFunc("/api/peers/connect", s.handlePeerConnect)
	mux.HandleFunc("/api/files", s.handleFiles)
	mux.HandleFunc("/api/files/upload", s.handleFileUpload)
	mux.HandleFunc("/api/files/", s.handleFileDownload)

	// AI, Streaming, Cancellation & Resource-Aware Model Switching
	mux.HandleFunc("/api/ai/models", s.handleAIModels)
	mux.HandleFunc("/api/ai/runtime", s.handleAIRuntime)
	mux.HandleFunc("/api/ai/switch", s.handleAISwitch)
	mux.HandleFunc("/api/ai/unload", s.handleAIUnload)
	mux.HandleFunc("/api/ai/status", s.handleAIStatus)
	mux.HandleFunc("/api/ai/history", s.handleAIHistory)
	mux.HandleFunc("/api/ai/ask", s.handleAIAsk)
	mux.HandleFunc("/api/ai/cancel", s.handleAICancel)
	mux.HandleFunc("/api/ai/proxy", s.handleAIProxy)

	// Backups & Exports
	mux.HandleFunc("/api/export/db", s.handleExportDB)
	mux.HandleFunc("/api/export/chat", s.handleExportChat)
	mux.HandleFunc("/api/export/ai-history", s.handleExportAIHistory)
	mux.HandleFunc("/api/import/db", s.handleImportDB)

	// Tunnel, Chat & QR
	mux.HandleFunc("/api/tunnel/status", s.handleTunnelStatus)
	mux.HandleFunc("/api/tunnel/start", s.handleTunnelStart)
	mux.HandleFunc("/api/tunnel/stop", s.handleTunnelStop)
	mux.HandleFunc("/api/tunnel/custom", s.handleTunnelCustom)
	mux.HandleFunc("/api/chat", s.handleChatHistory)
	mux.HandleFunc("/api/qr.png", s.handleQR)
	mux.HandleFunc("/ws", s.handleWS)

	mux.HandleFunc("/", s.handleStatic)

	return withCORS(mux)
}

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
		Query:      strings.TrimSpace(q.Get("q")),
		CategoryID: strings.TrimSpace(q.Get("categoryId")),
		TopicID:    strings.TrimSpace(q.Get("topicId")),
		AuthorID:   strings.TrimSpace(q.Get("authorId")),
		Tags:       tags,
		DateFrom:   strings.TrimSpace(q.Get("dateFrom")),
		DateTo:     strings.TrimSpace(q.Get("dateTo")),
	}
}

func (s *Server) buildConnectInfo() map[string]any {
	lanUrl := fmt.Sprintf("http://%s:%d", s.lanIP, s.port)
	tst := s.tunnel.Status()
	bestUrl := lanUrl
	if tst.PublicURL != "" {
		bestUrl = tst.PublicURL
	} else if tst.VPNURL != "" {
		bestUrl = tst.VPNURL
	}
	inviteCode := "MESH-" + base64.RawURLEncoding.EncodeToString([]byte(bestUrl))
	inviteLink := bestUrl + "/?peer=" + url.QueryEscape(bestUrl)

	return map[string]any{
		"lanUrl":     lanUrl,
		"vpnUrl":     tst.VPNURL,
		"publicUrl":  tst.PublicURL,
		"bestUrl":    bestUrl,
		"inviteCode": inviteCode,
		"inviteLink": inviteLink,
		"tunnel":     tst,
	}
}

func (s *Server) handleConnectInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.buildConnectInfo())
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	hasOllama, models := s.ollama.DetectModels()
	modelSt := s.tracker.Status()
	s.discovery.UpdateSelf(hasOllama, models, modelSt)
	self := s.discovery.Self()
	snap := s.indexer.Snapshot()

	writeJSON(w, http.StatusOK, map[string]any{
		"node":         self,
		"lanUrl":       fmt.Sprintf("http://%s:%d", s.lanIP, s.port),
		"docCount":     len(snap.Docs),
		"chunkCount":   len(snap.Chunks),
		"peerCount":    len(s.discovery.Peers()),
		"fileCount":    len(s.vault.List()),
		"modelStatus":  modelSt,
		"modelRuntime": s.resources.Runtime(),
		"tunnel":       s.tunnel.Status(),
		"connectInfo":  s.buildConnectInfo(),
	})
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
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	hits := s.search.Search(q, 10)
	if hits == nil {
		hits = []search.SearchHit{}
	}
	writeJSON(w, http.StatusOK, hits)
}

func (s *Server) handleGraph(w http.ResponseWriter, r *http.Request) {
	params := parseFilterParams(r)
	filtered := s.kb.FilterMaterials(params)
	fullGraph := s.search.Graph()
	writeJSON(w, http.StatusOK, s.kb.FilterGraph(fullGraph, filtered))
}

func (s *Server) handleKBTaxonomy(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.kb.Taxonomy())
}

func (s *Server) handleKBCategories(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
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
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Name       string `json:"name"`
		CategoryID string `json:"categoryId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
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
		params := parseFilterParams(r)
		list := s.kb.FilterMaterials(params)
		if list == nil {
			list = []kb.MaterialView{}
		}
		writeJSON(w, http.StatusOK, list)
	case http.MethodPost:
		var req kb.CreateMaterialReq
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
			return
		}
		mat, err := s.kb.CreateMaterial(req)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		s.BroadcastEvent("kb_updated", map[string]string{
			"kind":   "material_created",
			"id":     mat.ID,
			"title":  mat.Title,
			"author": mat.AuthorName,
		})
		go s.pushBundleToPeers()
		writeJSON(w, http.StatusOK, mat)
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
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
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
		s.BroadcastEvent("kb_updated", map[string]string{
			"kind": "material_deleted",
			"id":   id,
		})
		go s.pushBundleToPeers()
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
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
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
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
		// Support hiding an auto-generated edge via ?source=...&target=...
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
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, "bad json", http.StatusBadRequest)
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
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var bundle kb.SyncBundle
	if err := json.NewDecoder(r.Body).Decode(&bundle); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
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
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	merged := s.pullAndPushAllPeers()
	writeJSON(w, http.StatusOK, map[string]int{"merged": merged})
}

func (s *Server) pushBundleToPeers() {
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
		resp, err := client.Post(u, "application/json", bytes.NewReader(raw))
		if err == nil {
			_ = resp.Body.Close()
		}
	}
}

func (s *Server) pullAndPushAllPeers() int {
	peers := s.discovery.Peers()
	client := &http.Client{Timeout: 4 * time.Second}
	totalMerged := 0
	for _, p := range peers {
		base := discovery.ResolvePeerURL(p)
		resp, err := client.Get(base + "/api/sync/bundle")
		if err == nil {
			var bundle kb.SyncBundle
			if json.NewDecoder(resp.Body).Decode(&bundle) == nil {
				if n, mErr := s.kb.MergeSyncBundle(bundle); mErr == nil {
					totalMerged += n
				}
			}
			_ = resp.Body.Close()
		}
	}
	s.pushBundleToPeers()
	if totalMerged > 0 {
		s.BroadcastEvent("kb_updated", map[string]any{"kind": "sync", "merged": totalMerged})
	}
	return totalMerged
}

func (s *Server) handlePeers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"self":  s.discovery.Self(),
		"peers": s.discovery.Peers(),
	})
}

func (s *Server) handlePeerConnect(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Address string `json:"address"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	peer, err := s.discovery.ConnectManual(req.Address)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	go s.pullAndPushAllPeers()
	writeJSON(w, http.StatusOK, peer)
}

func (s *Server) handleFiles(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.vault.List())
}

func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		http.Error(w, "multipart parse failed: "+err.Error(), http.StatusBadRequest)
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "missing file field", http.StatusBadRequest)
		return
	}
	defer file.Close()

	uploader := r.FormValue("uploader")
	if uploader == "" {
		uploader = s.discovery.Self().Name
	}

	vf, err := s.vault.Save(header.Filename, uploader, file)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.BroadcastEvent("file_added", vf)
	writeJSON(w, http.StatusOK, vf)
}

func (s *Server) handleFileDownload(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/files/")
	vf, diskPath, ok := s.vault.ResolvePath(id)
	if !ok {
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", vf.Name))
	http.ServeFile(w, r, diskPath)
}

func (s *Server) handleAIModels(w http.ResponseWriter, r *http.Request) {
	hasOllama, models := s.ollama.DetectModels()
	modelSt := s.tracker.Status()
	s.discovery.UpdateSelf(hasOllama, models, modelSt)
	writeJSON(w, http.StatusOK, map[string]any{
		"available":    hasOllama,
		"models":       models,
		"peers":        s.discovery.Peers(),
		"modelStatus":  modelSt,
		"modelRuntime": s.resources.Runtime(),
	})
}

func (s *Server) handleAIRuntime(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.resources.Runtime())
}

func (s *Server) handleAISwitch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		PeerID     string `json:"peerId"`
		Model      string `json:"model"`
		Profile    string `json:"profile"`
		SwitchedBy string `json:"switchedBy"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	st := s.resources.SwitchModel(r.Context(), req.PeerID, req.Model, req.Profile, req.SwitchedBy)
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleAIUnload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	st := s.resources.UnloadAll(r.Context())
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleAIStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.tracker.Status())
}

func (s *Server) handleAIHistory(w http.ResponseWriter, r *http.Request) {
	hist := s.store.AIHistory()
	if hist == nil {
		hist = []store.AITurn{}
	}
	writeJSON(w, http.StatusOK, hist)
}

func (s *Server) handleAIAsk(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		RequestID string `json:"requestId"`
		Question  string `json:"question"`
		Model     string `json:"model"`
		PeerID    string `json:"peerId"`
		UserName  string `json:"userName"`
		UserID    string `json:"userId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	q := strings.TrimSpace(req.Question)
	if q == "" {
		http.Error(w, "empty question", http.StatusBadRequest)
		return
	}

	userName := strings.TrimSpace(req.UserName)
	if userName == "" {
		userName = s.discovery.Self().Name
	}
	userID := strings.TrimSpace(req.UserID)
	if userID == "" {
		userID = s.discovery.Self().ID
	}
	reqID := strings.TrimSpace(req.RequestID)
	if reqID == "" {
		reqID = fmt.Sprintf("ai-%d", time.Now().UnixNano())
	}

	activePeer, activeModel, prof := s.resources.ActiveSelection()
	peerID := req.PeerID
	if peerID == "" {
		peerID = activePeer
	}
	model := req.Model
	if model == "" {
		model = activeModel
	}

	hits := s.search.Search(q, 4)

	var remoteURL, remotePub string
	if peerID != "" && peerID != "local" {
		if peer, ok := s.discovery.GetPeer(peerID); ok {
			remoteURL = discovery.ResolvePeerURL(peer)
			remotePub = peer.PublicKey
			if model == "" && len(peer.Models) > 0 {
				model = peer.Models[0]
			}
		}
	}

	if model == "" {
		if ok, models := s.ollama.DetectModels(); ok && len(models) > 0 {
			model = models[0]
		}
	}

	turnID := fmt.Sprintf("turn-%d", time.Now().UnixNano())
	initialTurn := store.AITurn{
		ID:        turnID,
		RequestID: reqID,
		AskedBy:   userName,
		AskedByID: userID,
		Question:  q,
		Answer:    "",
		Provider:  "Ollama",
		Model:     model,
		CreatedAt: time.Now(),
	}
	s.BroadcastEvent("ai_turn_started", initialTurn)

	resp := s.ollama.AnswerWithRAG(
		r.Context(),
		reqID,
		userName,
		s.discovery.Self().Name,
		q,
		model,
		prof,
		hits,
		s.identity,
		remoteURL,
		remotePub,
		s.tracker,
		func(delta string) {
			s.BroadcastEvent("ai_stream", map[string]string{
				"id":        turnID,
				"requestId": reqID,
				"delta":     delta,
			})
		},
	)

	finalTurn := store.AITurn{
		ID:        turnID,
		RequestID: reqID,
		AskedBy:   userName,
		AskedByID: userID,
		Question:  q,
		Answer:    resp.Answer,
		Provider:  resp.Provider,
		Model:     resp.Model,
		Encrypted: resp.Encrypted,
		Cancelled: resp.Cancelled,
		Citations: resp.Citations,
		CreatedAt: initialTurn.CreatedAt,
	}
	_ = s.store.UpsertAITurn(finalTurn)
	s.BroadcastEvent("ai_turn_completed", finalTurn)

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAICancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		RequestID string `json:"requestId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	cancelled := s.tracker.Cancel(strings.TrimSpace(req.RequestID))
	writeJSON(w, http.StatusOK, map[string]bool{"cancelled": cancelled})
}

func (s *Server) handleAIProxy(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var env ai.ProxyEnvelope
	if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	rawPlain, err := s.identity.DecryptFromPeer(env.SenderPubKey, env.EncryptedPayload)
	if err != nil {
		http.Error(w, "e2ee decrypt failed: "+err.Error(), http.StatusUnauthorized)
		return
	}
	var payload ai.ProxyPayload
	if err := json.Unmarshal(rawPlain, &payload); err != nil {
		http.Error(w, "invalid inner payload", http.StatusBadRequest)
		return
	}

	sender := strings.TrimSpace(payload.SenderName)
	if sender == "" {
		sender = "Удалённый пользователь"
	}

	reqCtx, release, err := s.tracker.Acquire(r.Context(), payload.RequestID, sender, "WAN/LAN Peer", payload.Model)
	if err != nil {
		http.Error(w, "request cancelled", http.StatusRequestTimeout)
		return
	}
	prof := s.resources.GetProfile()
	ans, err := s.ollama.ChatStream(reqCtx, payload.Model, payload.SystemPrompt, payload.UserPrompt, prof, nil)
	release()
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}

	encReply, err := s.identity.EncryptForPeer(env.SenderPubKey, []byte(ans))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"encryptedReply": encReply})
}

func (s *Server) handleExportDB(w http.ResponseWriter, r *http.Request) {
	snap := s.indexer.Snapshot()
	s.kb.ReconcileWithDocs(snap.Docs)
	docs := make([]store.BackupDocument, 0, len(snap.Docs))
	for _, d := range snap.Docs {
		docs = append(docs, store.BackupDocument{
			RelPath: d.RelPath,
			Content: d.Content,
		})
	}
	bundle := store.BackupBundle{
		DB:        s.store.Snapshot(),
		Documents: docs,
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="meshmind_backup.json"`)
	_ = json.NewEncoder(w).Encode(bundle)
}

func (s *Server) handleExportChat(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="meshmind_chat.md"`)
	_, _ = w.Write([]byte(s.store.ExportChatMarkdown()))
}

func (s *Server) handleExportAIHistory(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="meshmind_ai_history.md"`)
	_, _ = w.Write([]byte(s.store.ExportAIHistoryMarkdown()))
}

func (s *Server) handleImportDB(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var bundle store.BackupBundle
	if err := json.NewDecoder(r.Body).Decode(&bundle); err != nil {
		http.Error(w, "invalid backup json: "+err.Error(), http.StatusBadRequest)
		return
	}
	for _, d := range bundle.Documents {
		cleanRel := filepath.ToSlash(filepath.Clean(d.RelPath))
		if cleanRel == "" || strings.HasPrefix(cleanRel, "..") || filepath.IsAbs(cleanRel) {
			continue
		}
		diskPath := filepath.Join(s.vaultDir, filepath.FromSlash(cleanRel))
		if os.MkdirAll(filepath.Dir(diskPath), 0o755) == nil {
			_ = os.WriteFile(diskPath, []byte(d.Content), 0o644)
		}
	}
	if err := s.store.ReplaceAll(bundle.DB); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	_, _ = s.indexer.ScanOnce()
	s.BroadcastEvent("kb_updated", map[string]string{"kind": "import"})
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"documents": len(bundle.Documents),
		"chats":     len(bundle.DB.ChatLog),
		"aiTurns":   len(bundle.DB.AIHistory),
	})
}

func (s *Server) handleTunnelStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.tunnel.Status())
}

func (s *Server) handleTunnelStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	req := struct {
		AutoDownload *bool `json:"autoDownload"`
	}{}
	_ = json.NewDecoder(r.Body).Decode(&req)
	autoDl := true
	if req.AutoDownload != nil {
		autoDl = *req.AutoDownload
	}
	st, err := s.tunnel.Start(autoDl)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, st)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleTunnelStop(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, s.tunnel.Stop())
}

func (s *Server) handleTunnelCustom(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	st, err := s.tunnel.SetCustomURL(req.URL)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleChatHistory(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.ChatHistory())
}

func (s *Server) handleQR(w http.ResponseWriter, r *http.Request) {
	target := fmt.Sprintf("http://%s:%d", s.lanIP, s.port)
	if r.URL.Query().Get("mode") == "public" {
		tst := s.tunnel.Status()
		if tst.PublicURL != "" {
			target = tst.PublicURL
		} else if tst.VPNURL != "" {
			target = tst.VPNURL
		}
	}
	png, err := qrcode.Encode(target, qrcode.Medium, 256)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	_, _ = w.Write(png)
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	s.wsMu.Lock()
	s.wsClients[conn] = true
	s.wsMu.Unlock()

	defer func() {
		s.wsMu.Lock()
		delete(s.wsClients, conn)
		s.wsMu.Unlock()
		_ = conn.Close()
	}()

	for {
		_, msgBytes, err := conn.ReadMessage()
		if err != nil {
			if err != io.EOF {
				break
			}
			break
		}
		var incoming struct {
			Type     string `json:"type"`
			Sender   string `json:"sender"`
			SenderID string `json:"senderId"`
			Text     string `json:"text"`
		}
		if err := json.Unmarshal(msgBytes, &incoming); err != nil {
			continue
		}
		if incoming.Type == "chat" && strings.TrimSpace(incoming.Text) != "" {
			sender := strings.TrimSpace(incoming.Sender)
			if sender == "" {
				sender = s.discovery.Self().Name
			}
			msg := store.ChatMessage{
				ID:        fmt.Sprintf("%d", time.Now().UnixNano()),
				Sender:    sender,
				SenderID:  strings.TrimSpace(incoming.SenderID),
				Text:      strings.TrimSpace(incoming.Text),
				Encrypted: true,
				CreatedAt: time.Now(),
			}
			_ = s.store.AppendChat(msg)
			s.BroadcastEvent("chat", msg)
		}
	}
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(r.URL.Path)), "/")
	if clean == "." || clean == "" {
		clean = "index.html"
	}

	if s.webDir != "" {
		diskPath := filepath.Join(s.webDir, filepath.FromSlash(clean))
		if info, err := os.Stat(diskPath); err == nil && !info.IsDir() {
			http.ServeFile(w, r, diskPath)
			return
		}
	}

	if s.embedded != nil {
		if _, err := fs.Stat(s.embedded, clean); err == nil {
			http.FileServer(http.FS(s.embedded)).ServeHTTP(w, r)
			return
		}
		if raw, err := fs.ReadFile(s.embedded, "index.html"); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(raw)
			return
		}
	}

	http.Error(w, "frontend assets unavailable", http.StatusNotFound)
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(data)
}

func withCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", "*")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func detectLanIP() string {
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err == nil {
		defer conn.Close()
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil && !addr.IP.IsLoopback() {
			return addr.IP.String()
		}
	}
	ifaces, err := net.Interfaces()
	if err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := iface.Addrs()
			for _, a := range addrs {
				if ipNet, ok := a.(*net.IPNet); ok {
					if ip4 := ipNet.IP.To4(); ip4 != nil && !ip4.IsLoopback() {
						return ip4.String()
					}
				}
			}
		}
	}
	return "127.0.0.1"
}
