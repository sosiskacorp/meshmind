package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestResourceManagerAutoUnloadAndSeamlessSwitch(t *testing.T) {
	var mu sync.Mutex
	var unloaded []string
	loadedModel := "qwen3.5:9b"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"models": []map[string]any{
					{"name": "qwen2.5-coder:7b", "size": int64(4_700_000_000)},
					{"name": "qwen3.5:9b", "size": int64(6_600_000_000)},
				},
			})
		case "/api/ps":
			mu.Lock()
			cur := loadedModel
			mu.Unlock()
			var list []map[string]any
			if cur != "" {
				list = append(list, map[string]any{
					"name":       cur,
					"size":       int64(6_600_000_000),
					"size_vram":  int64(6_000_000_000),
					"expires_at": "2026-12-03T23:00:00Z",
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"models": list})
		case "/api/chat":
			var body struct {
				Model     string `json:"model"`
				KeepAlive any    `json:"keep_alive"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			if ka, ok := body.KeepAlive.(float64); ok && ka == 0 {
				unloaded = append(unloaded, body.Model)
				if loadedModel == body.Model {
					loadedModel = ""
				}
			} else if body.Model != "" {
				loadedModel = body.Model
			}
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"done": true})
		}
	}))
	defer srv.Close()

	client := NewOllamaClient(srv.URL)
	tracker := NewInferenceTracker(nil)
	rm := NewResourceManager(client, tracker, nil)

	st := rm.SwitchModel(context.Background(), "local", "qwen2.5-coder:7b", "eco", "Санёк")
	if st.ActiveModel != "qwen2.5-coder:7b" || st.Profile != "eco" {
		t.Fatalf("expected switched model qwen2.5-coder:7b (eco), got %+v", st)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(unloaded) != 1 || unloaded[0] != "qwen3.5:9b" {
		t.Fatalf("expected qwen3.5:9b to be unloaded before switch, got %v", unloaded)
	}

	// Now test UnloadAll
	mu.Unlock()
	afterUnload := rm.UnloadAll(context.Background())
	mu.Lock()
	if afterUnload.TotalVRAMBytes != 0 || len(afterUnload.LoadedModels) != 0 {
		t.Fatalf("expected 0 VRAM after UnloadAll, got %+v", afterUnload)
	}
}
