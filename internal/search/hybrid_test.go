package search

import (
	"testing"
	"time"

	"meshmind/internal/indexer"
)

func TestHybridSearchAndKnowledgeGraph(t *testing.T) {
	docs := []indexer.Document{
		{
			ID:        "doc1",
			Name:      "e2ee_protocol.md",
			RelPath:   "e2ee_protocol.md",
			Ext:       ".md",
			Content:   "Протокол сквозного шифрования использует обмен ключами X25519 и симметричный шифр AES-256-GCM.",
			WordCount: 12,
			UpdatedAt: time.Now(),
		},
		{
			ID:        "doc2",
			Name:      "lan_mesh.md",
			RelPath:   "lan_mesh.md",
			Ext:       ".md",
			Content:   "Локальная сеть MeshMind передаёт зашифрованные пакеты через X25519 и UDP broadcast discovery.",
			WordCount: 12,
			UpdatedAt: time.Now(),
		},
		{
			ID:        "doc3",
			Name:      "cooking.md",
			RelPath:   "cooking.md",
			Ext:       ".md",
			Content:   "Рецепт борща включает свёклу, капусту, картофель и томатную пасту.",
			WordCount: 9,
			UpdatedAt: time.Now(),
		},
	}

	chunks := []indexer.Chunk{
		{ID: "c1", DocID: "doc1", DocName: docs[0].Name, RelPath: docs[0].RelPath, StartLine: 1, EndLine: 1, Text: docs[0].Content},
		{ID: "c2", DocID: "doc2", DocName: docs[1].Name, RelPath: docs[1].RelPath, StartLine: 1, EndLine: 1, Text: docs[1].Content},
		{ID: "c3", DocID: "doc3", DocName: docs[2].Name, RelPath: docs[2].RelPath, StartLine: 1, EndLine: 1, Text: docs[2].Content},
	}

	eng := NewEngine()
	eng.Rebuild(indexer.Snapshot{Docs: docs, Chunks: chunks})

	hits := eng.Search("шифрование ключами X25519 AES", 3)
	if len(hits) == 0 {
		t.Fatal("expected search hits, got 0")
	}
	if hits[0].Chunk.DocID != "doc1" {
		t.Fatalf("expected doc1 to rank first, got %s", hits[0].Chunk.DocID)
	}

	graph := eng.Graph()
	if len(graph.Nodes) != 3 {
		t.Fatalf("expected 3 graph nodes, got %d", len(graph.Nodes))
	}
	foundCryptoEdge := false
	for _, edge := range graph.Edges {
		if (edge.Source == "doc1" && edge.Target == "doc2") || (edge.Source == "doc2" && edge.Target == "doc1") {
			foundCryptoEdge = true
		}
	}
	if !foundCryptoEdge {
		t.Fatal("expected semantic edge between doc1 and doc2")
	}
}

func TestAutoLinksCodeImportsMarkdownAndSymbols(t *testing.T) {
	docs := []indexer.Document{
		{
			ID:      "auth",
			Name:    "auth.ts",
			RelPath: "src/auth/auth.ts",
			Ext:     ".ts",
			Content: "export function verifySessionToken(raw: string): boolean { return raw.length > 0; }",
		},
		{
			ID:      "app",
			Name:    "app.ts",
			RelPath: "src/app.ts",
			Ext:     ".ts",
			Content: "import { verifySessionToken } from './auth/auth';\nconst ok = verifySessionToken('abc');",
		},
		{
			ID:      "readme",
			Name:    "README.md",
			RelPath: "README.md",
			Ext:     ".md",
			Content: "# Project Overview\nEntrypoint is in [Application](src/app.ts).",
		},
	}

	eng := NewEngine()
	eng.Rebuild(indexer.Snapshot{Docs: docs})
	g := eng.Graph()

	hasPair := func(a, b string) bool {
		for _, e := range g.Edges {
			if (e.Source == a && e.Target == b) || (e.Source == b && e.Target == a) {
				return true
			}
		}
		return false
	}

	if !hasPair("app", "auth") {
		t.Fatalf("expected structural import edge between app.ts and auth.ts, got %+v", g.Edges)
	}
	if !hasPair("readme", "app") {
		t.Fatalf("expected markdown link edge between README.md and app.ts, got %+v", g.Edges)
	}
}
