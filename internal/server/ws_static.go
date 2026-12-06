package server

import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gorilla/websocket"

	"meshmind/internal/store"
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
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
