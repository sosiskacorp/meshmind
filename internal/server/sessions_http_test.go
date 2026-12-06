package server

import (
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"meshmind/internal/indexer"
	"meshmind/internal/kb"
	"meshmind/internal/search"
	"meshmind/internal/session"
	"meshmind/internal/store"
	filesync "meshmind/internal/sync"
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

func TestSessionFullIsolationAndAntiChaosCleanup(t *testing.T) {
	tmp := t.TempDir()
	kbDir := filepath.Join(tmp, "kb")
	vaultDir := filepath.Join(tmp, "vault")
	if err := os.MkdirAll(kbDir, 0o755); err != nil {
		t.Fatalf("mkdir kb: %v", err)
	}
	if err := os.WriteFile(filepath.Join(kbDir, "default_note.md"), []byte("# Default Note\nБазовый документ общей сессии."), 0o644); err != nil {
		t.Fatalf("write seed: %v", err)
	}

	st, err := store.Open(filepath.Join(tmp, "db.json"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	eng := search.NewEngine()
	idx := indexer.New(kbDir, func(snap indexer.Snapshot) { eng.Rebuild(snap) })
	_, _ = idx.ScanOnce()
	kbMgr := kb.NewManager(kbDir, st, idx)
	vault, err := filesync.NewFileVault(vaultDir)
	if err != nil {
		t.Fatalf("vault: %v", err)
	}
	sessMgr := session.NewManager(st, nil)

	srv := New(Config{
		VaultDir: kbDir,
		Store:    st,
		Sessions: sessMgr,
		KB:       kbMgr,
		Indexer:  idx,
		Search:   eng,
		Vault:    vault,
	})
	handler := srv.Handler()

	// Create session A from remote peer Bob
	reqCreateA := httptest.NewRequest(http.MethodPost, "/api/sessions", bytes.NewBufferString(`{"name":"Комната А","createdBy":"Боб","ownerId":"u-bob"}`))
	reqCreateA.RemoteAddr = "192.168.1.42:55112"
	reqCreateA.Header.Set("Content-Type", "application/json")
	recCreateA := httptest.NewRecorder()
	handler.ServeHTTP(recCreateA, reqCreateA)
	if recCreateA.Code != http.StatusCreated {
		t.Fatalf("create A: %d %s", recCreateA.Code, recCreateA.Body.String())
	}
	var resA struct {
		Session session.SessionView `json:"session"`
		Token   string              `json:"token"`
	}
	_ = json.Unmarshal(recCreateA.Body.Bytes(), &resA)

	// New session A MUST start 100% empty (no materials, no graph nodes, no search hits, no files)
	checkEmpty := func(url, tok, desc string) {
		r := httptest.NewRequest(http.MethodGet, url, nil)
		r.Header.Set("X-Session-Token", tok)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusOK {
			t.Fatalf("%s status %d: %s", desc, w.Code, w.Body.String())
		}
		var arr []any
		if err := json.Unmarshal(w.Body.Bytes(), &arr); err == nil && len(arr) != 0 {
			t.Fatalf("%s expected empty array, got %d items: %s", desc, len(arr), w.Body.String())
		}
	}
	checkEmpty("/api/kb/materials?sessionId="+resA.Session.ID, resA.Token, "materials in new session A")
	checkEmpty("/api/files?sessionId="+resA.Session.ID, resA.Token, "files in new session A")
	checkEmpty("/api/search?q=Default&sessionId="+resA.Session.ID, resA.Token, "search in new session A")

	reqGraph := httptest.NewRequest(http.MethodGet, "/api/graph?sessionId="+resA.Session.ID, nil)
	recGraph := httptest.NewRecorder()
	handler.ServeHTTP(recGraph, reqGraph)
	var gr search.GraphData
	_ = json.Unmarshal(recGraph.Body.Bytes(), &gr)
	if len(gr.Nodes) != 0 {
		t.Fatalf("expected 0 graph nodes in new session A, got %d", len(gr.Nodes))
	}

	// Add a material and upload a file inside Session A
	matReq := httptest.NewRequest(http.MethodPost, "/api/kb/materials", bytes.NewBufferString(`{"sessionId":"`+resA.Session.ID+`","title":"OnlyInA","content":"# OnlyInA\nСекрет А","authorId":"u-bob","authorName":"Боб"}`))
	matReq.Header.Set("Content-Type", "application/json")
	matRec := httptest.NewRecorder()
	handler.ServeHTTP(matRec, matReq)
	if matRec.Code != http.StatusOK {
		t.Fatalf("create material in A: %d %s", matRec.Code, matRec.Body.String())
	}

	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	_ = mw.WriteField("sessionId", resA.Session.ID)
	_ = mw.WriteField("uploader", "Боб")
	fw, _ := mw.CreateFormFile("file", "reportA.txt")
	_, _ = fw.Write([]byte("session A payload"))
	_ = mw.Close()
	upReq := httptest.NewRequest(http.MethodPost, "/api/files/upload", &buf)
	upReq.Header.Set("Content-Type", mw.FormDataContentType())
	upRec := httptest.NewRecorder()
	handler.ServeHTTP(upRec, upReq)
	if upRec.Code != http.StatusOK {
		t.Fatalf("upload file in A: %d %s", upRec.Code, upRec.Body.String())
	}

	// Default session must remain unaffected by Session A's material and file!
	checkEmpty("/api/files?sessionId=default", "", "files in default session")
	defSearchReq := httptest.NewRequest(http.MethodGet, "/api/search?q=OnlyInA&sessionId=default", nil)
	defSearchRec := httptest.NewRecorder()
	handler.ServeHTTP(defSearchRec, defSearchReq)
	var defHits []search.SearchHit
	_ = json.Unmarshal(defSearchRec.Body.Bytes(), &defHits)
	if len(defHits) != 0 {
		t.Fatalf("default session search must not see Session A documents, got %+v", defHits)
	}

	// Seed chat & AI turn in A
	_ = st.AppendChat(store.ChatMessage{ID: "c1", SessionID: resA.Session.ID, Sender: "Боб", Text: "Привет", CreatedAt: time.Now()})
	_ = st.UpsertAITurn(store.AITurn{ID: "a1", SessionID: resA.Session.ID, Question: "Q", Answer: "A", CreatedAt: time.Now()})

	// Anti-chaos: random remote guest Alice (192.168.1.99) gets 403 Forbidden on bulk wipes and global delete
	_, strangerJoin := func() (session.JoinResult, string) {
		jr := httptest.NewRequest(http.MethodPost, "/api/sessions/"+resA.Session.ID+"/join", bytes.NewBufferString(`{"userId":"u-alice","nickname":"Алиса"}`))
		jr.RemoteAddr = "192.168.1.99:44110"
		jr.Header.Set("Content-Type", "application/json")
		jw := httptest.NewRecorder()
		handler.ServeHTTP(jw, jr)
		var out session.JoinResult
		_ = json.Unmarshal(jw.Body.Bytes(), &out)
		return out, out.Token
	}()

	for _, ep := range []string{
		"/api/chat?sessionId=" + resA.Session.ID,
		"/api/ai/history?sessionId=" + resA.Session.ID,
		"/api/files?sessionId=" + resA.Session.ID,
		"/api/kb/materials?sessionId=" + resA.Session.ID,
		"/api/sessions",
	} {
		r := httptest.NewRequest(http.MethodDelete, ep, nil)
		r.RemoteAddr = "192.168.1.99:44110"
		r.Header.Set("X-Session-Token", strangerJoin)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("stranger DELETE %s expected 403, got %d (%s)", ep, w.Code, w.Body.String())
		}
	}

	// Cloudflare-proxied request pretending localhost RemoteAddr must still be rejected as non-host
	rProxy := httptest.NewRequest(http.MethodDelete, "/api/sessions", nil)
	rProxy.RemoteAddr = "127.0.0.1:50000"
	rProxy.Header.Set("CF-Connecting-IP", "203.0.113.5")
	wProxy := httptest.NewRecorder()
	handler.ServeHTTP(wProxy, rProxy)
	if wProxy.Code != http.StatusForbidden {
		t.Fatalf("proxied tunnel DELETE /api/sessions expected 403, got %d", wProxy.Code)
	}

	// Owner Bob can clear chat & AI history in Session A
	rClearChat := httptest.NewRequest(http.MethodDelete, "/api/chat?sessionId="+resA.Session.ID, nil)
	rClearChat.RemoteAddr = "192.168.1.42:55112"
	rClearChat.Header.Set("X-Session-Token", resA.Token)
	rClearChat.Header.Set("X-User-Name", "Боб")
	wClearChat := httptest.NewRecorder()
	handler.ServeHTTP(wClearChat, rClearChat)
	if wClearChat.Code != http.StatusOK {
		t.Fatalf("owner clear chat expected 200, got %d: %s", wClearChat.Code, wClearChat.Body.String())
	}

	// Host (localhost, no proxy headers) deletes all non-default sessions and clears A's files/materials
	rDelAll := httptest.NewRequest(http.MethodDelete, "/api/sessions", nil)
	rDelAll.RemoteAddr = "127.0.0.1:51234"
	wDelAll := httptest.NewRecorder()
	handler.ServeHTTP(wDelAll, rDelAll)
	if wDelAll.Code != http.StatusOK {
		t.Fatalf("host DELETE /api/sessions expected 200, got %d: %s", wDelAll.Code, wDelAll.Body.String())
	}
	if len(sessMgr.ListSessions("")) != 1 {
		t.Fatalf("expected only default session remaining, got %d", len(sessMgr.ListSessions("")))
	}
	if len(kbMgr.FilterMaterials(kb.FilterParams{SessionID: "default"})) != 1 {
		t.Fatalf("default session seed material must survive DeleteAllNonDefaultSessions")
	}
}
