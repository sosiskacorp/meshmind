package kb

import (
	"path/filepath"
	"testing"
	"time"

	"meshmind/internal/indexer"
	"meshmind/internal/search"
	"meshmind/internal/store"
)

func TestKBCreateEditMultiFilterAndP2PSync(t *testing.T) {
	dirA := t.TempDir()
	dirB := t.TempDir()

	stA, err := store.Open(filepath.Join(dirA, "db.json"))
	if err != nil {
		t.Fatalf("open storeA: %v", err)
	}
	idxA := indexer.New(filepath.Join(dirA, "vault"), nil)
	_, _ = idxA.ScanOnce()
	mgrA := NewManager(filepath.Join(dirA, "vault"), stA, idxA)

	// Create custom category and topic
	cat, err := mgrA.CreateCategory("Базы данных", "#38bdf8")
	if err != nil {
		t.Fatalf("CreateCategory: %v", err)
	}
	top, err := mgrA.CreateTopic("Векторные индексы", cat.ID)
	if err != nil {
		t.Fatalf("CreateTopic: %v", err)
	}

	// Create material as Санёк
	created, err := mgrA.CreateMaterial(CreateMaterialReq{
		Title:      "HNSW Индексация",
		Content:    "# HNSW Индексация\nГраф поиска ближайших соседей для векторных эмбеддингов.",
		CategoryID: cat.ID,
		TopicID:    top.ID,
		Tags:       []string{"hnsw", "vector"},
		AuthorID:   "u-sanya",
		AuthorName: "Санёк",
	})
	if err != nil {
		t.Fatalf("CreateMaterial: %v", err)
	}
	if created.AuthorID != "u-sanya" || created.AuthorName != "Санёк" {
		t.Fatalf("expected author Санёк, got %+v", created)
	}

	// Edit as Семён and verify original author is preserved!
	time.Sleep(15 * time.Millisecond)
	edited, err := mgrA.UpdateMaterial(created.ID, UpdateMaterialReq{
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
	if edited.AuthorID != "u-sanya" || edited.AuthorName != "Санёк" {
		t.Fatalf("original author lost on edit: %+v", edited)
	}
	if edited.LastEditorID != "u-semyon" || edited.LastEditorName != "Семён" {
		t.Fatalf("last editor mismatch: %+v", edited)
	}

	// Simultaneous multi-filter + graph filtering
	filtered := mgrA.FilterMaterials(FilterParams{
		Query:      "эмбеддингов",
		CategoryID: cat.ID,
		TopicID:    top.ID,
		AuthorID:   "u-sanya",
		Tags:       []string{"hnsw", "rag"},
	})
	if len(filtered) != 1 || filtered[0].ID != created.ID {
		t.Fatalf("expected 1 filtered match, got %d", len(filtered))
	}

	eng := search.NewEngine()
	eng.Rebuild(idxA.Snapshot())
	fGraph := FilterGraph(eng.Graph(), filtered)
	if len(fGraph.Nodes) != 1 || fGraph.Nodes[0].ID != created.ID {
		t.Fatalf("expected 1 filtered graph node, got %+v", fGraph.Nodes)
	}

	// P2P Sync from Node A -> Node B
	stB, err := store.Open(filepath.Join(dirB, "db.json"))
	if err != nil {
		t.Fatalf("open storeB: %v", err)
	}
	idxB := indexer.New(filepath.Join(dirB, "vault"), nil)
	_, _ = idxB.ScanOnce()
	mgrB := NewManager(filepath.Join(dirB, "vault"), stB, idxB)

	bundle := mgrA.BuildSyncBundle("node-A")
	merged, err := mgrB.MergeSyncBundle(bundle)
	if err != nil || merged == 0 {
		t.Fatalf("MergeSyncBundle failed: merged=%d err=%v", merged, err)
	}

	syncedList := mgrB.FilterMaterials(FilterParams{AuthorID: "u-sanya", Tags: []string{"rag"}})
	if len(syncedList) != 1 || syncedList[0].LastEditorName != "Семён" {
		t.Fatalf("expected synced material on node B with metadata intact, got %+v", syncedList)
	}
}
