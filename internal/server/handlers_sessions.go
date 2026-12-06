package server

import (
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"

	"meshmind/internal/session"
	"meshmind/internal/store"
)

func isLoopbackRequest(r *http.Request) bool {
	if r.Header.Get("CF-Connecting-IP") != "" || r.Header.Get("X-Forwarded-For") != "" || r.Header.Get("X-Real-IP") != "" {
		return false
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	return ip != nil && ip.IsLoopback()
}

func (s *Server) actorNameFromRequest(r *http.Request) string {
	if encoded := strings.TrimSpace(r.Header.Get("X-User-Name-Uri")); encoded != "" {
		if decoded, err := url.QueryUnescape(encoded); err == nil && strings.TrimSpace(decoded) != "" {
			return strings.TrimSpace(decoded)
		}
	}
	if name := strings.TrimSpace(r.Header.Get("X-User-Name")); name != "" {
		return name
	}
	if name := strings.TrimSpace(r.URL.Query().Get("actor")); name != "" {
		return name
	}
	if s.sessions != nil {
		if nick := s.sessions.ActorName(s.sessionTokenFromRequest(r)); nick != "" {
			return nick
		}
	}
	if isLoopbackRequest(r) {
		return "Хост"
	}
	return "Участник"
}

func (s *Server) sessionTokenFromRequest(r *http.Request) string {
	if tok := strings.TrimSpace(r.Header.Get("X-Session-Token")); tok != "" {
		return tok
	}
	return strings.TrimSpace(r.URL.Query().Get("token"))
}

func (s *Server) sessionIDFromQuery(r *http.Request) string {
	return store.NormalizeSessionID(r.URL.Query().Get("sessionId"))
}

func (s *Server) requireSessionAccess(w http.ResponseWriter, r *http.Request, sessionID string) bool {
	if s.sessions == nil {
		return true
	}
	if !s.sessions.CanAccess(s.sessionTokenFromRequest(r), sessionID) {
		http.Error(w, "session requires PIN", http.StatusForbidden)
		return false
	}
	return true
}

func (s *Server) requireSessionManage(w http.ResponseWriter, r *http.Request, sessionID string) bool {
	if !s.requireSessionAccess(w, r, sessionID) {
		return false
	}
	if s.sessions == nil {
		return true
	}
	if !s.sessions.CanManage(s.sessionTokenFromRequest(r), isLoopbackRequest(r), sessionID) {
		http.Error(w, session.ErrForbidden.Error(), http.StatusForbidden)
		return false
	}
	return true
}

func writeSessionErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, session.ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, session.ErrInvalidPin), errors.Is(err, session.ErrForbidden):
		http.Error(w, err.Error(), http.StatusForbidden)
	case errors.Is(err, session.ErrProtectedDefault), errors.Is(err, session.ErrBadInput):
		http.Error(w, err.Error(), http.StatusBadRequest)
	default:
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}

func (s *Server) cleanupDeletedSessionAssets(sessionIDs ...string) {
	if len(sessionIDs) == 0 {
		return
	}
	for _, sid := range sessionIDs {
		if s.kb != nil {
			_, _ = s.kb.ClearSessionMaterials(sid)
		}
		if s.vault != nil {
			_, _ = s.vault.ClearSession(sid)
		}
	}
	s.BroadcastEvent("kb_updated", map[string]string{"kind": "session_deleted"})
}

func (s *Server) handleSessions(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeJSON(w, http.StatusOK, map[string]any{"sessions": []any{}, "clients": []any{}, "onlineCount": 0})
		return
	}
	token := s.sessionTokenFromRequest(r)
	isHost := isLoopbackRequest(r)

	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"sessions":    s.sessions.ListSessionsFor(token, isHost),
			"clients":     s.sessions.ListClients(),
			"onlineCount": s.sessions.OnlineCount(),
			"isHost":      isHost,
		})
	case http.MethodPost:
		var req struct {
			Name        string `json:"name"`
			Description string `json:"description"`
			Pin         string `json:"pin"`
			CreatedBy   string `json:"createdBy"`
			OwnerID     string `json:"ownerId"`
			UserID      string `json:"userId"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		ownerID := strings.TrimSpace(req.OwnerID)
		if ownerID == "" {
			ownerID = strings.TrimSpace(req.UserID)
		}
		view, newTok, err := s.sessions.CreateSessionWithOwner(token, req.Name, req.Description, req.Pin, req.CreatedBy, ownerID)
		if err != nil {
			writeSessionErr(w, err)
			return
		}
		writeJSON(w, http.StatusCreated, map[string]any{
			"session": view,
			"token":   newTok,
		})
	case http.MethodDelete:
		deletedIDs, err := s.sessions.DeleteAllNonDefaultSessions(isHost)
		if err != nil {
			writeSessionErr(w, err)
			return
		}
		s.cleanupDeletedSessionAssets(deletedIDs...)
		writeJSON(w, http.StatusOK, map[string]any{
			"deleted":    len(deletedIDs),
			"sessionIds": deletedIDs,
		})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleSessionByID(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		http.Error(w, "sessions disabled", http.StatusServiceUnavailable)
		return
	}
	path := strings.TrimPrefix(r.URL.Path, "/api/sessions/")
	token := s.sessionTokenFromRequest(r)

	if strings.HasSuffix(path, "/join") {
		if !requireMethod(w, r, http.MethodPost) {
			return
		}
		id := strings.TrimSuffix(path, "/join")
		var req struct {
			Pin      string `json:"pin"`
			UserID   string `json:"userId"`
			Nickname string `json:"nickname"`
			Device   string `json:"device"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		dev := strings.TrimSpace(req.Device)
		if dev == "" {
			dev = session.DetectDevice(r.UserAgent())
		}
		res, err := s.sessions.JoinSession(token, id, req.Pin, req.UserID, req.Nickname, dev)
		if err != nil {
			writeSessionErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, res)
		return
	}

	id := strings.Trim(path, "/")
	if id == "" {
		http.Error(w, "missing session id", http.StatusBadRequest)
		return
	}

	isHost := isLoopbackRequest(r)
	switch r.Method {
	case http.MethodPut:
		if !s.requireSessionManage(w, r, id) {
			return
		}
		var req struct {
			Name        string  `json:"name"`
			Description string  `json:"description"`
			Pin         *string `json:"pin"`
			ClearPin    bool    `json:"clearPin"`
		}
		if !decodeJSON(w, r, &req) {
			return
		}
		view, err := s.sessions.UpdateSession(token, id, req.Name, req.Description, req.Pin, req.ClearPin)
		if err != nil {
			writeSessionErr(w, err)
			return
		}
		writeJSON(w, http.StatusOK, view)
	case http.MethodDelete:
		if err := s.sessions.DeleteSessionAuth(token, id, isHost); err != nil {
			writeSessionErr(w, err)
			return
		}
		s.cleanupDeletedSessionAssets(id)
		writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func (s *Server) handleSessionClients(w http.ResponseWriter, r *http.Request) {
	if s.sessions == nil {
		writeJSON(w, http.StatusOK, []any{})
		return
	}
	writeJSON(w, http.StatusOK, s.sessions.ListClients())
}

func (s *Server) handleSessionClientByID(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodDelete) {
		return
	}
	if s.sessions == nil {
		writeJSON(w, http.StatusOK, map[string]bool{"revoked": false})
		return
	}
	clientID := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/sessions/clients/"), "/")
	if clientID == "" {
		http.Error(w, "missing client id", http.StatusBadRequest)
		return
	}
	revokedTok, ok := s.sessions.RevokeClientByID(clientID)
	if ok && revokedTok != "" {
		s.disconnectWSByToken(revokedTok)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"revoked": ok})
}
