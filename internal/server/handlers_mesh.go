package server

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"meshmind/internal/session"
	"meshmind/internal/store"
)

func (s *Server) buildConnectInfo() map[string]any {
	lanURL := fmt.Sprintf("http://%s:%d", s.lanIP, s.port)
	tst := s.tunnel.Status()
	bestURL := lanURL
	if tst.PublicURL != "" {
		bestURL = tst.PublicURL
	} else if tst.VPNURL != "" {
		bestURL = tst.VPNURL
	}
	inviteCode := "MESH-" + base64.RawURLEncoding.EncodeToString([]byte(bestURL))
	inviteLink := bestURL + "/?peer=" + url.QueryEscape(bestURL)

	return map[string]any{
		"lanUrl":     lanURL,
		"vpnUrl":     tst.VPNURL,
		"publicUrl":  tst.PublicURL,
		"bestUrl":    bestURL,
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
	snap := s.indexer.Snapshot()

	onlineCount := 0
	sessionCount := 1
	if s.sessions != nil {
		onlineCount = s.sessions.OnlineCount()
		sessionCount = len(s.sessions.ListSessions(s.sessionTokenFromRequest(r)))
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"node":         s.discovery.Self(),
		"lanUrl":       fmt.Sprintf("http://%s:%d", s.lanIP, s.port),
		"docCount":     len(snap.Docs),
		"chunkCount":   len(snap.Chunks),
		"peerCount":    len(s.discovery.Peers()),
		"fileCount":    len(s.vault.List()),
		"onlineCount":  onlineCount,
		"sessionCount": sessionCount,
		"modelStatus":  modelSt,
		"modelRuntime": s.resources.Runtime(),
		"tunnel":       s.tunnel.Status(),
		"connectInfo":  s.buildConnectInfo(),
	})
}

func (s *Server) handlePeers(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"self":  s.discovery.Self(),
		"peers": s.discovery.Peers(),
	})
}

func (s *Server) handlePeerConnect(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		Address string `json:"address"`
	}
	if !decodeJSON(w, r, &req) {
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
	sid := s.sessionIDFromQuery(r)
	switch r.Method {
	case http.MethodGet:
		if !s.requireSessionAccess(w, r, sid) {
			return
		}
		writeJSON(w, http.StatusOK, s.vault.ListBySession(sid))
	case http.MethodDelete:
		if !s.requireSessionManage(w, r, sid) {
			return
		}
		count, err := s.vault.ClearSession(sid)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		actor := s.actorNameFromRequest(r)
		s.BroadcastSessionEvent(sid, "files_cleared", map[string]any{
			"sessionId": sid,
			"clearedBy": actor,
			"count":     count,
		})
		writeJSON(w, http.StatusOK, map[string]any{"cleared": count, "clearedBy": actor})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleFileUpload(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	if err := r.ParseMultipartForm(256 << 20); err != nil {
		http.Error(w, "multipart parse failed: "+err.Error(), http.StatusBadRequest)
		return
	}
	sid := store.NormalizeSessionID(r.FormValue("sessionId"))
	if !s.requireSessionAccess(w, r, sid) {
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		http.Error(w, "missing file field", http.StatusBadRequest)
		return
	}
	defer file.Close()

	uploader := strings.TrimSpace(r.FormValue("uploader"))
	if uploader == "" {
		uploader = s.discovery.Self().Name
	}

	vf, err := s.vault.SaveInSession(sid, header.Filename, uploader, file)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.BroadcastSessionEvent(sid, "file_added", vf)
	writeJSON(w, http.StatusOK, vf)
}

func (s *Server) handleFileByID(w http.ResponseWriter, r *http.Request) {
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/files/"), "/")
	if id == "" {
		http.Error(w, "missing file id", http.StatusBadRequest)
		return
	}

	vf, diskPath, ok := s.vault.ResolvePath(id)
	if !ok {
		http.Error(w, "file not found", http.StatusNotFound)
		return
	}
	sid := store.NormalizeSessionID(vf.SessionID)

	switch r.Method {
	case http.MethodGet:
		if !s.requireSessionAccess(w, r, sid) {
			return
		}
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", vf.Name))
		http.ServeFile(w, r, diskPath)
	case http.MethodDelete:
		if !s.requireSessionAccess(w, r, sid) {
			return
		}
		actor := s.actorNameFromRequest(r)
		isOwner := s.sessions == nil || s.sessions.CanManage(s.sessionTokenFromRequest(r), isLoopbackRequest(r), sid) || strings.EqualFold(strings.TrimSpace(vf.UploadedBy), actor)
		if !isOwner {
			http.Error(w, session.ErrForbidden.Error(), http.StatusForbidden)
			return
		}
		deleted, found, err := s.vault.Delete(id)
		if !found {
			http.Error(w, "file not found", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.BroadcastSessionEvent(sid, "file_deleted", map[string]string{
			"id":        id,
			"name":      deleted.Name,
			"sessionId": sid,
		})
		writeJSON(w, http.StatusOK, map[string]any{"deleted": true, "id": id})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleExportDB(w http.ResponseWriter, r *http.Request) {
	snap := s.indexer.Snapshot()
	s.kb.ReconcileWithDocs(snap.Docs)
	docs := make([]store.BackupDocument, 0, len(snap.Docs))
	for _, d := range snap.Docs {
		docs = append(docs, store.BackupDocument{RelPath: d.RelPath, Content: d.Content})
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="meshmind_backup.json"`)
	_ = json.NewEncoder(w).Encode(store.BackupBundle{DB: s.store.Snapshot(), Documents: docs})
}

func (s *Server) handleExportChat(w http.ResponseWriter, r *http.Request) {
	sid := s.sessionIDFromQuery(r)
	if !s.requireSessionAccess(w, r, sid) {
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="meshmind_chat_%s.md"`, sid))
	_, _ = w.Write([]byte(s.store.ExportChatMarkdownForSession(sid)))
}

func (s *Server) handleExportAIHistory(w http.ResponseWriter, r *http.Request) {
	sid := s.sessionIDFromQuery(r)
	if !s.requireSessionAccess(w, r, sid) {
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="meshmind_ai_history_%s.md"`, sid))
	_, _ = w.Write([]byte(s.store.ExportAIHistoryMarkdownForSession(sid)))
}

func (s *Server) handleImportDB(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var bundle store.BackupBundle
	if !decodeJSON(w, r, &bundle) {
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
	if s.sessions != nil {
		s.BroadcastEvent("sessions_updated", map[string]any{
			"sessions":    s.sessions.ListSessions(""),
			"onlineCount": s.sessions.OnlineCount(),
		})
	}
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
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		AutoDownload *bool `json:"autoDownload"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	autoDl := req.AutoDownload == nil || *req.AutoDownload
	st, err := s.tunnel.Start(autoDl)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, st)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleTunnelStop(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	writeJSON(w, http.StatusOK, s.tunnel.Stop())
}

func (s *Server) handleTunnelCustom(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		URL string `json:"url"`
	}
	if !decodeJSON(w, r, &req) {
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
	sid := s.sessionIDFromQuery(r)
	switch r.Method {
	case http.MethodGet:
		if !s.requireSessionAccess(w, r, sid) {
			return
		}
		writeJSON(w, http.StatusOK, s.store.ChatHistoryForSession(sid))
	case http.MethodDelete:
		if !s.requireSessionManage(w, r, sid) {
			return
		}
		actor := s.actorNameFromRequest(r)
		notice := store.ChatMessage{
			ID:        fmt.Sprintf("sys-%d", time.Now().UnixNano()),
			SessionID: sid,
			Sender:    "MeshMind",
			Text:      fmt.Sprintf("%s очистил историю чата ({count} сообщ.)", actor),
			Encrypted: true,
			CreatedAt: time.Now(),
		}
		count, err := s.store.ClearChatForSession(sid, &notice)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		s.BroadcastSessionEvent(sid, "chat_cleared", map[string]any{
			"sessionId": sid,
			"clearedBy": actor,
			"count":     count,
			"notice":    notice,
		})
		writeJSON(w, http.StatusOK, map[string]any{
			"cleared":   count,
			"clearedBy": actor,
			"notice":    notice,
		})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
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
