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

// MaterialMeta holds authorship, edit audit trail, categorization, and tags for a document.
type MaterialMeta struct {
	ID             string    `json:"id"`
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

// DBState is the full persistent state written atomically to meshmind_db.json.
type DBState struct {
	Version          int                     `json:"version"`
	ExportedAt       time.Time               `json:"exportedAt,omitempty"`
	Categories       []Category              `json:"categories"`
	Topics           []Topic                 `json:"topics"`
	Materials        map[string]MaterialMeta `json:"materials"`
	DeletedMaterials map[string]time.Time    `json:"deletedMaterials,omitempty"`
	CustomEdges      []CustomEdge            `json:"customEdges,omitempty"`
	HiddenEdges      []string                `json:"hiddenEdges,omitempty"`
	ChatLog          []ChatMessage           `json:"chatLog"`
	AIHistory        []AITurn                `json:"aiHistory"`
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

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	s := &Store{
		path: path,
		state: DBState{
			Version:          4,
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
			loaded.Version = 4
			s.state = loaded
		}
	}

	if len(s.state.ChatLog) == 0 {
		s.state.ChatLog = []ChatMessage{
			{
				ID:        "boot-1",
				Sender:    "MeshMind",
				Text:      "Узел MeshMind активен. База знаний, граф связей, переписки и история ИИ сохраняются автоматически.",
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
		Categories:       cats,
		Topics:           tops,
		Materials:        mats,
		DeletedMaterials: dels,
		CustomEdges:      edges,
		HiddenEdges:      hidden,
		ChatLog:          chats,
		AIHistory:        ais,
	}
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
	return s.Update(func(st *DBState) {
		st.ChatLog = append(st.ChatLog, msg)
		if len(st.ChatLog) > 500 {
			st.ChatLog = st.ChatLog[len(st.ChatLog)-500:]
		}
	})
}

func (s *Store) ChatHistory() []ChatMessage {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ChatMessage, len(s.state.ChatLog))
	copy(out, s.state.ChatLog)
	return out
}

func (s *Store) UpsertAITurn(turn AITurn) error {
	return s.Update(func(st *DBState) {
		for i := range st.AIHistory {
			if st.AIHistory[i].ID == turn.ID || (turn.RequestID != "" && st.AIHistory[i].RequestID == turn.RequestID) {
				st.AIHistory[i] = turn
				return
			}
		}
		st.AIHistory = append(st.AIHistory, turn)
		if len(st.AIHistory) > 300 {
			st.AIHistory = st.AIHistory[len(st.AIHistory)-300:]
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

func (s *Store) ExportChatMarkdown() string {
	chats := s.ChatHistory()
	var b strings.Builder
	b.WriteString("# MeshMind — Экспорт чата комнаты\n\n")
	for _, m := range chats {
		fmt.Fprintf(&b, "- **[%s] %s:** %s\n", m.CreatedAt.Format("2006-01-02 15:04:05"), m.Sender, m.Text)
	}
	return b.String()
}

func (s *Store) ExportAIHistoryMarkdown() string {
	turns := s.AIHistory()
	sort.SliceStable(turns, func(i, j int) bool {
		return turns[i].CreatedAt.Before(turns[j].CreatedAt)
	})
	var b strings.Builder
	b.WriteString("# MeshMind — История общения с ИИ (RAG)\n\n")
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
	st.Version = 4
	s.state = st
	return s.saveLocked()
}
