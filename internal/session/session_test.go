package session

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"meshmind/internal/store"
)

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "test_db.json"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	return st
}

func TestDefaultSessionAndProtectedDelete(t *testing.T) {
	st := openTestStore(t)
	mgr := NewManager(st, nil)

	sessions := mgr.ListSessions("")
	if len(sessions) == 0 || sessions[0].ID != store.DefaultSessionID {
		t.Fatalf("expected default session, got %+v", sessions)
	}
	if err := mgr.DeleteSession("", store.DefaultSessionID); !errors.Is(err, ErrProtectedDefault) {
		t.Fatalf("expected ErrProtectedDefault, got %v", err)
	}
}

func TestPinProtectedSessionAndChatIsolation(t *testing.T) {
	st := openTestStore(t)
	mgr := NewManager(st, nil)

	created, creatorTok, err := mgr.CreateSession("", "Лаба №4", "Секретный разбор", "4242", "Артём")
	if err != nil {
		t.Fatalf("create session: %v", err)
	}
	if !created.HasPin || !created.Unlocked {
		t.Fatalf("creator should have unlocked PIN session: %+v", created)
	}

	// Stranger cannot access without PIN.
	if mgr.CanAccess("stranger-tok", created.ID) {
		t.Fatalf("stranger must not access locked session")
	}
	if _, err := mgr.JoinSession("", created.ID, "0000", "u2", "Боб", "Mobile"); !errors.Is(err, ErrInvalidPin) {
		t.Fatalf("expected ErrInvalidPin, got %v", err)
	}

	joined, err := mgr.JoinSession("", created.ID, "4242", "u2", "Боб", "Mobile")
	if err != nil {
		t.Fatalf("join with valid PIN failed: %v", err)
	}
	if !mgr.CanAccess(joined.Token, created.ID) {
		t.Fatalf("joined token must have access")
	}
	if !mgr.CanAccess(creatorTok, created.ID) {
		t.Fatalf("creator token must retain access")
	}

	// Verify chat & AI isolation per session.
	_ = st.AppendChat(store.ChatMessage{
		ID:        "m-def",
		SessionID: store.DefaultSessionID,
		Sender:    "Артём",
		Text:      "Сообщение в общей",
		CreatedAt: time.Now(),
	})
	_ = st.AppendChat(store.ChatMessage{
		ID:        "m-lab",
		SessionID: created.ID,
		Sender:    "Боб",
		Text:      "Сообщение в лабе",
		CreatedAt: time.Now(),
	})
	_ = st.UpsertAITurn(store.AITurn{
		ID:        "t-lab",
		SessionID: created.ID,
		RequestID: "req-1",
		AskedBy:   "Боб",
		Question:  "Как работает E2EE?",
		Answer:    "X25519 + AES-GCM",
		CreatedAt: time.Now(),
	})

	labChats := st.ChatHistoryForSession(created.ID)
	if len(labChats) != 1 || labChats[0].Text != "Сообщение в лабе" {
		t.Fatalf("unexpected lab chats: %+v", labChats)
	}
	if len(st.AIHistoryForSession(store.DefaultSessionID)) != 0 || len(st.AIHistoryForSession(created.ID)) != 1 {
		t.Fatalf("expected AI history scoped by session")
	}

	// Delete session cleans up its chats & AI turns and moves clients to default.
	if err := mgr.DeleteSession(creatorTok, created.ID); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	if len(st.ChatHistoryForSession(created.ID)) != 0 || len(st.AIHistoryForSession(created.ID)) != 0 {
		t.Fatalf("expected session messages removed after deletion")
	}
	clients := mgr.ListClients()
	for _, c := range clients {
		if c.SessionID != store.DefaultSessionID {
			t.Fatalf("expected client fallback to default session, got %s", c.SessionID)
		}
	}
}

func TestWSPresenceAndRevokeClient(t *testing.T) {
	st := openTestStore(t)
	mgr := NewManager(st, nil)

	tok, cid, sid := mgr.RegisterWS("", "u1", "Алиса", "Mobile", store.DefaultSessionID)
	if sid != store.DefaultSessionID || tok == "" || cid == "" {
		t.Fatalf("unexpected register result: tok=%q cid=%q sid=%q", tok, cid, sid)
	}
	if mgr.OnlineCount() != 1 {
		t.Fatalf("expected online count 1, got %d", mgr.OnlineCount())
	}

	revokedTok, ok := mgr.RevokeClientByID(cid)
	if !ok || revokedTok != tok {
		t.Fatalf("expected client revoked, got ok=%v tok=%q", ok, revokedTok)
	}
	if mgr.OnlineCount() != 0 {
		t.Fatalf("expected online count 0 after revoke, got %d", mgr.OnlineCount())
	}
}
