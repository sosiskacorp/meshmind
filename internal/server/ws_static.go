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

	"meshmind/internal/session"
	"meshmind/internal/store"
)

type wsClient struct {
	token      string
	clientID   string
	userID     string
	nickname   string
	device     string
	sessionID  string
	registered bool
}

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool { return true },
}

func (s *Server) broadcastRaw(raw []byte, allowed map[*websocket.Conn]bool) {
	s.wsMu.Lock()
	defer s.wsMu.Unlock()
	for conn := range s.wsClients {
		if allowed != nil && !allowed[conn] {
			continue
		}
		if err := conn.WriteMessage(websocket.TextMessage, raw); err != nil {
			_ = conn.Close()
			delete(s.wsClients, conn)
		}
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
	s.broadcastRaw(raw, nil)
}

// BroadcastSessionEvent sends an event only to WS clients authorized to access sessionID.
func (s *Server) BroadcastSessionEvent(sessionID, eventType string, payload any) {
	sid := store.NormalizeSessionID(sessionID)
	if s.sessions == nil || s.sessions.CanAccess("", sid) {
		s.BroadcastEvent(eventType, payload)
		return
	}
	raw, err := json.Marshal(map[string]any{
		"type":    eventType,
		"payload": payload,
	})
	if err != nil {
		return
	}

	// Snapshot tokens under wsMu, then verify session access outside wsMu to prevent lock ordering cycles.
	s.wsMu.Lock()
	snap := make(map[*websocket.Conn]string, len(s.wsClients))
	for conn, c := range s.wsClients {
		snap[conn] = c.token
	}
	s.wsMu.Unlock()

	allowed := make(map[*websocket.Conn]bool, len(snap))
	for conn, tok := range snap {
		if s.sessions.CanAccess(tok, sid) {
			allowed[conn] = true
		}
	}
	s.broadcastRaw(raw, allowed)
}

func (s *Server) disconnectWSByToken(token string) {
	if token == "" {
		return
	}
	notice, _ := json.Marshal(map[string]any{
		"type": "session_revoked",
		"payload": map[string]string{
			"reason": "Клиентская сессия отключена",
		},
	})
	s.wsMu.Lock()
	var victims []*websocket.Conn
	for conn, c := range s.wsClients {
		if c.token == token {
			victims = append(victims, conn)
			delete(s.wsClients, conn)
		}
	}
	s.wsMu.Unlock()

	for _, conn := range victims {
		_ = conn.WriteMessage(websocket.TextMessage, notice)
		_ = conn.Close()
	}
}

func (s *Server) handleWS(w http.ResponseWriter, r *http.Request) {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}

	initToken := s.sessionTokenFromRequest(r)
	initSID := s.sessionIDFromQuery(r)
	uaDevice := session.DetectDevice(r.UserAgent())
	client := &wsClient{
		token:     initToken,
		device:    uaDevice,
		sessionID: initSID,
	}

	if s.sessions != nil && initToken != "" {
		tok, cid, sid := s.sessions.RegisterWS(initToken, "", "", uaDevice, initSID)
		client.token = tok
		client.clientID = cid
		client.sessionID = sid
		client.registered = true
	}

	s.wsMu.Lock()
	s.wsClients[conn] = client
	s.wsMu.Unlock()

	defer func() {
		s.wsMu.Lock()
		c, present := s.wsClients[conn]
		delete(s.wsClients, conn)
		s.wsMu.Unlock()
		if present && c.registered && s.sessions != nil {
			s.sessions.UnregisterWS(c.token)
		}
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
			Type      string `json:"type"`
			Token     string `json:"token"`
			SessionID string `json:"sessionId"`
			UserID    string `json:"userId"`
			Nickname  string `json:"nickname"`
			Device    string `json:"device"`
			Sender    string `json:"sender"`
			SenderID  string `json:"senderId"`
			Text      string `json:"text"`
		}
		if err := json.Unmarshal(msgBytes, &incoming); err != nil {
			continue
		}

		switch incoming.Type {
		case "hello", "join_session":
			if s.sessions == nil {
				continue
			}
			targetSID := client.sessionID
			if strings.TrimSpace(incoming.SessionID) != "" {
				targetSID = store.NormalizeSessionID(incoming.SessionID)
			}
			dev := strings.TrimSpace(incoming.Device)
			if dev == "" {
				dev = client.device
			}
			reqTok := strings.TrimSpace(incoming.Token)

			var newTok, newCID, newSID string
			if client.registered && (reqTok == "" || reqTok == client.token) {
				newSID = s.sessions.UpdateWS(client.token, incoming.UserID, incoming.Nickname, dev, targetSID)
				newTok = client.token
				newCID = client.clientID
			} else {
				oldRegistered := client.registered
				oldTok := client.token
				newTok, newCID, newSID = s.sessions.RegisterWS(reqTok, incoming.UserID, incoming.Nickname, dev, targetSID)
				if oldRegistered && oldTok != newTok {
					s.sessions.UnregisterWS(oldTok)
				}
			}

			s.wsMu.Lock()
			client.token = newTok
			client.clientID = newCID
			client.userID = strings.TrimSpace(incoming.UserID)
			client.nickname = strings.TrimSpace(incoming.Nickname)
			client.device = dev
			client.sessionID = newSID
			client.registered = true
			s.wsMu.Unlock()

		case "chat":
			if strings.TrimSpace(incoming.Text) == "" {
				continue
			}
			sid := client.sessionID
			if strings.TrimSpace(incoming.SessionID) != "" {
				sid = store.NormalizeSessionID(incoming.SessionID)
			} else {
				sid = store.NormalizeSessionID(sid)
			}
			if s.sessions != nil && !s.sessions.CanAccess(client.token, sid) {
				continue
			}
			sender := strings.TrimSpace(incoming.Sender)
			if sender == "" {
				sender = s.discovery.Self().Name
			}
			msg := store.ChatMessage{
				ID:        fmt.Sprintf("%d", time.Now().UnixNano()),
				SessionID: sid,
				Sender:    sender,
				SenderID:  strings.TrimSpace(incoming.SenderID),
				Text:      strings.TrimSpace(incoming.Text),
				Encrypted: true,
				CreatedAt: time.Now(),
			}
			_ = s.store.AppendChat(msg)
			s.BroadcastSessionEvent(sid, "chat", msg)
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
