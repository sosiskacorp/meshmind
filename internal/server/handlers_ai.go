package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"meshmind/internal/ai"
	"meshmind/internal/discovery"
	"meshmind/internal/store"
)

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
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		PeerID     string `json:"peerId"`
		Model      string `json:"model"`
		Profile    string `json:"profile"`
		SwitchedBy string `json:"switchedBy"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	writeJSON(w, http.StatusOK, s.resources.SwitchModel(r.Context(), req.PeerID, req.Model, req.Profile, req.SwitchedBy))
}

func (s *Server) handleAIUnload(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	writeJSON(w, http.StatusOK, s.resources.UnloadAll(r.Context()))
}

func (s *Server) handleAIStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.tracker.Status())
}

func (s *Server) handleAIHistory(w http.ResponseWriter, r *http.Request) {
	sid := s.sessionIDFromQuery(r)
	if !s.requireSessionAccess(w, r, sid) {
		return
	}
	hist := s.store.AIHistoryForSession(sid)
	if hist == nil {
		hist = []store.AITurn{}
	}
	writeJSON(w, http.StatusOK, hist)
}

func (s *Server) handleAIAsk(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		SessionID string `json:"sessionId"`
		RequestID string `json:"requestId"`
		Question  string `json:"question"`
		Model     string `json:"model"`
		PeerID    string `json:"peerId"`
		UserName  string `json:"userName"`
		UserID    string `json:"userId"`
	}
	if !decodeJSON(w, r, &req) {
		return
	}
	sid := store.NormalizeSessionID(req.SessionID)
	if !s.requireSessionAccess(w, r, sid) {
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
		SessionID: sid,
		RequestID: reqID,
		AskedBy:   userName,
		AskedByID: userID,
		Question:  q,
		Provider:  "Ollama",
		Model:     model,
		CreatedAt: time.Now(),
	}
	s.BroadcastSessionEvent(sid, "ai_turn_started", initialTurn)

	resp := s.ollama.AnswerWithRAG(
		r.Context(), reqID, userName, s.discovery.Self().Name,
		q, model, prof, hits, s.identity, remoteURL, remotePub, s.tracker,
		func(delta string) {
			s.BroadcastSessionEvent(sid, "ai_stream", map[string]string{
				"id":        turnID,
				"sessionId": sid,
				"requestId": reqID,
				"delta":     delta,
			})
		},
	)

	finalTurn := store.AITurn{
		ID:        turnID,
		SessionID: sid,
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
	s.BroadcastSessionEvent(sid, "ai_turn_completed", finalTurn)

	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAICancel(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var req struct {
		RequestID string `json:"requestId"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	writeJSON(w, http.StatusOK, map[string]bool{"cancelled": s.tracker.Cancel(strings.TrimSpace(req.RequestID))})
}

func (s *Server) handleAIProxy(w http.ResponseWriter, r *http.Request) {
	if !requireMethod(w, r, http.MethodPost) {
		return
	}
	var env ai.ProxyEnvelope
	if !decodeJSON(w, r, &env) {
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
	ans, err := s.ollama.ChatStream(reqCtx, payload.Model, payload.SystemPrompt, payload.UserPrompt, s.resources.GetProfile(), nil)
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
