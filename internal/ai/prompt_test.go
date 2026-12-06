package ai

import (
	"strings"
	"testing"

	"meshmind/internal/indexer"
	"meshmind/internal/search"
	"meshmind/internal/store"
)

func TestExpandSearchQueryFollowUp(t *testing.T) {
	hist := []store.AITurn{
		{
			Question:  "Как работает E2EE шифрование в MeshMind?",
			Answer:    "Используется X25519 и AES-256-GCM.",
			Citations: []store.Citation{{DocName: "01_e2ee_protocol.md"}},
		},
	}

	expanded := ExpandSearchQuery("Расскажи подробнее про ключи там", hist)
	if !strings.Contains(expanded, "E2EE") || !strings.Contains(expanded, "01_e2ee_protocol.md") {
		t.Fatalf("expected follow-up query to inherit previous topic & doc, got %q", expanded)
	}

	fresh := ExpandSearchQuery("Как устроен алгоритм BM25 векторного индекса в документации?", hist)
	if fresh != "Как устроен алгоритм BM25 векторного индекса в документации?" {
		t.Fatalf("expected long self-contained query unchanged, got %q", fresh)
	}
}

func TestSelectContextHitsBoostsMentionedFileAndRespectsBudget(t *testing.T) {
	docs := []indexer.Document{
		{ID: "d1", Name: "01_e2ee_protocol.md", RelPath: "01_e2ee_protocol.md", Ext: ".md", Content: "# E2EE\nX25519 + AES-GCM"},
		{ID: "d2", Name: "auth.ts", RelPath: "src/auth.ts", Ext: ".ts", Content: "export function loginUser() { return true; }"},
	}
	hits := []search.SearchHit{
		{Chunk: indexer.Chunk{ID: "c1", DocID: "d1", DocName: "01_e2ee_protocol.md", RelPath: "01_e2ee_protocol.md", Text: "X25519"}, Score: 0.9},
	}

	chosen := SelectContextHits("Объясни что делает файл auth.ts", docs, hits, 4)
	if len(chosen) != 2 {
		t.Fatalf("expected 2 hits, got %d", len(chosen))
	}
	if chosen[0].Chunk.DocID != "d2" {
		t.Fatalf("expected explicitly mentioned auth.ts boosted first, got %s", chosen[0].Chunk.DocID)
	}
}

func TestBuildRAGMessagesAndCleanModelOutput(t *testing.T) {
	profEco := ResourceProfiles["eco"]
	longText := strings.Repeat("детали реализации P2P графа знаний ", 120)
	hits := []search.SearchHit{
		{Chunk: indexer.Chunk{ID: "c1", DocID: "d1", DocName: "a.md", RelPath: "a.md", StartLine: 1, EndLine: 10, Text: longText}, Score: 0.8},
		{Chunk: indexer.Chunk{ID: "c2", DocID: "d2", DocName: "b.md", RelPath: "b.md", StartLine: 1, EndLine: 10, Text: longText}, Score: 0.7},
	}

	msgs, cits := BuildRAGMessages(RAGPromptInput{
		SessionName: "Хакатон",
		Question:    "Кратко по сути?",
		Profile:     profEco,
		PromptConfig: store.AIPromptConfig{
			Preset:       "code_architect",
			CustomPrompt: "Отвечай в 3 буллита.",
		},
		AllDocs: []indexer.Document{{ID: "d1", Name: "a.md", RelPath: "a.md"}},
		Hits:    hits,
		History: []store.AITurn{
			{Question: "Предыдущий вопрос", Answer: "<think>скрыто</think>Предыдущий ответ"},
		},
	})

	if len(msgs) < 4 {
		t.Fatalf("expected system + history pair + final user, got %d messages", len(msgs))
	}
	sys := msgs[0].Content
	if !strings.Contains(sys, "ОБЯЗАТЕЛЬНЫЕ ПРАВИЛА ДЛЯ ЛЮБОЙ МОДЕЛИ") ||
		!strings.Contains(sys, "Код и архитектура") ||
		!strings.Contains(sys, "Отвечай в 3 буллита.") {
		t.Fatalf("system prompt missing rules/preset/custom instructions: %s", sys)
	}
	if strings.Contains(msgs[2].Content, "<think>") {
		t.Fatalf("expected historical <think> stripped, got %q", msgs[2].Content)
	}
	if !strings.Contains(msgs[len(msgs)-1].Content, "<workspace>") || !strings.Contains(msgs[len(msgs)-1].Content, "<sources>") {
		t.Fatalf("expected workspace & sources tags in user prompt")
	}
	if len(cits) != 1 {
		t.Fatalf("expected eco character budget to cap 2nd huge chunk, got %d citations", len(cits))
	}

	cleaned := CleanModelOutput("<think>internal reasoning</think>\nГотовый ответ [1].")
	if cleaned != "Готовый ответ [1]." {
		t.Fatalf("unexpected cleaned output: %q", cleaned)
	}
}
