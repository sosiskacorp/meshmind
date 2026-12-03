package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"meshmind/internal/crypto"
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

// DetectModels probes local Ollama /api/tags and returns models sorted with fast text models first.
func (o *OllamaClient) DetectModels() (bool, []string) {
	c := &http.Client{Timeout: 1800 * time.Millisecond}
	resp, err := c.Get(o.baseURL + "/api/tags")
	if err != nil {
		return false, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, nil
	}

	var parsed struct {
		Models []struct {
			Name string `json:"name"`
			Size int64  `json:"size"`
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return false, nil
	}

	// Prefer lightweight fast text models first, push heavy vision (-vl) / huge models lower
	sort.SliceStable(parsed.Models, func(i, j int) bool {
		si := modelPriorityScore(parsed.Models[i].Name, parsed.Models[i].Size)
		sj := modelPriorityScore(parsed.Models[j].Name, parsed.Models[j].Size)
		return si < sj
	})

	out := make([]string, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		if m.Name != "" {
			out = append(out, m.Name)
		}
	}
	return len(out) > 0, out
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

// ChatStream sends a streaming prompt to local Ollama with bounded num_ctx (4096) for fast VRAM loading
// and calls onChunk with incremental tokens until completion or context cancellation.
func (o *OllamaClient) ChatStream(
	ctx context.Context,
	model string,
	systemPrompt string,
	userPrompt string,
	onChunk func(delta string),
) (string, error) {
	payload := map[string]any{
		"model":      model,
		"stream":     true,
		"keep_alive": "15m",
		"options": map[string]any{
			"num_ctx":     4096,
			"temperature": 0.2,
		},
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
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
			return full.String(), fmt.Errorf("ollama: %s", chunk.Error)
		}
		if chunk.Message.Content != "" {
			full.WriteString(chunk.Message.Content)
			if onChunk != nil {
				onChunk(chunk.Message.Content)
			}
		}
		if chunk.Done {
			break
		}
	}
	if err := scanner.Err(); err != nil {
		return full.String(), err
	}
	return strings.TrimSpace(full.String()), nil
}

// AnswerWithRAG answers a question using hybrid search hits and either local streaming Ollama
// (serialized + cancellable via InferenceTracker), a remote LAN/WAN GPU peer (X25519 E2EE), or honest error/fallback.
func (o *OllamaClient) AnswerWithRAG(
	parentCtx context.Context,
	requestID string,
	senderName string,
	localNodeName string,
	question string,
	model string,
	hits []search.SearchHit,
	id *crypto.Identity,
	remoteBaseURL string,
	remotePubKey string,
	tracker *InferenceTracker,
	onChunk func(delta string),
) AskResponse {
	citations := make([]store.Citation, 0, len(hits))
	var ctxBuilder strings.Builder
	for i, h := range hits {
		snippet := h.Chunk.Text
		if len([]rune(snippet)) > 240 {
			snippet = string([]rune(snippet)[:240]) + "..."
		}
		citations = append(citations, store.Citation{
			DocID:     h.Chunk.DocID,
			DocName:   h.Chunk.DocName,
			RelPath:   h.Chunk.RelPath,
			StartLine: h.Chunk.StartLine,
			EndLine:   h.Chunk.EndLine,
			Score:     h.Score,
			Snippet:   snippet,
		})
		fmt.Fprintf(&ctxBuilder, "[%d] %s (строки %d–%d):\n%s\n\n",
			i+1, h.Chunk.RelPath, h.Chunk.StartLine, h.Chunk.EndLine, h.Chunk.Text)
	}

	sysPrompt := "Ты локальный AI-ассистент базы знаний MeshMind. Отвечай чётко, технически грамотно и строго на основе переданных фрагментов документов. Ссылайся на источники в формате [1], [2]."
	userPrompt := fmt.Sprintf("Контекст:\n%s\nВопрос пользователя: %s", ctxBuilder.String(), question)

	// 1. Remote LAN/WAN GPU peer via E2EE
	if remoteBaseURL != "" && id != nil && remotePubKey != "" {
		ans, err := o.askRemotePeerE2EE(parentCtx, id, senderName, remoteBaseURL, remotePubKey, model, sysPrompt, userPrompt)
		if errors.Is(err, context.Canceled) {
			return AskResponse{
				RequestID: requestID,
				Answer:    "Запрос отменён пользователем.",
				Provider:  "Удалённый GPU Peer (E2EE X25519)",
				Model:     model,
				Encrypted: true,
				Cancelled: true,
				Citations: citations,
			}
		}
		if err == nil && ans != "" {
			return AskResponse{
				RequestID: requestID,
				Answer:    ans,
				Provider:  "Удалённый GPU Peer (E2EE X25519)",
				Model:     model,
				Encrypted: true,
				Citations: citations,
			}
		}
	}

	// 2. Local Ollama (serialized, streaming, cancellable)
	if model != "" {
		reqCtx := parentCtx
		var release func()
		if tracker != nil {
			var err error
			reqCtx, release, err = tracker.Acquire(parentCtx, requestID, senderName, localNodeName, model)
			if err != nil {
				return AskResponse{
					RequestID: requestID,
					Answer:    "Запрос отменён пользователем до начала генерации.",
					Provider:  "Локальная Ollama",
					Model:     model,
					Cancelled: true,
					Citations: citations,
				}
			}
		}

		ans, err := o.ChatStream(reqCtx, model, sysPrompt, userPrompt, onChunk)
		if release != nil {
			release()
		}

		if errors.Is(err, context.Canceled) || (reqCtx != nil && errors.Is(reqCtx.Err(), context.Canceled)) {
			partial := strings.TrimSpace(ans)
			if partial != "" {
				partial += "\n\n[Генерация остановлена пользователем]"
			} else {
				partial = "Запрос отменён пользователем."
			}
			return AskResponse{
				RequestID: requestID,
				Answer:    partial,
				Provider:  "Локальная Ollama",
				Model:     model,
				Cancelled: true,
				Citations: citations,
			}
		}

		if err == nil && ans != "" {
			return AskResponse{
				RequestID: requestID,
				Answer:    ans,
				Provider:  "Локальная Ollama",
				Model:     model,
				Citations: citations,
			}
		}

		if err != nil {
			// Return honest error + citations rather than misleadingly claiming Ollama is completely dead
			var fb strings.Builder
			fmt.Fprintf(&fb, "Ошибка Ollama (%s): %v.\n\nНиже найдены релевантные фрагменты по базе знаний:\n\n", model, err)
			for i, c := range citations {
				if i >= 3 {
					break
				}
				fmt.Fprintf(&fb, "[%d] %s (стр. %d–%d): %s\n\n", i+1, c.RelPath, c.StartLine, c.EndLine, c.Snippet)
			}
			return AskResponse{
				RequestID: requestID,
				Answer:    strings.TrimSpace(fb.String()),
				Provider:  "Локальная Ollama (Ошибка + Fallback)",
				Model:     model,
				Citations: citations,
			}
		}
	}

	// 3. Offline extractive fallback when no Ollama model is selected/installed
	if len(citations) == 0 {
		return AskResponse{
			RequestID: requestID,
			Answer:    "В локальной базе знаний пока нет подходящих фрагментов по этому запросу.",
			Provider:  "Локальный Hybrid Search (Fallback)",
			Model:     "BM25 + Vector",
			Citations: citations,
		}
	}

	var fb strings.Builder
	fb.WriteString("Локальная модель не выбрана, показана точная экстрактивная выжимка по гибридному поиску (BM25 + Vector RRF):\n\n")
	for i, c := range citations {
		if i >= 3 {
			break
		}
		fmt.Fprintf(&fb, "[%d] %s (стр. %d–%d): %s\n\n", i+1, c.RelPath, c.StartLine, c.EndLine, c.Snippet)
	}
	return AskResponse{
		RequestID: requestID,
		Answer:    strings.TrimSpace(fb.String()),
		Provider:  "Локальный Hybrid Search (Fallback)",
		Model:     "BM25 + Vector",
		Citations: citations,
	}
}

type ProxyEnvelope struct {
	SenderPubKey     string `json:"senderPubKey"`
	EncryptedPayload string `json:"encryptedPayload"`
}

type ProxyPayload struct {
	RequestID    string `json:"requestId"`
	SenderName   string `json:"senderName"`
	Model        string `json:"model"`
	SystemPrompt string `json:"systemPrompt"`
	UserPrompt   string `json:"userPrompt"`
}

func (o *OllamaClient) askRemotePeerE2EE(
	ctx context.Context,
	id *crypto.Identity,
	senderName string,
	remoteBaseURL string,
	remotePubKey string,
	model string,
	sysPrompt string,
	userPrompt string,
) (string, error) {
	innerRaw, err := json.Marshal(ProxyPayload{
		SenderName:   senderName,
		Model:        model,
		SystemPrompt: sysPrompt,
		UserPrompt:   userPrompt,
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
