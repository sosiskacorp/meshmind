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

func TestFileVaultSessionIsolationAndClear(t *testing.T) {
	dir := t.TempDir()
	v, err := NewFileVault(dir)
	if err != nil {
		t.Fatalf("NewFileVault: %v", err)
	}

	defFile, err := v.SaveInSession("default", "shared.txt", "Артём", strings.NewReader("same bytes"))
	if err != nil {
		t.Fatalf("SaveInSession default: %v", err)
	}
	s1File, err := v.SaveInSession("sess-1111", "shared.txt", "Алиса", strings.NewReader("same bytes"))
	if err != nil {
		t.Fatalf("SaveInSession sess-1111: %v", err)
	}
	if defFile.ID == s1File.ID {
		t.Fatalf("expected distinct vault file IDs across sessions, got %q", defFile.ID)
	}
	if len(v.ListBySession("default")) != 1 {
		t.Fatalf("expected 1 file in default, got %d", len(v.ListBySession("default")))
	}
	if len(v.ListBySession("sess-1111")) != 1 {
		t.Fatalf("expected 1 file in sess-1111, got %d", len(v.ListBySession("sess-1111")))
	}
	if len(v.ListBySession("sess-empty")) != 0 {
		t.Fatalf("expected 0 files in empty session, got %d", len(v.ListBySession("sess-empty")))
	}

	// Reload from disk and verify session association persists
	vReload, err := NewFileVault(dir)
	if err != nil {
		t.Fatalf("reload FileVault: %v", err)
	}
	if len(vReload.ListBySession("default")) != 1 || len(vReload.ListBySession("sess-1111")) != 1 {
		t.Fatalf("expected session isolation to persist across reload")
	}

	cleared, err := vReload.ClearSession("sess-1111")
	if err != nil || cleared != 1 {
		t.Fatalf("ClearSession expected cleared=1 err=nil, got cleared=%d err=%v", cleared, err)
	}
	if len(vReload.ListBySession("sess-1111")) != 0 {
		t.Fatalf("expected 0 files in sess-1111 after clear")
	}
	if len(vReload.ListBySession("default")) != 1 {
		t.Fatalf("default session file must remain intact after clearing sess-1111")
	}
}
