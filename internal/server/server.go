package server

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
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
	"meshmind/internal/search"
	filesync "meshmind/internal/sync"
	"meshmind/internal/tunnel"
	webui "meshmind/web"
)

type Server struct {
	port      int
	lanIP     string
	identity  *crypto.Identity
	discovery *discovery.Manager
	indexer   *indexer.Indexer
	search    *search.Engine
	ollama    *ai.OllamaClient
	tracker   *ai.InferenceTracker
	tunnel    *tunnel.Manager
	vault     *filesync.FileVault
	webDir    string
	embedded  fs.FS

	wsMu      sync.Mutex
	wsClients map[*websocket.Conn]bool
	chatMu    sync.RWMutex
	chatLog   []ChatMessage
}

type ChatMessage struct {
	ID        string    `json:"id"`
	Sender    string    `json:"sender"`
	Text      string    `json:"text"`
	Encrypted bool      `json:"encrypted"`
	CreatedAt time.Time `json:"createdAt"`
}

func New(
	port int,
	identity *crypto.Identity,
	disc *discovery.Manager,
	idx *indexer.Indexer,
	eng *search.Engine,
	ollama *ai.OllamaClient,
	tracker *ai.InferenceTracker,
	tun *tunnel.Manager,
	vault *filesync.FileVault,
	webDir string,
) *Server {
	embeddedDist, _ := fs.Sub(webui.DistFS, "dist")
	return &Server{
		port:      port,
		lanIP:     detectLanIP(),
		identity:  identity,
		discovery: disc,
		indexer:   idx,
		search:    eng,
		ollama:    ollama,
		tracker:   tracker,
		tunnel:    tun,
		vault:     vault,
		webDir:    webDir,
		embedded:  embeddedDist,
		wsClients: make(map[*websocket.Conn]bool),
		chatLog: []ChatMessage{
			{
				ID:        "boot-1",
				Sender:    "MeshMind",
				Text:      "Узел MeshMind запущен. Поддерживаются LAN Wi-Fi, VPN (Tailscale/ZeroTier) и удалённый доступ через туннель.",
				Encrypted: true,
				CreatedAt: time.Now(),
			},
		},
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
	mux.HandleFunc("/api/docs", s.handleDocs)
	mux.HandleFunc("/api/docs/", s.handleDocByID)
	mux.HandleFunc("/api/search", s.handleSearch)
	mux.HandleFunc("/api/graph", s.handleGraph)
	mux.HandleFunc("/api/peers", s.handlePeers)
	mux.HandleFunc("/api/peers/connect", s.handlePeerConnect)
	mux.HandleFunc("/api/files", s.handleFiles)
	mux.HandleFunc("/api/files/upload", s.handleFileUpload)
	mux.HandleFunc("/api/files/", s.handleFileDownload)
	mux.HandleFunc("/api/ai/models", s.handleAIModels)
	mux.HandleFunc("/api/ai/status", s.handleAIStatus)
	mux.HandleFunc("/api/ai/ask", s.handleAIAsk)
	mux.HandleFunc("/api/ai/proxy", s.handleAIProxy)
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

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	hasOllama, models := s.ollama.DetectModels()
	modelSt := s.tracker.Status()
	s.discovery.UpdateSelf(hasOllama, models, modelSt)
	self := s.discovery.Self()
	snap := s.indexer.Snapshot()

	writeJSON(w, http.StatusOK, map[string]any{
		"node":        self,
		"lanUrl":      fmt.Sprintf("http://%s:%d", s.lanIP, s.port),
		"docCount":    len(snap.Docs),
		"chunkCount":  len(snap.Chunks),
		"peerCount":   len(s.discovery.Peers()),
		"fileCount":   len(s.vault.List()),
		"modelStatus": modelSt,
		"tunnel":      s.tunnel.Status(),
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
	writeJSON(w, http.StatusOK, s.search.Graph())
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
		"available":   hasOllama,
		"models":      models,
		"peers":       s.discovery.Peers(),
		"modelStatus": modelSt,
	})
}

func (s *Server) handleAIStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.tracker.Status())
}

func (s *Server) handleAIAsk(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	var req struct {
		Question string `json:"question"`
		Model    string `json:"model"`
		PeerID   string `json:"peerId"`
		UserName string `json:"userName"`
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

	hits := s.search.Search(q, 4)

	var remoteURL, remotePub string
	if req.PeerID != "" && req.PeerID != "local" {
		if peer, ok := s.discovery.GetPeer(req.PeerID); ok {
			remoteURL = discovery.ResolvePeerURL(peer)
			remotePub = peer.PublicKey
			if req.Model == "" && len(peer.Models) > 0 {
				req.Model = peer.Models[0]
			}
		}
	}

	if req.Model == "" {
		if ok, models := s.ollama.DetectModels(); ok && len(models) > 0 {
			req.Model = models[0]
		}
	}

	resp := s.ollama.AnswerWithRAG(userName, s.discovery.Self().Name, q, req.Model, hits, s.identity, remoteURL, remotePub, s.tracker)
	writeJSON(w, http.StatusOK, resp)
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

	release := s.tracker.Acquire(sender, "WAN/LAN Peer", payload.Model)
	ans, err := s.ollama.Chat(payload.Model, payload.SystemPrompt, payload.UserPrompt)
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

func (s *Server) handleTunnelStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.tunnel.Status())
}

func (s *Server) handleTunnelStart(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	st, err := s.tunnel.Start()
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
	s.chatMu.RLock()
	defer s.chatMu.RUnlock()
	writeJSON(w, http.StatusOK, s.chatLog)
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
			Type   string `json:"type"`
			Sender string `json:"sender"`
			Text   string `json:"text"`
		}
		if err := json.Unmarshal(msgBytes, &incoming); err != nil {
			continue
		}
		if incoming.Type == "chat" && strings.TrimSpace(incoming.Text) != "" {
			sender := strings.TrimSpace(incoming.Sender)
			if sender == "" {
				sender = s.discovery.Self().Name
			}
			msg := ChatMessage{
				ID:        fmt.Sprintf("%d", time.Now().UnixNano()),
				Sender:    sender,
				Text:      strings.TrimSpace(incoming.Text),
				Encrypted: true,
				CreatedAt: time.Now(),
			}
			s.chatMu.Lock()
			s.chatLog = append(s.chatLog, msg)
			if len(s.chatLog) > 100 {
				s.chatLog = s.chatLog[len(s.chatLog)-100:]
			}
			s.chatMu.Unlock()
			s.BroadcastEvent("chat", msg)
		}
	}
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean(r.URL.Path)), "/")
	if clean == "." || clean == "" {
		clean = "index.html"
	}

	// Prefer explicit disk --web directory if present (useful during development)
	if s.webDir != "" {
		diskPath := filepath.Join(s.webDir, filepath.FromSlash(clean))
		if info, err := os.Stat(diskPath); err == nil && !info.IsDir() {
			http.ServeFile(w, r, diskPath)
			return
		}
	}

	// Fall back to embedded cross-platform SPA bundle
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
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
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
