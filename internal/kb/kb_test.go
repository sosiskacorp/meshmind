package kb

import (
	"path/filepath"
	"testing"
	"time"

	"meshmind/internal/indexer"
	"meshmind/internal/search"
	"meshmind/internal/store"
)

func TestKBCreateEditDeleteEdgesAndP2PSync(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()

	stA, err := store.Open(filepath.Join(dirA, "db.json"))
	if err != nil {
		t.Fatalf("open storeA: %v", err)
	}
	idxA := indexer.New(filepath.Join(dirA, "vault"), nil)
	_, _ = idxA.ScanOnce()
	mgrA := NewManager(filepath.Join(dirA, "vault"), stA, idxA)

	cat, err := mgrA.CreateCategory("Базы данных", "#38bdf8")
	if err != nil {
		t.Fatalf("CreateCategory: %v", err)
	}
	top, err := mgrA.CreateTopic("Векторные индексы", cat.ID)
	if err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}

	m1, err := mgrA.CreateMaterial(CreateMaterialReq{
		Title:      "HNSW Индексация",
		Content:    "# HNSW Индексация\nГраф поиска ближайших соседей для векторных эмбеддингов.",
		CategoryID: cat.ID,
		TopicID:    top.ID,
		Tags:       []string{"hnsw", "vector"},
		AuthorID:   "u-sanya",
		AuthorName: "Санёк",
	})
	if err != nil {
		t.Fatalf("CreateMaterial 1: %v", err)
	}

	m2, err := mgrA.CreateMaterial(CreateMaterialReq{
		Title:      "BM25 Лексический поиск",
		Content:    "# BM25 Лексический поиск\nКлассическое ранжирование по частоте терминов.",
		CategoryID: cat.ID,
		TopicID:    top.ID,
		Tags:       []string{"bm25"},
		AuthorID:   "u-semyon",
		AuthorName: "Семён",
	})
	if err != nil {
		t.Fatalf("CreateMaterial 2: %v", err)
	}

	// Edit m1 as Семён and verify original author Санёк is preserved
	time.Sleep(15 * time.Millisecond)
	edited, err := mgrA.UpdateMaterial(m1.ID, UpdateMaterialReq{
		Title:      "HNSW Индексация v2",
		Content:    "# HNSW Индексация v2\nОбновлённый материал с примером для векторных эмбеддингов.",
		CategoryID: cat.ID,
		TopicID:    top.ID,
		Tags:       []string{"hnsw", "vector", "rag"},
		EditorID:   "u-semyon",
		EditorName: "Семён",
	})
	if err != nil {
		t.Fatalf("UpdateMaterial: %v", err)
	}
	if edited.AuthorID != "u-sanya" || edited.LastEditorID != "u-semyon" {
		t.Fatalf("author/editor mismatch: %+v", edited)
	}

	// Create & update manual graph edge
	edge, err := mgrA.CreateEdge(m1.ID, m2.ID, "комбинируется через RRF", "Санёк")
	if err != nil {
		t.Fatalf("CreateEdge: %v", err)
	}
	edge, err = mgrA.UpdateEdge(edge.ID, "RRF слияние")
	if err != nil || edge.Label != "RRF слияние" {
		t.Fatalf("UpdateEdge failed: %v %+v", err, edge)
	}

	eng := search.NewEngine()
	eng.Rebuild(idxA.Snapshot())
	filtered := mgrA.FilterMaterials(FilterParams{CategoryID: cat.ID})
	fGraph := mgrA.FilterGraph(eng.Graph(), filtered)
	if len(fGraph.Nodes) != 2 || len(fGraph.Edges) == 0 {
		t.Fatalf("expected 2 nodes and >=1 edge, got nodes=%d edges=%d", len(fGraph.Nodes), len(fGraph.Edges))
	}
	foundManual := false
	for _, e := range fGraph.Edges {
		if e.Manual && e.Label == "RRF слияние" {
			foundManual = true
		}
	}
	if !foundManual {
		t.Fatalf("expected manual edge in filtered graph, got %+v", fGraph.Edges)
	}

	// P2P Sync from Node A -> Node B
	stB, err := store.Open(filepath.Join(dirB, "db.json"))
	if err != nil {
		t.Fatalf("open storeB: %v", err)
	}
	idxB := indexer.New(filepath.Join(dirB, "vault"), nil)
	_, _ = idxB.ScanOnce()
	mgrB := NewManager(filepath.Join(dirB, "vault"), stB, idxB)

	if merged, err := mgrB.MergeSyncBundle(mgrA.BuildSyncBundle("node-A")); err != nil || merged == 0 {
		t.Fatalf("MergeSyncBundle 1 failed: merged=%d err=%v", merged, err)
	}

	// Delete m2 on Node A -> P2P sync must delete m2 on Node B via tombstone!
	if err := mgrA.DeleteMaterial(m2.ID); err != nil {
		t.Fatalf("DeleteMaterial: %v", err)
	}
	if _, err := mgrB.MergeSyncBundle(mgrA.BuildSyncBundle("node-A")); err != nil {
		t.Fatalf("MergeSyncBundle 2 failed: %v", err)
	}
	afterDel := mgrB.FilterMaterials(FilterParams{})
	if len(afterDel) != 1 || afterDel[0].ID != m1.ID {
		t.Fatalf("expected tombstone sync to leave only m1 on node B, got %+v", afterDel)
	}
}
