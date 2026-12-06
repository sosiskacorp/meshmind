package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"meshmind/internal/crypto"
	"meshmind/internal/indexer"
	"meshmind/internal/search"
	"meshmind/internal/store"
)

// AskResponse is returned by /api/ai/ask.
type AskResponse struct {
	RequestID string           `json:"requestId"`
	Answer    string           `json:"answer"`
	Provider  string           `json:"provider"`
	Model     string           `json:"model"`
	Encrypted bool             `json:"encrypted"`
	Cancelled bool             `json:"cancelled"`
	Citations []store.Citation `json:"citations"`
}

// OllamaClient interacts with a local Ollama instance and LAN/WAN GPU peer proxies.
type OllamaClient struct {
	baseURL string
	client  *http.Client
}

func NewOllamaClient(baseURL string) *OllamaClient {
	return &OllamaClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{},
	}
}

// DetectModelsDetailed probes /api/tags and returns sorted models with GB footprint.
func (o *OllamaClient) DetectModelsDetailed() []ModelMeta {
	c := &http.Client{Timeout: 1800 * time.Millisecond}
	resp, err := c.Get(o.baseURL + "/api/tags")
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil
	}

	var parsed struct {
		Models []struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil
	}

	sort.SliceStable(parsed.Models, func(i, j int) bool {
		return modelPriorityScore(parsed.Models[i].Name, parsed.Models[i].Size) <
			modelPriorityScore(parsed.Models[j].Name, parsed.Models[j].Size)
	})

	out := make([]ModelMeta, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		if m.Name == "" {
			continue
		}
		gb := math.Round((float64(m.Size)/(1024*1024*1024))*10) / 10
		out = append(out, ModelMeta{
			Name:      m.Name,
			SizeBytes: m.Size,
			SizeGB:    gb,
		})
	}
	return out
}

// DetectModels probes local Ollama /api/tags and returns sorted model names.
func (o *OllamaClient) DetectModels() (bool, []string) {
	metas := o.DetectModelsDetailed()
	out := make([]string, len(metas))
	for i, m := range metas {
		out[i] = m.Name
	}
	return len(out) > 0, out
}

// ListLoadedModels queries /api/ps for models currently resident in GPU VRAM.
func (o *OllamaClient) ListLoadedModels() ([]LoadedModelInfo, int64) {
	c := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := c.Get(o.baseURL + "/api/ps")
	if err != nil {
		return nil, 0
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, 0
	}

	var parsed struct {
		Models []struct {
			Name      string    `json:"name"`
			Size      int64     `json:"size"`
			SizeVRAM  int64     `json:"size_vram"`
			ExpiresAt time.Time `json:"expires_at"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return nil, 0
	}

	out := make([]LoadedModelInfo, 0, len(parsed.Models))
	var totalVRAM int64
	for _, m := range parsed.Models {
		totalVRAM += m.SizeVRAM
		out = append(out, LoadedModelInfo{
			Name:          m.Name,
			SizeBytes:     m.Size,
			SizeVRAMBytes: m.SizeVRAM,
			ExpiresAt:     m.ExpiresAt,
		})
	}
	return out, totalVRAM
}

func modelPriorityScore(name string, size int64) int64 {
	lower := strings.ToLower(name)
	score := size / (1024 * 1024)
	if strings.Contains(lower, "-vl") || strings.Contains(lower, "vision") {
		score += 10000
	}
	if strings.Contains(lower, "coder") || strings.Contains(lower, "3b") || strings.Contains(lower, "7b") {
		score -= 1000
	}
	return score
}

// RAGRequest bundles all session, retrieval, and model inputs for grounded RAG generation.
type RAGRequest struct {
	RequestID     string
	SenderName    string
	LocalNodeName string
	SessionName   string
	Question      string
	Model         string
	Profile       ResourceProfile
	PromptConfig  store.AIPromptConfig
	AllDocs       []indexer.Document
	Hits          []search.SearchHit
	History       []store.AITurn
	Identity      *crypto.Identity
	RemoteBaseURL string
	RemotePubKey  string
	Tracker       *InferenceTracker
	OnChunk       func(delta string)
}

type thinkStreamFilter struct {
	inThink bool
}

func (f *thinkStreamFilter) feed(chunk string) string {
	var out strings.Builder
	s := chunk
	for len(s) > 0 {
		if f.inThink {
			idx := strings.Index(strings.ToLower(s), "</think>")
			if idx < 0 {
				return out.String()
			}
			s = s[idx+len("</think>"):]
			f.inThink = false
			continue
		}
		idx := strings.Index(strings.ToLower(s), "<think>")
		if idx < 0 {
			out.WriteString(s)
			break
		}
		out.WriteString(s[:idx])
		s = s[idx+len("<think>"):]
		f.inThink = true
	}
	return out.String()
}

// ChatStream sends a single system+user prompt to local Ollama tuned by ResourceProfile.
func (o *OllamaClient) ChatStream(
	ctx context.Context,
	model string,
	systemPrompt string,
	userPrompt string,
	prof ResourceProfile,
	onChunk func(delta string),
) (string, error) {
	return o.ChatStreamMessages(ctx, model, []ChatMessage{
		{Role: "system", Content: systemPrompt},
		{Role: "user", Content: userPrompt},
	}, prof, onChunk)
}

// ChatStreamMessages sends a multi-turn conversation to local Ollama with deterministic RAG options.
func (o *OllamaClient) ChatStreamMessages(
	ctx context.Context,
	model string,
	messages []ChatMessage,
	prof ResourceProfile,
	onChunk func(delta string),
) (string, error) {
	if prof.NumCtx <= 0 {
		prof = ResourceProfiles["balanced"]
	}
	payload := map[string]any{
		"model":      model,
		"stream":     true,
		"think":      false,
		"keep_alive": prof.KeepAlive,
		"options": map[string]any{
			"num_ctx":        prof.NumCtx,
			"num_batch":      prof.NumBatch,
			"temperature":    0.15,
			"top_p":          0.85,
			"repeat_penalty": 1.08,
		},
		"messages": messages,
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := o.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ollama HTTP %d", resp.StatusCode)
	}

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)

	var full strings.Builder
	var filter thinkStreamFilter
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var chunk struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Done  bool   `json:"done"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal([]byte(line), &chunk); err != nil {
			continue
		}
		if chunk.Error != "" {
			return CleanModelOutput(full.String()), fmt.Errorf("ollama: %s", chunk.Error)
		}
		if chunk.Message.Content != "" {
			visible := filter.feed(chunk.Message.Content)
			if visible != "" {
				full.WriteString(visible)
				if onChunk != nil {
					onChunk(visible)
				}
			}
		}
		if chunk.Done {
			break
		}
	}
	if err := scanner.Err(); err != nil {
		return CleanModelOutput(full.String()), err
	}
	return CleanModelOutput(full.String()), nil
}

// AnswerWithRAG answers a question using hybrid search hits, session conversation history, and either
// local streaming Ollama, a remote LAN/WAN GPU peer (X25519 E2EE), or honest error/fallback.
func (o *OllamaClient) AnswerWithRAG(parentCtx context.Context, r RAGRequest) AskResponse {
	messages, citations := BuildRAGMessages(RAGPromptInput{
		SessionName:  r.SessionName,
		Question:     r.Question,
		Profile:      r.Profile,
		PromptConfig: r.PromptConfig,
		AllDocs:      r.AllDocs,
		Hits:         r.Hits,
		History:      r.History,
	})
	sysPrompt := messages[0].Content
	userPrompt := messages[len(messages)-1].Content

	// 1. Remote LAN/WAN GPU peer via E2EE
	if r.RemoteBaseURL != "" && r.Identity != nil && r.RemotePubKey != "" {
		ans, err := o.askRemotePeerE2EE(
			parentCtx, r.Identity, r.RequestID, r.SenderName,
			r.RemoteBaseURL, r.RemotePubKey, r.Model, sysPrompt, userPrompt, messages,
		)
		if errors.Is(err, context.Canceled) {
			return AskResponse{
				RequestID: r.RequestID,
				Answer:    "Запрос отменён пользователем.",
				Provider:  "Удалённый GPU Peer (E2EE X25519)",
				Model:     r.Model,
				Encrypted: true,
				Cancelled: true,
				Citations: citations,
			}
		}
		if err == nil && ans != "" {
			return AskResponse{
				RequestID: r.RequestID,
				Answer:    CleanModelOutput(ans),
				Provider:  "Удалённый GPU Peer (E2EE X25519)",
				Model:     r.Model,
				Encrypted: true,
				Citations: citations,
			}
		}
	}

	// 2. Local Ollama (serialized, streaming, resource-profiled, cancellable)
	if r.Model != "" {
		reqCtx := parentCtx
		var release func()
		if r.Tracker != nil {
			var err error
			reqCtx, release, err = r.Tracker.Acquire(parentCtx, r.RequestID, r.SenderName, r.LocalNodeName, r.Model)
			if err != nil {
				return AskResponse{
					RequestID: r.RequestID,
					Answer:    "Запрос отменён пользователем до начала генерации.",
					Provider:  "Локальная Ollama",
					Model:     r.Model,
					Cancelled: true,
					Citations: citations,
				}
			}
		}

		ans, err := o.ChatStreamMessages(reqCtx, r.Model, messages, r.Profile, r.OnChunk)
		wasCanceled := errors.Is(err, context.Canceled) || (reqCtx != nil && errors.Is(reqCtx.Err(), context.Canceled))
		if release != nil {
			release()
		}

		if wasCanceled {
			partial := strings.TrimSpace(ans)
			if partial != "" {
				partial += "\n\n[Генерация остановлена пользователем]"
			} else {
				partial = "Запрос отменён пользователем."
			}
			return AskResponse{
				RequestID: r.RequestID,
				Answer:    partial,
				Provider:  "Локальная Ollama",
				Model:     r.Model,
				Cancelled: true,
				Citations: citations,
			}
		}

		if err == nil && ans != "" {
			return AskResponse{
				RequestID: r.RequestID,
				Answer:    ans,
				Provider:  "Локальная Ollama",
				Model:     r.Model,
				Citations: citations,
			}
		}

		if err != nil {
			intro := fmt.Sprintf("Ошибка Ollama (%s): %v.\n\nНиже найдены релевантные фрагменты по базе знаний:\n\n", r.Model, err)
			return buildExtractiveFallback(r.RequestID, r.Model, "Локальная Ollama (Ошибка + Fallback)", intro, citations)
		}
	}

	// 3. Offline extractive fallback
	if len(citations) == 0 {
		return AskResponse{
			RequestID: r.RequestID,
			Answer:    "В локальной базе знаний пока нет подходящих фрагментов по этому запросу.",
			Provider:  "Локальный Hybrid Search (Fallback)",
			Model:     "BM25 + Vector",
			Citations: citations,
		}
	}

	return buildExtractiveFallback(
		r.RequestID,
		"BM25 + Vector",
		"Локальный Hybrid Search (Fallback)",
		"Локальная модель не выбрана, показана точная экстрактивная выжимка по гибридному поиску (BM25 + Vector RRF):\n\n",
		citations,
	)
}

func buildExtractiveFallback(requestID, model, provider, intro string, citations []store.Citation) AskResponse {
	var fb strings.Builder
	fb.WriteString(intro)
	for i, c := range citations {
		if i >= 3 {
			break
		}
		fmt.Fprintf(&fb, "[%d] %s (стр. %d–%d): %s\n\n", i+1, c.RelPath, c.StartLine, c.EndLine, c.Snippet)
	}
	return AskResponse{
		RequestID: requestID,
		Answer:    strings.TrimSpace(fb.String()),
		Provider:  provider,
		Model:     model,
		Citations: citations,
	}
}

type ProxyEnvelope struct {
	SenderPubKey     string `json:"senderPubKey"`
	EncryptedPayload string `json:"encryptedPayload"`
}

type ProxyPayload struct {
	RequestID    string        `json:"requestId"`
	SenderName   string        `json:"senderName"`
	Model        string        `json:"model"`
	SystemPrompt string        `json:"systemPrompt"`
	UserPrompt   string        `json:"userPrompt"`
	Messages     []ChatMessage `json:"messages,omitempty"`
}

func (o *OllamaClient) askRemotePeerE2EE(
	ctx context.Context,
	id *crypto.Identity,
	requestID string,
	senderName string,
	remoteBaseURL string,
	remotePubKey string,
	model string,
	sysPrompt string,
	userPrompt string,
	messages []ChatMessage,
) (string, error) {
	innerRaw, err := json.Marshal(ProxyPayload{
		RequestID:    requestID,
		SenderName:   senderName,
		Model:        model,
		SystemPrompt: sysPrompt,
		UserPrompt:   userPrompt,
		Messages:     messages,
	})
	if err != nil {
		return "", err
	}
	cipherB64, err := id.EncryptForPeer(remotePubKey, innerRaw)
	if err != nil {
		return "", err
	}
	envRaw, err := json.Marshal(ProxyEnvelope{
		SenderPubKey:     id.PublicB64,
		EncryptedPayload: cipherB64,
	})
	if err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(remoteBaseURL, "/")+"/api/ai/proxy", bytes.NewReader(envRaw))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := o.client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("peer HTTP %d", resp.StatusCode)
	}

	var out struct {
		EncryptedReply string `json:"encryptedReply"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return "", err
	}
	plain, err := id.DecryptFromPeer(remotePubKey, out.EncryptedReply)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}
