package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// DefaultSessionID identifies the built-in shared team session.
const DefaultSessionID = "default"

// NormalizeSessionID returns DefaultSessionID when id is blank.
func NormalizeSessionID(id string) string {
	trimmed := strings.TrimSpace(id)
	if trimmed == "" {
		return DefaultSessionID
	}
	return trimmed
}

// WorkspaceSession represents a named collaborative room/session with optional PIN protection.
type WorkspaceSession struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description,omitempty"`
	PinHash     string    `json:"pinHash,omitempty"`
	OwnerID     string    `json:"ownerId,omitempty"`
	CreatedBy   string    `json:"createdBy"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Category groups related Knowledge Base topics.
type Category struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	CreatedAt time.Time `json:"createdAt"`
}

// Topic belongs to a Category and structures materials.
type Topic struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	CategoryID string    `json:"categoryId"`
	CreatedAt  time.Time `json:"createdAt"`
}

// MaterialMeta holds authorship, edit audit trail, categorization, session scope, and tags for a document.
type MaterialMeta struct {
	ID             string    `json:"id"`
	SessionID      string    `json:"sessionId,omitempty"`
	Title          string    `json:"title"`
	RelPath        string    `json:"relPath"`
	AuthorID       string    `json:"authorId"`
	AuthorName     string    `json:"authorName"`
	CreatedAt      time.Time `json:"createdAt"`
	LastEditorID   string    `json:"lastEditorId"`
	LastEditorName string    `json:"lastEditorName"`
	UpdatedAt      time.Time `json:"updatedAt"`
	CategoryID     string    `json:"categoryId"`
	TopicID        string    `json:"topicId"`
	Tags           []string  `json:"tags"`
}

// CustomEdge represents a user-created labeled link between two Knowledge Graph nodes.
type CustomEdge struct {
	ID        string    `json:"id"`
	Source    string    `json:"source"`
	Target    string    `json:"target"`
	Label     string    `json:"label"`
	CreatedBy string    `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ChatMessage represents a persisted P2P room message.
type ChatMessage struct {
	ID        string    `json:"id"`
	SessionID string    `json:"sessionId,omitempty"`
	Sender    string    `json:"sender"`
	SenderID  string    `json:"senderId,omitempty"`
	Text      string    `json:"text"`
	Encrypted bool      `json:"encrypted"`
	CreatedAt time.Time `json:"createdAt"`
}

// Citation links an AI answer to a document line range.
type Citation struct {
	DocID     string  `json:"docId"`
	DocName   string  `json:"docName"`
	RelPath   string  `json:"relPath"`
	StartLine int     `json:"startLine"`
	EndLine   int     `json:"endLine"`
	Score     float64 `json:"score"`
	Snippet   string  `json:"snippet"`
}

// AITurn represents a shared RAG conversation turn persisted across sessions.
type AITurn struct {
	ID        string     `json:"id"`
	SessionID string     `json:"sessionId,omitempty"`
	RequestID string     `json:"requestId"`
	AskedBy   string     `json:"askedBy"`
	AskedByID string     `json:"askedById"`
	Question  string     `json:"question"`
	Answer    string     `json:"answer"`
	Provider  string     `json:"provider"`
	Model     string     `json:"model"`
	Encrypted bool       `json:"encrypted"`
	Cancelled bool       `json:"cancelled"`
	Citations []Citation `json:"citations"`
	CreatedAt time.Time  `json:"createdAt"`
}

// AIPromptConfig stores team-wide RAG instruction preset and optional custom prompt.
type AIPromptConfig struct {
	Preset       string `json:"preset"`
	CustomPrompt string `json:"customPrompt"`
}

// DBState is the full persistent state written atomically to meshmind_db.json.
type DBState struct {
	Version          int                     `json:"version"`
	ExportedAt       time.Time               `json:"exportedAt,omitempty"`
	Sessions         []WorkspaceSession      `json:"sessions,omitempty"`
	Categories       []Category              `json:"categories"`
	Topics           []Topic                 `json:"topics"`
	Materials        map[string]MaterialMeta `json:"materials"`
	DeletedMaterials map[string]time.Time    `json:"deletedMaterials,omitempty"`
	CustomEdges      []CustomEdge            `json:"customEdges,omitempty"`
	HiddenEdges      []string                `json:"hiddenEdges,omitempty"`
	ChatLog          []ChatMessage           `json:"chatLog"`
	AIHistory        []AITurn                `json:"aiHistory"`
	AIPrompt         AIPromptConfig          `json:"aiPrompt,omitempty"`
}

// BackupDocument carries raw file contents when exporting/importing full DB backups.
type BackupDocument struct {
	RelPath string `json:"relPath"`
	Content string `json:"content"`
}

// BackupBundle is a portable snapshot of DB metadata, chats, AI history, and KB files.
type BackupBundle struct {
	DB        DBState          `json:"db"`
	Documents []BackupDocument `json:"documents"`
}

// Store handles thread-safe atomic JSON persistence for MeshMind.
type Store struct {
	path  string
	mu    sync.RWMutex
	state DBState
}

func ensureDefaultSession(st *DBState) {
	now := time.Now()
	for i := range st.Sessions {
		if st.Sessions[i].ID == DefaultSessionID {
			if strings.TrimSpace(st.Sessions[i].Name) == "" {
				st.Sessions[i].Name = "Общая сессия"
			}
			return
		}
	}
	def := WorkspaceSession{
		ID:          DefaultSessionID,
		Name:        "Общая сессия",
		Description: "Основная комната команды",
		CreatedBy:   "MeshMind",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	st.Sessions = append([]WorkspaceSession{def}, st.Sessions...)
}

func touchSessionLocked(st *DBState, sessionID string, ts time.Time) {
	sid := NormalizeSessionID(sessionID)
	for i := range st.Sessions {
		if st.Sessions[i].ID == sid {
			st.Sessions[i].UpdatedAt = ts
			return
		}
	}
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		path: path,
		state: DBState{
			Version:          5,
			Materials:        make(map[string]MaterialMeta),
			DeletedMaterials: make(map[string]time.Time),
		},
	}

	raw, err := os.ReadFile(path)
	if err == nil && len(raw) > 0 {
		var loaded DBState
		if jsonErr := json.Unmarshal(raw, &loaded); jsonErr == nil {
			if loaded.Materials == nil {
				loaded.Materials = make(map[string]MaterialMeta)
			}
			if loaded.DeletedMaterials == nil {
				loaded.DeletedMaterials = make(map[string]time.Time)
			}
			loaded.Version = 5
			s.state = loaded
		}
	}

	ensureDefaultSession(&s.state)

	if len(s.state.ChatLog) == 0 {
		s.state.ChatLog = []ChatMessage{
			{
				ID:        "boot-1",
				SessionID: DefaultSessionID,
				Sender:    "MeshMind",
				Text:      "Узел MeshMind активен. База знаний, граф связей, сессии, переписки и история ИИ сохраняются автоматически.",
				Encrypted: true,
				CreatedAt: time.Now(),
			},
		}
	}

	_ = s.saveLocked()
	return s, nil
}

func (s *Store) saveLocked() error {
	s.state.ExportedAt = time.Now()
	data, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

func (s *Store) Snapshot() DBState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.cloneLocked()
}

func (s *Store) cloneLocked() DBState {
	sessions := append([]WorkspaceSession(nil), s.state.Sessions...)
	cats := append([]Category(nil), s.state.Categories...)
	tops := append([]Topic(nil), s.state.Topics...)
	edges := append([]CustomEdge(nil), s.state.CustomEdges...)
	hidden := append([]string(nil), s.state.HiddenEdges...)
	chats := append([]ChatMessage(nil), s.state.ChatLog...)
	ais := append([]AITurn(nil), s.state.AIHistory...)
	mats := make(map[string]MaterialMeta, len(s.state.Materials))
	for k, v := range s.state.Materials {
		tagsCopy := append([]string(nil), v.Tags...)
		v.Tags = tagsCopy
		mats[k] = v
	}
	dels := make(map[string]time.Time, len(s.state.DeletedMaterials))
	for k, v := range s.state.DeletedMaterials {
		dels[k] = v
	}
	return DBState{
		Version:          s.state.Version,
		ExportedAt:       time.Now(),
		Sessions:         sessions,
		Categories:       cats,
		Topics:           tops,
		Materials:        mats,
		DeletedMaterials: dels,
		CustomEdges:      edges,
		HiddenEdges:      hidden,
		ChatLog:          chats,
		AIHistory:        ais,
		AIPrompt:         s.state.AIPrompt,
	}
}

// GetAIPromptConfig returns the saved AI instruction preset & custom instructions.
func (s *Store) GetAIPromptConfig() AIPromptConfig {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cfg := s.state.AIPrompt
	if strings.TrimSpace(cfg.Preset) == "" {
		cfg.Preset = "strict_rag"
	}
	return cfg
}

// SetAIPromptConfig persists team-wide AI instruction settings atomically.
func (s *Store) SetAIPromptConfig(cfg AIPromptConfig) error {
	if strings.TrimSpace(cfg.Preset) == "" {
		cfg.Preset = "strict_rag"
	}
	return s.Update(func(st *DBState) {
		st.AIPrompt = cfg
	})
}

func (s *Store) Update(fn func(st *DBState)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state.Materials == nil {
		s.state.Materials = make(map[string]MaterialMeta)
	}
	if s.state.DeletedMaterials == nil {
		s.state.DeletedMaterials = make(map[string]time.Time)
	}
	fn(&s.state)
	return s.saveLocked()
}

func (s *Store) AppendChat(msg ChatMessage) error {
	msg.SessionID = NormalizeSessionID(msg.SessionID)
	return s.Update(func(st *DBState) {
		st.ChatLog = append(st.ChatLog, msg)
		if len(st.ChatLog) > 1000 {
			st.ChatLog = st.ChatLog[len(st.ChatLog)-1000:]
		}
		touchSessionLocked(st, msg.SessionID, time.Now())
	})
}

func (s *Store) ChatHistory() []ChatMessage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ChatMessage, len(s.state.ChatLog))
	copy(out, s.state.ChatLog)
	return out
}

// ChatHistoryForSession returns persisted chat messages belonging to sessionID.
func (s *Store) ChatHistoryForSession(sessionID string) []ChatMessage {
	sid := NormalizeSessionID(sessionID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ChatMessage, 0)
	for _, m := range s.state.ChatLog {
		if NormalizeSessionID(m.SessionID) == sid {
			out = append(out, m)
		}
	}
	return out
}

func (s *Store) UpsertAITurn(turn AITurn) error {
	turn.SessionID = NormalizeSessionID(turn.SessionID)
	return s.Update(func(st *DBState) {
		touchSessionLocked(st, turn.SessionID, time.Now())
		for i := range st.AIHistory {
			if st.AIHistory[i].ID == turn.ID || (turn.RequestID != "" && st.AIHistory[i].RequestID == turn.RequestID) {
				st.AIHistory[i] = turn
				return
			}
		}
		st.AIHistory = append(st.AIHistory, turn)
		if len(st.AIHistory) > 500 {
			st.AIHistory = st.AIHistory[len(st.AIHistory)-500:]
		}
	})
}

func (s *Store) AIHistory() []AITurn {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]AITurn, len(s.state.AIHistory))
	copy(out, s.state.AIHistory)
	return out
}

// AIHistoryForSession returns persisted AI turns belonging to sessionID.
func (s *Store) AIHistoryForSession(sessionID string) []AITurn {
	sid := NormalizeSessionID(sessionID)
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]AITurn, 0)
	for _, t := range s.state.AIHistory {
		if NormalizeSessionID(t.SessionID) == sid {
			out = append(out, t)
		}
	}
	return out
}

// ClearChatForSession deletes all persisted chat messages for sessionID and optionally appends an audit notice.
func (s *Store) ClearChatForSession(sessionID string, notice *ChatMessage) (int, error) {
	sid := NormalizeSessionID(sessionID)
	removed := 0
	err := s.Update(func(st *DBState) {
		kept := make([]ChatMessage, 0, len(st.ChatLog))
		for _, m := range st.ChatLog {
			if NormalizeSessionID(m.SessionID) == sid {
				removed++
				continue
			}
			kept = append(kept, m)
		}
		if notice != nil {
			n := *notice
			n.SessionID = sid
			n.Text = strings.ReplaceAll(n.Text, "{count}", fmt.Sprintf("%d", removed))
			kept = append(kept, n)
			*notice = n
		}
		st.ChatLog = kept
		touchSessionLocked(st, sid, time.Now())
	})
	return removed, err
}

// ClearAIHistoryForSession deletes all persisted AI RAG turns for sessionID.
func (s *Store) ClearAIHistoryForSession(sessionID string) (int, error) {
	sid := NormalizeSessionID(sessionID)
	removed := 0
	err := s.Update(func(st *DBState) {
		kept := make([]AITurn, 0, len(st.AIHistory))
		for _, t := range st.AIHistory {
			if NormalizeSessionID(t.SessionID) == sid {
				removed++
				continue
			}
			kept = append(kept, t)
		}
		st.AIHistory = kept
		touchSessionLocked(st, sid, time.Now())
	})
	return removed, err
}

func (s *Store) ExportChatMarkdown() string {
	return s.ExportChatMarkdownForSession(DefaultSessionID)
}

// ExportChatMarkdownForSession exports chat logs for a specific session as Markdown.
func (s *Store) ExportChatMarkdownForSession(sessionID string) string {
	chats := s.ChatHistoryForSession(sessionID)
	var b strings.Builder
	fmt.Fprintf(&b, "# MeshMind — Экспорт чата сессии (%s)\n\n", NormalizeSessionID(sessionID))
	for _, m := range chats {
		fmt.Fprintf(&b, "- **[%s] %s:** %s\n", m.CreatedAt.Format("2006-01-02 15:04:05"), m.Sender, m.Text)
	}
	return b.String()
}

func (s *Store) ExportAIHistoryMarkdown() string {
	return s.ExportAIHistoryMarkdownForSession(DefaultSessionID)
}

// ExportAIHistoryMarkdownForSession exports AI RAG history for a specific session as Markdown.
func (s *Store) ExportAIHistoryMarkdownForSession(sessionID string) string {
	turns := s.AIHistoryForSession(sessionID)
	sort.SliceStable(turns, func(i, j int) bool {
		return turns[i].CreatedAt.Before(turns[j].CreatedAt)
	})
	var b strings.Builder
	fmt.Fprintf(&b, "# MeshMind — История общения с ИИ (RAG · сессия %s)\n\n", NormalizeSessionID(sessionID))
	for i, t := range turns {
		fmt.Fprintf(&b, "## %d. Вопрос от %s (%s)\n\n", i+1, t.AskedBy, t.CreatedAt.Format("2006-01-02 15:04:05"))
		fmt.Fprintf(&b, "**Вопрос:** %s\n\n", t.Question)
		fmt.Fprintf(&b, "**Модель / Провайдер:** %s (%s)\n\n", t.Model, t.Provider)
		fmt.Fprintf(&b, "**Ответ:**\n%s\n\n---\n\n", t.Answer)
	}
	return b.String()
}

func (s *Store) ReplaceAll(st DBState) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st.Materials == nil {
		st.Materials = make(map[string]MaterialMeta)
	}
	if st.DeletedMaterials == nil {
		st.DeletedMaterials = make(map[string]time.Time)
	}
	ensureDefaultSession(&st)
	st.Version = 5
	s.state = st
	return s.saveLocked()
}
