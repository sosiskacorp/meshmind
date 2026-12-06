package session

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"meshmind/internal/store"
)

var (
	ErrNotFound         = errors.New("сессия не найдена")
	ErrInvalidPin       = errors.New("неверный PIN-код сессии")
	ErrProtectedDefault = errors.New("нельзя удалить базовую сессию")
	ErrBadInput         = errors.New("укажите корректное название сессии")
	ErrForbidden        = errors.New("очищать общую историю или удалять чужую сессию может только хост узла или создатель сессии")
)

const offlineClientTTL = 15 * time.Minute

// SessionView represents a sanitized WorkspaceSession for API responses (no PinHash).
type SessionView struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	HasPin      bool      `json:"hasPin"`
	Unlocked    bool      `json:"unlocked"`
	CanManage   bool      `json:"canManage"`
	OwnerID     string    `json:"ownerId,omitempty"`
	CreatedBy   string    `json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
	ChatCount   int       `json:"chatCount"`
	AICount     int       `json:"aiCount"`
	OnlineCount int       `json:"onlineCount"`
}

// ClientView represents a live or recently active browser/device client session.
type ClientView struct {
	ClientID    string    `json:"clientId"`
	UserID      string    `json:"userId"`
	Nickname    string    `json:"nickname"`
	Device      string    `json:"device"`
	SessionID   string    `json:"sessionId"`
	Online      bool      `json:"online"`
	ConnectedAt time.Time `json:"connectedAt"`
	LastSeen    time.Time `json:"lastSeen"`
}

// JoinResult is returned when a client creates/joins a workspace session.
type JoinResult struct {
	Token    string      `json:"token"`
	ClientID string      `json:"clientId"`
	Session  SessionView `json:"session"`
	Client   ClientView  `json:"client"`
}

type clientRecord struct {
	token       string
	clientID    string
	userID      string
	nickname    string
	device      string
	sessionID   string
	unlocked    map[string]bool
	onlineCount int
	connectedAt time.Time
	lastSeen    time.Time
}

// Manager coordinates workspace sessions, PIN verification, ownership, and live client presence.
type Manager struct {
	store       *store.Store
	mu          sync.RWMutex
	clients     map[string]*clientRecord // keyed by secret token
	byID        map[string]string        // public clientID -> secret token
	ownerTokens map[string]string        // sessionID -> creator client token
	onChange    func(eventType string)
}

// NewManager creates a session Manager backed by Store.
func NewManager(st *store.Store, onChange func(eventType string)) *Manager {
	return &Manager{
		store:       st,
		clients:     make(map[string]*clientRecord),
		byID:        make(map[string]string),
		ownerTokens: make(map[string]string),
		onChange:    onChange,
	}
}

func randomHex(nBytes int) string {
	buf := make([]byte, nBytes)
	if _, err := rand.Read(buf); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("150405.000000")))
	}
	return hex.EncodeToString(buf)
}

func hashPin(pin string) string {
	clean := strings.TrimSpace(pin)
	if clean == "" {
		return ""
	}
	salt := randomHex(8)
	sum := sha256.Sum256([]byte(salt + ":" + clean))
	return salt + "$" + hex.EncodeToString(sum[:])
}

func verifyPin(pin, encoded string) bool {
	if encoded == "" {
		return true
	}
	parts := strings.SplitN(encoded, "$", 2)
	if len(parts) != 2 {
		return false
	}
	sum := sha256.Sum256([]byte(parts[0] + ":" + strings.TrimSpace(pin)))
	expected := hex.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(expected), []byte(parts[1])) == 1
}

// DetectDevice classifies a client device cleanly from User-Agent.
func DetectDevice(userAgent string) string {
	ua := strings.ToLower(userAgent)
	switch {
	case strings.Contains(ua, "ipad") || strings.Contains(ua, "tablet"):
		return "Tablet"
	case strings.Contains(ua, "mobi") || strings.Contains(ua, "android") || strings.Contains(ua, "iphone"):
		return "Mobile"
	default:
		return "Desktop"
	}
}

func (m *Manager) notify(eventType string) {
	if m.onChange != nil {
		m.onChange(eventType)
	}
}

func (m *Manager) ensureClientLocked(token, userID, nickname, device string) *clientRecord {
	if token != "" {
		if rec, ok := m.clients[token]; ok {
			applyClientMeta(rec, userID, nickname, device)
			rec.lastSeen = time.Now()
			return rec
		}
	}
	now := time.Now()
	newToken := randomHex(16)
	clientID := "c-" + randomHex(4)
	rec := &clientRecord{
		token:       newToken,
		clientID:    clientID,
		userID:      strings.TrimSpace(userID),
		nickname:    defaultNick(nickname),
		device:      defaultDevice(device),
		sessionID:   store.DefaultSessionID,
		unlocked:    make(map[string]bool),
		connectedAt: now,
		lastSeen:    now,
	}
	m.clients[newToken] = rec
	m.byID[clientID] = newToken
	return rec
}

func defaultNick(nick string) string {
	if clean := strings.TrimSpace(nick); clean != "" {
		return clean
	}
	return "Участник"
}

func defaultDevice(dev string) string {
	if clean := strings.TrimSpace(dev); clean != "" {
		return clean
	}
	return "Desktop"
}

func applyClientMeta(rec *clientRecord, userID, nickname, device string) {
	if u := strings.TrimSpace(userID); u != "" {
		rec.userID = u
	}
	if n := strings.TrimSpace(nickname); n != "" {
		rec.nickname = n
	}
	if d := strings.TrimSpace(device); d != "" {
		rec.device = d
	}
}

func toClientView(rec *clientRecord) ClientView {
	return ClientView{
		ClientID:    rec.clientID,
		UserID:      rec.userID,
		Nickname:    rec.nickname,
		Device:      rec.device,
		SessionID:   rec.sessionID,
		Online:      rec.onlineCount > 0,
		ConnectedAt: rec.connectedAt,
		LastSeen:    rec.lastSeen,
	}
}

func (m *Manager) pruneOfflineLocked(now time.Time) {
	for tok, rec := range m.clients {
		if rec.onlineCount <= 0 && now.Sub(rec.lastSeen) > offlineClientTTL {
			delete(m.byID, rec.clientID)
			delete(m.clients, tok)
		}
	}
}

func canManageLocked(ws store.WorkspaceSession, rec *clientRecord, ownerToken, token string, isHost bool) bool {
	if isHost {
		return true
	}
	if token != "" && ownerToken != "" && ownerToken == token {
		return true
	}
	if rec != nil && ws.OwnerID != "" && strings.TrimSpace(rec.userID) == strings.TrimSpace(ws.OwnerID) {
		return true
	}
	return false
}

func buildSessionView(ws store.WorkspaceSession, rec *clientRecord, canManage bool, chatCnt, aiCnt, onlineCnt int) SessionView {
	hasPin := ws.PinHash != ""
	unlocked := !hasPin || (rec != nil && rec.unlocked[ws.ID])
	return SessionView{
		ID:          ws.ID,
		Name:        ws.Name,
		Description: ws.Description,
		HasPin:      hasPin,
		Unlocked:    unlocked,
		CanManage:   canManage,
		OwnerID:     ws.OwnerID,
		CreatedBy:   ws.CreatedBy,
		CreatedAt:   ws.CreatedAt,
		UpdatedAt:   ws.UpdatedAt,
		ChatCount:   chatCnt,
		AICount:     aiCnt,
		OnlineCount: onlineCnt,
	}
}

func (m *Manager) findSession(sid string) (store.WorkspaceSession, bool) {
	snap := m.store.Snapshot()
	for _, ws := range snap.Sessions {
		if ws.ID == sid {
			return ws, true
		}
	}
	return store.WorkspaceSession{}, false
}

// CanManage reports whether the caller (host or session owner) may perform destructive operations on sessionID.
func (m *Manager) CanManage(token string, isHost bool, sessionID string) bool {
	if isHost {
		return true
	}
	sid := store.NormalizeSessionID(sessionID)
	ws, ok := m.findSession(sid)
	if !ok {
		return false
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	return canManageLocked(ws, m.clients[token], m.ownerTokens[sid], token, false)
}

// ActorName resolves the client's display nickname for a session token if present.
func (m *Manager) ActorName(token string) string {
	if token == "" {
		return ""
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	if rec, ok := m.clients[token]; ok {
		return rec.nickname
	}
	return ""
}

// ListSessions returns all workspace sessions annotated with counts and access status for token.
func (m *Manager) ListSessions(token string) []SessionView {
	return m.ListSessionsFor(token, false)
}

// ListSessionsFor returns all workspace sessions annotated with counts, PIN unlock, and management permissions.
func (m *Manager) ListSessionsFor(token string, isHost bool) []SessionView {
	snap := m.store.Snapshot()

	chatCounts := make(map[string]int)
	for _, c := range snap.ChatLog {
		chatCounts[store.NormalizeSessionID(c.SessionID)]++
	}
	aiCounts := make(map[string]int)
	for _, t := range snap.AIHistory {
		aiCounts[store.NormalizeSessionID(t.SessionID)]++
	}

	m.mu.RLock()
	rec := m.clients[token]
	onlineBySess := make(map[string]int)
	for _, c := range m.clients {
		if c.onlineCount > 0 {
			onlineBySess[store.NormalizeSessionID(c.sessionID)]++
		}
	}
	out := make([]SessionView, 0, len(snap.Sessions))
	for _, ws := range snap.Sessions {
		canManage := canManageLocked(ws, rec, m.ownerTokens[ws.ID], token, isHost)
		out = append(out, buildSessionView(ws, rec, canManage, chatCounts[ws.ID], aiCounts[ws.ID], onlineBySess[ws.ID]))
	}
	m.mu.RUnlock()

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].ID == store.DefaultSessionID {
			return true
		}
		if out[j].ID == store.DefaultSessionID {
			return false
		}
		return out[i].UpdatedAt.After(out[j].UpdatedAt)
	})
	return out
}

// ListClients returns online and recently active client sessions sorted by activity.
func (m *Manager) ListClients() []ClientView {
	now := time.Now()
	m.mu.Lock()
	m.pruneOfflineLocked(now)
	out := make([]ClientView, 0, len(m.clients))
	for _, rec := range m.clients {
		out = append(out, toClientView(rec))
	}
	m.mu.Unlock()

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Online != out[j].Online {
			return out[i].Online
		}
		return out[i].LastSeen.After(out[j].LastSeen)
	})
	return out
}

// OnlineCount returns how many unique client sessions currently have open WS connections.
func (m *Manager) OnlineCount() int {
	m.mu.RLock()
	defer m.mu.RUnlock()
	cnt := 0
	for _, rec := range m.clients {
		if rec.onlineCount > 0 {
			cnt++
		}
	}
	return cnt
}

// CanAccess returns whether the given client token may read/write sessionID.
func (m *Manager) CanAccess(token, sessionID string) bool {
	sid := store.NormalizeSessionID(sessionID)
	ws, ok := m.findSession(sid)
	if !ok {
		return false
	}
	if ws.PinHash == "" {
		return true
	}
	m.mu.RLock()
	defer m.mu.RUnlock()
	rec, exists := m.clients[token]
	return exists && rec.unlocked[sid]
}

// CreateSession adds a new workspace session, optionally PIN-protected, and unlocks it for caller.
func (m *Manager) CreateSession(token, name, description, pin, createdBy string) (SessionView, string, error) {
	return m.CreateSessionWithOwner(token, name, description, pin, createdBy, "")
}

// CreateSessionWithOwner adds a new workspace session owned by ownerID/caller token.
func (m *Manager) CreateSessionWithOwner(token, name, description, pin, createdBy, ownerID string) (SessionView, string, error) {
	cleanName := strings.TrimSpace(name)
	if cleanName == "" || len([]rune(cleanName)) > 80 {
		return SessionView{}, "", ErrBadInput
	}
	author := defaultNick(createdBy)
	resolvedOwner := strings.TrimSpace(ownerID)
	if resolvedOwner == "" && token != "" {
		m.mu.RLock()
		if existing, ok := m.clients[token]; ok {
			resolvedOwner = existing.userID
		}
		m.mu.RUnlock()
	}

	now := time.Now()
	ws := store.WorkspaceSession{
		ID:          "sess-" + randomHex(4),
		Name:        cleanName,
		Description: strings.TrimSpace(description),
		PinHash:     hashPin(pin),
		OwnerID:     resolvedOwner,
		CreatedBy:   author,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := m.store.Update(func(st *store.DBState) {
		st.Sessions = append(st.Sessions, ws)
	}); err != nil {
		return SessionView{}, "", err
	}

	m.mu.Lock()
	rec := m.ensureClientLocked(token, resolvedOwner, author, "")
	rec.unlocked[ws.ID] = true
	m.ownerTokens[ws.ID] = rec.token
	resolvedToken := rec.token
	view := buildSessionView(ws, rec, true, 0, 0, 0)
	m.mu.Unlock()

	m.notify("sessions_updated")
	return view, resolvedToken, nil
}

// UpdateSession renames, edits description, or updates/clears the PIN of a workspace session.
func (m *Manager) UpdateSession(token, sessionID, name, description string, pin *string, clearPin bool) (SessionView, error) {
	sid := store.NormalizeSessionID(sessionID)
	ws, ok := m.findSession(sid)
	if !ok {
		return SessionView{}, ErrNotFound
	}
	if !m.CanAccess(token, sid) {
		return SessionView{}, ErrInvalidPin
	}

	cleanName := strings.TrimSpace(name)
	if name != "" && cleanName == "" {
		return SessionView{}, ErrBadInput
	}
	var pinChanged bool
	err := m.store.Update(func(st *store.DBState) {
		for i := range st.Sessions {
			if st.Sessions[i].ID != sid {
				continue
			}
			if cleanName != "" {
				st.Sessions[i].Name = cleanName
			}
			if description != "" || clearPin {
				st.Sessions[i].Description = strings.TrimSpace(description)
			} else if strings.TrimSpace(description) == "" && description != "" {
				st.Sessions[i].Description = ""
			}
			if clearPin {
				st.Sessions[i].PinHash = ""
				pinChanged = true
			} else if pin != nil && strings.TrimSpace(*pin) != "" {
				st.Sessions[i].PinHash = hashPin(*pin)
				pinChanged = true
			}
			st.Sessions[i].UpdatedAt = time.Now()
			ws = st.Sessions[i]
			break
		}
	})
	if err != nil {
		return SessionView{}, err
	}

	m.mu.Lock()
	if pinChanged {
		for tok, rec := range m.clients {
			if tok != token {
				delete(rec.unlocked, sid)
			}
		}
		if ws.PinHash != "" && token != "" {
			if rec, exists := m.clients[token]; exists {
				rec.unlocked[sid] = true
			}
		}
	}
	rec := m.clients[token]
	canManage := canManageLocked(ws, rec, m.ownerTokens[sid], token, true)
	view := buildSessionView(ws, rec, canManage, 0, 0, 0)
	m.mu.Unlock()

	m.notify("sessions_updated")
	return view, nil
}

// DeleteSession removes a non-default workspace session and its scoped chat/AI history.
func (m *Manager) DeleteSession(token, sessionID string) error {
	return m.DeleteSessionAuth(token, sessionID, true)
}

// DeleteSessionAuth removes a non-default session if caller is host or creator and cleans scoped state.
func (m *Manager) DeleteSessionAuth(token, sessionID string, isHost bool) error {
	sid := store.NormalizeSessionID(sessionID)
	if sid == store.DefaultSessionID {
		return ErrProtectedDefault
	}
	if _, ok := m.findSession(sid); !ok {
		return ErrNotFound
	}
	if !m.CanAccess(token, sid) {
		return ErrInvalidPin
	}
	if !m.CanManage(token, isHost, sid) {
		return ErrForbidden
	}

	if err := m.store.Update(func(st *store.DBState) {
		nextSessions := st.Sessions[:0]
		for _, ws := range st.Sessions {
			if ws.ID != sid {
				nextSessions = append(nextSessions, ws)
			}
		}
		st.Sessions = nextSessions

		nextChats := st.ChatLog[:0]
		for _, c := range st.ChatLog {
			if store.NormalizeSessionID(c.SessionID) != sid {
				nextChats = append(nextChats, c)
			}
		}
		st.ChatLog = nextChats

		nextAI := st.AIHistory[:0]
		for _, t := range st.AIHistory {
			if store.NormalizeSessionID(t.SessionID) != sid {
				nextAI = append(nextAI, t)
			}
		}
		st.AIHistory = nextAI
	}); err != nil {
		return err
	}

	m.mu.Lock()
	delete(m.ownerTokens, sid)
	for _, rec := range m.clients {
		delete(rec.unlocked, sid)
		if rec.sessionID == sid {
			rec.sessionID = store.DefaultSessionID
		}
	}
	m.mu.Unlock()

	m.notify("sessions_updated")
	m.notify("presence_updated")
	return nil
}

// DeleteAllNonDefaultSessions removes all non-default workspace sessions and returns deleted session IDs (host-only).
func (m *Manager) DeleteAllNonDefaultSessions(isHost bool) ([]string, error) {
	if !isHost {
		return nil, ErrForbidden
	}
	var deletedIDs []string
	if err := m.store.Update(func(st *store.DBState) {
		keptSessions := make([]store.WorkspaceSession, 0, 1)
		deletedSet := make(map[string]bool)
		for _, ws := range st.Sessions {
			if ws.ID == store.DefaultSessionID {
				keptSessions = append(keptSessions, ws)
				continue
			}
			deletedIDs = append(deletedIDs, ws.ID)
			deletedSet[ws.ID] = true
		}
		st.Sessions = keptSessions

		nextChats := make([]store.ChatMessage, 0, len(st.ChatLog))
		for _, c := range st.ChatLog {
			if !deletedSet[store.NormalizeSessionID(c.SessionID)] {
				nextChats = append(nextChats, c)
			}
		}
		st.ChatLog = nextChats

		nextAI := make([]store.AITurn, 0, len(st.AIHistory))
		for _, t := range st.AIHistory {
			if !deletedSet[store.NormalizeSessionID(t.SessionID)] {
				nextAI = append(nextAI, t)
			}
		}
		st.AIHistory = nextAI
	}); err != nil {
		return nil, err
	}

	m.mu.Lock()
	for _, sid := range deletedIDs {
		delete(m.ownerTokens, sid)
	}
	for _, rec := range m.clients {
		for _, sid := range deletedIDs {
			delete(rec.unlocked, sid)
			if rec.sessionID == sid {
				rec.sessionID = store.DefaultSessionID
			}
		}
	}
	m.mu.Unlock()

	m.notify("sessions_updated")
	m.notify("presence_updated")
	return deletedIDs, nil
}

// JoinSession authenticates (if PIN-protected) and switches a client into sessionID.
func (m *Manager) JoinSession(token, sessionID, pin, userID, nickname, device string) (JoinResult, error) {
	sid := store.NormalizeSessionID(sessionID)
	ws, ok := m.findSession(sid)
	if !ok {
		return JoinResult{}, ErrNotFound
	}

	m.mu.Lock()
	rec := m.ensureClientLocked(token, userID, nickname, device)
	if ws.PinHash != "" && !rec.unlocked[sid] {
		if !verifyPin(pin, ws.PinHash) {
			m.mu.Unlock()
			return JoinResult{}, ErrInvalidPin
		}
		rec.unlocked[sid] = true
	}
	rec.sessionID = sid
	rec.lastSeen = time.Now()
	res := JoinResult{
		Token:     rec.token,
		ClientID:  rec.clientID,
		Session:   buildSessionView(ws, rec, canManageLocked(ws, rec, m.ownerTokens[sid], rec.token, false), 0, 0, 0),
		Client:    toClientView(rec),
	}
	m.mu.Unlock()

	m.notify("presence_updated")
	return res, nil
}

// RegisterWS marks a WebSocket connection as live for a client token and updates its metadata.
func (m *Manager) RegisterWS(token, userID, nickname, device, sessionID string) (resolvedToken, clientID, resolvedSessionID string) {
	sid := store.NormalizeSessionID(sessionID)
	ws, ok := m.findSession(sid)
	if !ok {
		sid = store.DefaultSessionID
		ws, _ = m.findSession(sid)
	}

	m.mu.Lock()
	rec := m.ensureClientLocked(token, userID, nickname, device)
	rec.onlineCount++
	if ws.PinHash == "" || rec.unlocked[sid] {
		rec.sessionID = sid
	} else if rec.sessionID == "" {
		rec.sessionID = store.DefaultSessionID
	}
	rec.lastSeen = time.Now()
	resolvedToken = rec.token
	clientID = rec.clientID
	resolvedSessionID = rec.sessionID
	m.mu.Unlock()

	m.notify("presence_updated")
	return resolvedToken, clientID, resolvedSessionID
}

// UpdateWS updates metadata/active session for an already-registered WS connection without bumping onlineCount.
func (m *Manager) UpdateWS(token, userID, nickname, device, sessionID string) string {
	sid := store.NormalizeSessionID(sessionID)
	ws, ok := m.findSession(sid)
	if !ok {
		sid = store.DefaultSessionID
		ws, _ = m.findSession(sid)
	}

	m.mu.Lock()
	rec := m.ensureClientLocked(token, userID, nickname, device)
	if ws.PinHash == "" || rec.unlocked[sid] {
		rec.sessionID = sid
	}
	rec.lastSeen = time.Now()
	resolved := rec.sessionID
	m.mu.Unlock()

	m.notify("presence_updated")
	return resolved
}

// UnregisterWS decrements live WS connection count for a token on disconnect.
func (m *Manager) UnregisterWS(token string) {
	if token == "" {
		return
	}
	m.mu.Lock()
	if rec, ok := m.clients[token]; ok {
		if rec.onlineCount > 0 {
			rec.onlineCount--
		}
		rec.lastSeen = time.Now()
	}
	m.mu.Unlock()

	m.notify("presence_updated")
}

// RevokeClientByID terminates a client session by its public clientID and returns its secret token.
func (m *Manager) RevokeClientByID(clientID string) (string, bool) {
	m.mu.Lock()
	tok, ok := m.byID[strings.TrimSpace(clientID)]
	if ok {
		delete(m.byID, strings.TrimSpace(clientID))
		delete(m.clients, tok)
	}
	m.mu.Unlock()

	if ok {
		m.notify("presence_updated")
	}
	return tok, ok
}
