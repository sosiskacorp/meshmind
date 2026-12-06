package sync

import (
	"os"
	"strings"
	"testing"
)

func TestFileVaultSaveListAndDelete(t *testing.T) {
	v, err := NewFileVault(t.TempDir())
	if err != nil {
		t.Fatalf("NewFileVault: %v", err)
	}

	vf, err := v.Save("notes.txt", "Артём", strings.NewReader("hello vault"))
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	if len(v.List()) != 1 {
		t.Fatalf("expected 1 file in vault, got %d", len(v.List()))
	}

	_, diskPath, ok := v.ResolvePath(vf.ID)
	if !ok {
		t.Fatalf("expected ResolvePath ok=true")
	}

	deleted, found, err := v.Delete(vf.ID)
	if err != nil || !found || deleted.Name != "notes.txt" {
		t.Fatalf("Delete failed: deleted=%+v found=%v err=%v", deleted, found, err)
	}
	if len(v.List()) != 0 {
		t.Fatalf("expected 0 files after delete, got %d", len(v.List()))
	}
	if _, statErr := os.Stat(diskPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected disk file removed, got %v", statErr)
	}

	// Second delete should report not found
	_, foundAgain, err := v.Delete(vf.ID)
	if err != nil || foundAgain {
		t.Fatalf("expected found=false on missing file, got found=%v err=%v", foundAgain, err)
	}
}
