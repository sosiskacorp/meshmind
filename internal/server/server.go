package server

import (
	"encoding/json"
	"io/fs"
	"net"
	"net/http"
	"sync"

	"github.com/gorilla/websocket"

	"meshmind/internal/ai"
	"meshmind/internal/crypto"
	"meshmind/internal/discovery"
	"meshmind/internal/indexer"
	"meshmind/internal/kb"
	"meshmind/internal/search"
	"meshmind/internal/session"
	"meshmind/internal/store"
	filesync "meshmind/internal/sync"
	"meshmind/internal/tunnel"
	webui "meshmind/web"
)

// Config holds dependencies for constructing the HTTP/WebSocket server.
type Config struct {
	Port      int
	VaultDir  string
	Identity  *crypto.Identity
	Store     *store.Store
	Sessions  *session.Manager
	KB        *kb.Manager
	Discovery *discovery.Manager
	Indexer   *indexer.Indexer
	Search    *search.Engine
	Ollama    *ai.OllamaClient
	Tracker   *ai.InferenceTracker
	Resources *ai.ResourceManager
	Tunnel    *tunnel.Manager
	Vault     *filesync.FileVault
	WebDir    string
}

type Server struct {
	port      int
	lanIP     string
	vaultDir  string
	identity  *crypto.Identity
	store     *store.Store
	sessions  *session.Manager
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
	wsClients map[*websocket.Conn]*wsClient
}

// New creates an HTTP/WebSocket Server wired from Config.
func New(cfg Config) *Server {
	embeddedDist, _ := fs.Sub(webui.DistFS, "dist")
	return &Server{
		port:      cfg.Port,
		lanIP:     detectLanIP(),
		vaultDir:  cfg.VaultDir,
		identity:  cfg.Identity,
		store:     cfg.Store,
		sessions:  cfg.Sessions,
		kb:        cfg.KB,
		discovery: cfg.Discovery,
		indexer:   cfg.Indexer,
		search:    cfg.Search,
		ollama:    cfg.Ollama,
		tracker:   cfg.Tracker,
		resources: cfg.Resources,
		tunnel:    cfg.Tunnel,
		vault:     cfg.Vault,
		webDir:    cfg.WebDir,
		embedded:  embeddedDist,
		wsClients: make(map[*websocket.Conn]*wsClient),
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
	mux.HandleFunc("/api/kb/import-project", s.handleKBImportProject)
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
	mux.HandleFunc("/api/files/", s.handleFileByID)

	// AI, Streaming, Cancellation & Resource-Aware Model Switching
	mux.HandleFunc("/api/ai/models", s.handleAIModels)
	mux.HandleFunc("/api/ai/runtime", s.handleAIRuntime)
	mux.HandleFunc("/api/ai/switch", s.handleAISwitch)
	mux.HandleFunc("/api/ai/unload", s.handleAIUnload)
	mux.HandleFunc("/api/ai/status", s.handleAIStatus)
	mux.HandleFunc("/api/ai/instructions", s.handleAIInstructions)
	mux.HandleFunc("/api/ai/history", s.handleAIHistory)
	mux.HandleFunc("/api/ai/ask", s.handleAIAsk)
	mux.HandleFunc("/api/ai/cancel", s.handleAICancel)
	mux.HandleFunc("/api/ai/proxy", s.handleAIProxy)

	// Backups & Exports
	mux.HandleFunc("/api/export/db", s.handleExportDB)
	mux.HandleFunc("/api/export/chat", s.handleExportChat)
	mux.HandleFunc("/api/export/ai-history", s.handleExportAIHistory)
	mux.HandleFunc("/api/import/db", s.handleImportDB)

	// Workspace & Client Sessions
	mux.HandleFunc("/api/sessions", s.handleSessions)
	mux.HandleFunc("/api/sessions/clients", s.handleSessionClients)
	mux.HandleFunc("/api/sessions/clients/", s.handleSessionClientByID)
	mux.HandleFunc("/api/sessions/", s.handleSessionByID)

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

func requireMethod(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method != method {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return false
	}
	return true
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	if err := json.NewDecoder(r.Body).Decode(dst); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return false
	}
	return true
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
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-Session-Token, X-User-Name, X-User-Name-Uri")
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
