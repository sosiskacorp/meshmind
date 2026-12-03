package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ResourceProfile controls Ollama VRAM footprint & context window.
type ResourceProfile struct {
	ID         string `json:"id"`
	Label      string `json:"label"`
	NumCtx     int    `json:"numCtx"`
	NumBatch   int    `json:"numBatch"`
	KeepAlive  string `json:"keepAlive"`
	AutoUnload bool   `json:"autoUnload"`
}

var ResourceProfiles = map[string]ResourceProfile{
	"eco": {
		ID:         "eco",
		Label:      "Эконом (4–8 ГБ VRAM)",
		NumCtx:     2048,
		NumBatch:   256,
		KeepAlive:  "2m",
		AutoUnload: true,
	},
	"balanced": {
		ID:         "balanced",
		Label:      "Баланс (8–12 ГБ VRAM)",
		NumCtx:     4096,
		NumBatch:   512,
		KeepAlive:  "5m",
		AutoUnload: true,
	},
	"max": {
		ID:         "max",
		Label:      "Максимум (16+ ГБ VRAM)",
		NumCtx:     8192,
		NumBatch:   512,
		KeepAlive:  "15m",
		AutoUnload: false,
	},
}

// ModelMeta describes an available local Ollama model and its footprint.
type ModelMeta struct {
	Name      string  `json:"name"`
	SizeBytes int64   `json:"sizeBytes"`
	SizeGB    float64 `json:"sizeGb"`
	Loaded    bool    `json:"loaded"`
}

// LoadedModelInfo reflects a model currently resident in Ollama GPU/CPU memory (/api/ps).
type LoadedModelInfo struct {
	Name          string    `json:"name"`
	SizeBytes     int64     `json:"sizeBytes"`
	SizeVRAMBytes int64     `json:"sizeVramBytes"`
	ExpiresAt     time.Time `json:"expiresAt"`
}

// RuntimeState is the global room-wide AI compute & VRAM state broadcast to all peers.
type RuntimeState struct {
	ActivePeerID    string            `json:"activePeerId"`
	ActiveModel     string            `json:"activeModel"`
	Profile         string            `json:"profile"`
	Switching       bool              `json:"switching"`
	SwitchMessage   string            `json:"switchMessage,omitempty"`
	SwitchedBy      string            `json:"switchedBy,omitempty"`
	LoadedModels    []LoadedModelInfo `json:"loadedModels"`
	TotalVRAMBytes  int64             `json:"totalVramBytes"`
	AvailableModels []ModelMeta       `json:"availableModels"`
}

// ResourceManager coordinates seamless model switching, auto-unloading VRAM, and room-wide active model state.
type ResourceManager struct {
	mu          sync.RWMutex
	ollama      *OllamaClient
	tracker     *InferenceTracker
	activePeer  string
	activeModel string
	profile     string
	switching   bool
	switchMsg   string
	switchedBy  string
	onChange    func(RuntimeState)
}

func NewResourceManager(ollama *OllamaClient, tracker *InferenceTracker, onChange func(RuntimeState)) *ResourceManager {
	_, models := ollama.DetectModels()
	defaultModel := ""
	if len(models) > 0 {
		defaultModel = models[0]
	}
	return &ResourceManager{
		ollama:      ollama,
		tracker:     tracker,
		activePeer:  "local",
		activeModel: defaultModel,
		profile:     "balanced",
		onChange:    onChange,
	}
}

func (rm *ResourceManager) GetProfile() ResourceProfile {
	rm.mu.RLock()
	pID := rm.profile
	rm.mu.RUnlock()
	if prof, ok := ResourceProfiles[pID]; ok {
		return prof
	}
	return ResourceProfiles["balanced"]
}

func (rm *ResourceManager) ActiveSelection() (peerID, model string, prof ResourceProfile) {
	rm.mu.RLock()
	peerID = rm.activePeer
	model = rm.activeModel
	pID := rm.profile
	rm.mu.RUnlock()
	prof, ok := ResourceProfiles[pID]
	if !ok {
		prof = ResourceProfiles["balanced"]
	}
	return peerID, model, prof
}

// Runtime probes Ollama /api/tags and /api/ps to return live VRAM & active model state.
func (rm *ResourceManager) Runtime() RuntimeState {
	metas := rm.ollama.DetectModelsDetailed()
	loaded, totalVRAM := rm.ollama.ListLoadedModels()

	loadedMap := make(map[string]bool, len(loaded))
	for _, l := range loaded {
		loadedMap[l.Name] = true
	}
	for i := range metas {
		metas[i].Loaded = loadedMap[metas[i].Name]
	}

	rm.mu.RLock()
	defer rm.mu.RUnlock()
	activeModel := rm.activeModel
	if activeModel == "" && len(metas) > 0 && rm.activePeer == "local" {
		activeModel = metas[0].Name
	}
	return RuntimeState{
		ActivePeerID:    rm.activePeer,
		ActiveModel:     activeModel,
		Profile:         rm.profile,
		Switching:       rm.switching,
		SwitchMessage:   rm.switchMsg,
		SwitchedBy:      rm.switchedBy,
		LoadedModels:    loaded,
		TotalVRAMBytes:  totalVRAM,
		AvailableModels: metas,
	}
}

// UnloadModel instructs Ollama to immediately release a model from VRAM (keep_alive: 0).
func (rm *ResourceManager) UnloadModel(ctx context.Context, model string) error {
	if strings.TrimSpace(model) == "" {
		return nil
	}
	payload := map[string]any{
		"model":      model,
		"keep_alive": 0,
		"messages":   []any{},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, rm.ollama.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	c := &http.Client{Timeout: 8 * time.Second}
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	_ = resp.Body.Close()
	return nil
}

// UnloadAll frees all currently loaded models from GPU VRAM.
func (rm *ResourceManager) UnloadAll(ctx context.Context) RuntimeState {
	loaded, _ := rm.ollama.ListLoadedModels()
	for _, l := range loaded {
		_ = rm.UnloadModel(ctx, l.Name)
	}
	st := rm.Runtime()
	rm.emit(st)
	return st
}

// SwitchModel seamlessly transitions the entire room to a target model, peer, and resource profile,
// automatically unloading other models from VRAM to avoid OOM/CPU-spillover.
func (rm *ResourceManager) SwitchModel(ctx context.Context, peerID, model, profileID, switchedBy string) RuntimeState {
	if peerID == "" {
		peerID = "local"
	}
	if _, ok := ResourceProfiles[profileID]; !ok {
		profileID = rm.GetProfile().ID
	}
	if switchedBy == "" {
		switchedBy = "Участник"
	}

	rm.mu.Lock()
	prevPeer := rm.activePeer
	prevModel := rm.activeModel
	rm.activePeer = peerID
	if model != "" {
		rm.activeModel = model
	}
	rm.profile = profileID
	modelChanged := (model != "" && (model != prevModel || peerID != prevPeer))
	rm.switching = modelChanged
	if modelChanged {
		rm.switchMsg = fmt.Sprintf("%s переключает модель на %s (%s)...", switchedBy, model, profileID)
	} else {
		rm.switchMsg = ""
	}
	rm.switchedBy = switchedBy
	rm.mu.Unlock()
	if modelChanged {
		rm.emit(rm.Runtime())
	}

	prof := ResourceProfiles[profileID]

	// If AutoUnload enabled on local GPU, unload any other loaded models from VRAM
	if peerID == "local" && prof.AutoUnload {
		loaded, _ := rm.ollama.ListLoadedModels()
		for _, l := range loaded {
			if l.Name != model {
				_ = rm.UnloadModel(ctx, l.Name)
			}
		}
	}

	// Pre-warm newly selected local model with selected num_ctx & keep_alive
	if peerID == "local" && modelChanged {
		warmCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		payload := map[string]any{
			"model":      model,
			"keep_alive": prof.KeepAlive,
			"options": map[string]any{
				"num_ctx":   prof.NumCtx,
				"num_batch": prof.NumBatch,
			},
		}
		if raw, err := json.Marshal(payload); err == nil {
			if req, err := http.NewRequestWithContext(warmCtx, http.MethodPost, rm.ollama.baseURL+"/api/chat", bytes.NewReader(raw)); err == nil {
				req.Header.Set("Content-Type", "application/json")
				if resp, err := (&http.Client{Timeout: 20 * time.Second}).Do(req); err == nil {
					_ = resp.Body.Close()
				}
			}
		}
		cancel()
	}

	rm.mu.Lock()
	rm.switching = false
	rm.switchMsg = ""
	rm.mu.Unlock()

	st := rm.Runtime()
	rm.emit(st)
	return st
}

func (rm *ResourceManager) emit(st RuntimeState) {
	if rm.onChange != nil {
		rm.onChange(st)
	}
}
