package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"meshmind/internal/session"
	"meshmind/internal/store"
)

func TestSessionsHTTPEndpointsAndPinEnforcement(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "http_test.json"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	sessMgr := session.NewManager(st, nil)
	srv := New(Config{
		Store:    st,
		Sessions: sessMgr,
	})
	handler := srv.Handler()

	// Create PIN-protected session
	body := `{"name":"Секретная","description":"Тест","pin":"9988","createdBy":"Иван"}`
	req := httptest.NewRequest(http.MethodPost, "/api/sessions", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}

	var created struct {
		Session session.SessionView `json:"session"`
		Token   string              `json:"token"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode created: %v", err)
	}
	if !created.Session.HasPin || created.Token == "" {
		t.Fatalf("expected HasPin=true and token, got %+v", created)
	}

	// Unauthorized access to scoped chat returns 403
	reqUnauth := httptest.NewRequest(http.MethodGet, "/api/chat?sessionId="+created.Session.ID, nil)
	recUnauth := httptest.NewRecorder()
	handler.ServeHTTP(recUnauth, reqUnauth)
	if recUnauth.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without token, got %d", recUnauth.Code)
	}

	// Wrong PIN returns 403
	reqBadPin := httptest.NewRequest(http.MethodPost, "/api/sessions/"+created.Session.ID+"/join", bytes.NewBufferString(`{"pin":"0000","userId":"u2","nickname":"Петя"}`))
	reqBadPin.Header.Set("Content-Type", "application/json")
	recBadPin := httptest.NewRecorder()
	handler.ServeHTTP(recBadPin, reqBadPin)
	if recBadPin.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for wrong pin, got %d", recBadPin.Code)
	}

	// Valid PIN grants token and allows reading chat
	reqGoodPin := httptest.NewRequest(http.MethodPost, "/api/sessions/"+created.Session.ID+"/join", bytes.NewBufferString(`{"pin":"9988","userId":"u2","nickname":"Петя"}`))
	reqGoodPin.Header.Set("Content-Type", "application/json")
	recGoodPin := httptest.NewRecorder()
	handler.ServeHTTP(recGoodPin, reqGoodPin)
	if recGoodPin.Code != http.StatusOK {
		t.Fatalf("expected 200 for valid pin, got %d: %s", recGoodPin.Code, recGoodPin.Body.String())
	}
	var joined session.JoinResult
	_ = json.Unmarshal(recGoodPin.Body.Bytes(), &joined)

	reqAuth := httptest.NewRequest(http.MethodGet, "/api/chat?sessionId="+created.Session.ID, nil)
	reqAuth.Header.Set("X-Session-Token", joined.Token)
	recAuth := httptest.NewRecorder()
	handler.ServeHTTP(recAuth, reqAuth)
	if recAuth.Code != http.StatusOK {
		t.Fatalf("expected 200 with token, got %d", recAuth.Code)
	}

	// Creator can delete session
	reqDel := httptest.NewRequest(http.MethodDelete, "/api/sessions/"+created.Session.ID, nil)
	reqDel.Header.Set("X-Session-Token", created.Token)
	recDel := httptest.NewRecorder()
	handler.ServeHTTP(recDel, reqDel)
	if recDel.Code != http.StatusOK {
		t.Fatalf("expected 200 on delete, got %d: %s", recDel.Code, recDel.Body.String())
	}
}
