package ai

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"meshmind/internal/crypto"
	"meshmind/internal/search"
)

// Citation links an AI answer back to an exact file and line range.
type Citation struct {
	DocID     string  `json:"docId"`
	DocName   string  `json:"docName"`
	RelPath   string  `json:"relPath"`
	StartLine int     `json:"startLine"`
	EndLine   int     `json:"endLine"`
	Score     float64 `json:"score"`
	Snippet   string  `json:"snippet"`
}

// AskResponse is returned by /api/ai/ask.
type AskResponse struct {
	Answer    string     `json:"answer"`
	Provider  string     `json:"provider"`
	Model     string     `json:"model"`
	Encrypted bool       `json:"encrypted"`
	Citations []Citation `json:"citations"`
}

// OllamaClient interacts with a local Ollama instance and LAN/WAN GPU peer proxies.
type OllamaClient struct {
	baseURL string
	client  *http.Client
}

func NewOllamaClient(baseURL string) *OllamaClient {
	return &OllamaClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: 90 * time.Second},
	}
}

// DetectModels probes local Ollama /api/tags and returns available model names.
func (o *OllamaClient) DetectModels() (bool, []string) {
	c := &http.Client{Timeout: 1500 * time.Millisecond}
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
		} `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return false, nil
	}

	out := make([]string, 0, len(parsed.Models))
	for _, m := range parsed.Models {
		if m.Name != "" {
			out = append(out, m.Name)
		}
	}
	return len(out) > 0, out
}

// Chat sends a single-turn grounded prompt to the local Ollama instance.
func (o *OllamaClient) Chat(model, systemPrompt, userPrompt string) (string, error) {
	payload := map[string]any{
		"model":  model,
		"stream": false,
		"messages": []map[string]string{
			{"role": "system", "content": systemPrompt},
			{"role": "user", "content": userPrompt},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}

	resp, err := o.client.Post(o.baseURL+"/api/chat", "application/json", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("ollama HTTP %d", resp.StatusCode)
	}

	var parsed struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&parsed); err != nil {
		return "", err
	}
	return strings.TrimSpace(parsed.Message.Content), nil
}

// AnswerWithRAG answers a question using hybrid search hits and either local Ollama (serialized via tracker),
// a remote LAN/WAN GPU peer (with X25519 E2EE), or extractive fallback.
func (o *OllamaClient) AnswerWithRAG(
	senderName string,
	localNodeName string,
	question string,
	model string,
	hits []search.SearchHit,
	id *crypto.Identity,
	remoteBaseURL string,
	remotePubKey string,
	tracker *InferenceTracker,
) AskResponse {
	citations := make([]Citation, 0, len(hits))
	var ctxBuilder strings.Builder
	for i, h := range hits {
		snippet := h.Chunk.Text
		if len([]rune(snippet)) > 240 {
			snippet = string([]rune(snippet)[:240]) + "..."
		}
		citations = append(citations, Citation{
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

	sysPrompt := "Ты локальный AI-ассистент базы знаний MeshMind. Отвечай чётко, технически грамотно и строго на основе переданных фрагментов документов. В ответе ссылайся на источники в формате [1], [2]. Если информации в контексте недостаточно, честно укажи это."
	userPrompt := fmt.Sprintf("Контекст из базы знаний:\n%s\nВопрос пользователя: %s", ctxBuilder.String(), question)

	// Route to remote LAN/WAN GPU peer with E2EE envelope if remoteBaseURL is specified
	if remoteBaseURL != "" && id != nil && remotePubKey != "" {
		if ans, err := o.askRemotePeerE2EE(id, senderName, remoteBaseURL, remotePubKey, model, sysPrompt, userPrompt); err == nil && ans != "" {
			return AskResponse{
				Answer:    ans,
				Provider:  "Удалённый GPU Peer (E2EE X25519)",
				Model:     model,
				Encrypted: true,
				Citations: citations,
			}
		}
	}

	// Local Ollama (serialized through InferenceTracker so teammates see who is using the GPU)
	if model != "" {
		var release func()
		if tracker != nil {
			release = tracker.Acquire(senderName, localNodeName, model)
		}
		ans, err := o.Chat(model, sysPrompt, userPrompt)
		if release != nil {
			release()
		}
		if err == nil && ans != "" {
			return AskResponse{
				Answer:    ans,
				Provider:  "Локальная Ollama",
				Model:     model,
				Encrypted: false,
				Citations: citations,
			}
		}
	}

	// Extractive offline fallback if Ollama is stopped or unavailable
	if len(citations) == 0 {
		return AskResponse{
			Answer:    "В локальной базе знаний пока нет подходящих фрагментов по этому запросу.",
			Provider:  "Локальный Hybrid Search (Fallback)",
			Model:     "BM25 + Vector",
			Citations: citations,
		}
	}

	var fb strings.Builder
	fb.WriteString("Ollama сейчас недоступна или модель не выбрана, поэтому ниже приведена точная экстрактивная выжимка по результатам гибридного поиска (BM25 + Vector RRF):\n\n")
	for i, c := range citations {
		if i >= 3 {
			break
		}
		fmt.Fprintf(&fb, "[%d] %s (стр. %d–%d): %s\n\n", i+1, c.RelPath, c.StartLine, c.EndLine, c.Snippet)
	}
	return AskResponse{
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
	SenderName   string `json:"senderName"`
	Model        string `json:"model"`
	SystemPrompt string `json:"systemPrompt"`
	UserPrompt   string `json:"userPrompt"`
}

func (o *OllamaClient) askRemotePeerE2EE(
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

	resp, err := o.client.Post(strings.TrimRight(remoteBaseURL, "/")+"/api/ai/proxy", "application/json", bytes.NewReader(envRaw))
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
