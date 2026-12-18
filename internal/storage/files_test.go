package storage

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestStoreLifecycle(t *testing.T) {
	dir := t.TempDir()

	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}

	idx := store.List()
	if idx.ActiveID != "main" {
		t.Fatalf("expected initial ActiveID %q, got %q", "main", idx.ActiveID)
	}
	if len(idx.Files) != 1 || idx.Files[0].ID != "main" {
		t.Fatalf("expected single initial file \"main\", got %+v", idx.Files)
	}

	arch, err := store.Create("Architecture")
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if arch.Name != "Architecture" {
		t.Fatalf("expected Name %q, got %q", "Architecture", arch.Name)
	}
	idx = store.List()
	if idx.ActiveID != arch.ID {
		t.Fatalf("expected ActiveID %q after Create, got %q", arch.ID, idx.ActiveID)
	}
	if len(idx.Files) != 2 {
		t.Fatalf("expected 2 files after Create, got %d", len(idx.Files))
	}

	payload := []byte(`{"rects":[{"id":"r-1","x":10,"y":20,"w":100,"h":50}]}`)
	if err := store.WriteScene(arch.ID, payload); err != nil {
		t.Fatalf("WriteScene failed: %v", err)
	}
	got, err := store.ReadScene(arch.ID)
	if err != nil {
		t.Fatalf("ReadScene failed: %v", err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("ReadScene mismatch: got %s, want %s", got, payload)
	}

	renamed, err := store.Rename(arch.ID, "System Architecture")
	if err != nil {
		t.Fatalf("Rename failed: %v", err)
	}
	if renamed.Name != "System Architecture" {
		t.Fatalf("expected renamed Name %q, got %q", "System Architecture", renamed.Name)
	}
	found := false
	for _, f := range store.List().Files {
		if f.ID == arch.ID && f.Name == "System Architecture" {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected renamed file in List(), got %+v", store.List().Files)
	}

	idx, err = store.Delete(arch.ID)
	if err != nil {
		t.Fatalf("Delete(%q) failed: %v", arch.ID, err)
	}
	if len(idx.Files) != 1 || idx.Files[0].ID != "main" {
		t.Fatalf("expected only \"main\" remaining after Delete, got %+v", idx.Files)
	}
	if _, err := os.Stat(filepath.Join(dir, "files", arch.ID+".json")); !os.IsNotExist(err) {
		t.Fatalf("expected deleted file to be removed from disk, stat err=%v", err)
	}

	// Delete the last remaining file ("main") and verify fresh "main" is auto-recreated
	if err := store.WriteScene("main", payload); err != nil {
		t.Fatalf("WriteScene(\"main\") failed: %v", err)
	}
	idx, err = store.Delete("main")
	if err != nil {
		t.Fatalf("Delete(\"main\") failed: %v", err)
	}
	if idx.ActiveID != "main" || len(idx.Files) != 1 || idx.Files[0].ID != "main" {
		t.Fatalf("expected fresh \"main\" auto-recreated after deleting last file, got %+v", idx)
	}
	recreated, err := store.ReadActiveScene()
	if err != nil {
		t.Fatalf("ReadActiveScene after recreate failed: %v", err)
	}
	if string(recreated) != "{}" {
		t.Fatalf("expected recreated \"main\" content \"{}\", got %q", string(recreated))
	}
}

func TestStoreLegacyMigration(t *testing.T) {
	dir := t.TempDir()
	legacy := []byte(`{"texts":[{"id":"t-1"}]}`)
	if err := os.WriteFile(filepath.Join(dir, "scene.json"), legacy, 0o644); err != nil {
		t.Fatalf("WriteFile legacy scene.json failed: %v", err)
	}

	store, err := NewStore(dir)
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	got, err := store.ReadActiveScene()
	if err != nil {
		t.Fatalf("ReadActiveScene failed: %v", err)
	}
	if !bytes.Equal(got, legacy) {
		t.Fatalf("expected migrated legacy JSON %s, got %s", legacy, got)
	}
}
