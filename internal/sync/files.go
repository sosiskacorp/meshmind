package sync

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// VaultFile describes a file stored in the shared LAN vault with integrity checksum.
type VaultFile struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Size       int64     `json:"size"`
	SHA256     string    `json:"sha256"`
	UploadedBy string    `json:"uploadedBy"`
	UploadedAt time.Time `json:"uploadedAt"`
}

// FileVault stores shared binary/text files on disk with SHA-256 verification.
type FileVault struct {
	dir   string
	mu    sync.RWMutex
	files map[string]VaultFile
}

func NewFileVault(dir string) (*FileVault, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	v := &FileVault{
		dir:   dir,
		files: make(map[string]VaultFile),
	}
	_ = v.loadExisting()
	return v, nil
}

func (v *FileVault) loadExisting() error {
	entries, err := os.ReadDir(v.dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		fullPath := filepath.Join(v.dir, entry.Name())
		f, err := os.Open(fullPath)
		if err != nil {
			continue
		}
		h := sha256.New()
		_, _ = io.Copy(h, f)
		_ = f.Close()
		sum := hex.EncodeToString(h.Sum(nil))
		id := sum[:12]
		v.files[id] = VaultFile{
			ID:         id,
			Name:       entry.Name(),
			Size:       info.Size(),
			SHA256:     sum,
			UploadedBy: "Локальный узел",
			UploadedAt: info.ModTime(),
		}
	}
	return nil
}

// Save stores an uploaded stream into the vault and computes its SHA-256 digest.
func (v *FileVault) Save(filename, uploader string, r io.Reader) (VaultFile, error) {
	safeName := filepath.Base(filename)
	tmpPath := filepath.Join(v.dir, ".tmp-"+safeName)
	out, err := os.Create(tmpPath)
	if err != nil {
		return VaultFile{}, err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), r)
	closeErr := out.Close()
	if err != nil {
		_ = os.Remove(tmpPath)
		return VaultFile{}, err
	}
	if closeErr != nil {
		_ = os.Remove(tmpPath)
		return VaultFile{}, closeErr
	}

	finalPath := filepath.Join(v.dir, safeName)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return VaultFile{}, err
	}

	sum := hex.EncodeToString(h.Sum(nil))
	vf := VaultFile{
		ID:         sum[:12],
		Name:       safeName,
		Size:       n,
		SHA256:     sum,
		UploadedBy: uploader,
		UploadedAt: time.Now(),
	}

	v.mu.Lock()
	v.files[vf.ID] = vf
	v.mu.Unlock()
	return vf, nil
}

// List returns all files sorted newest-first.
func (v *FileVault) List() []VaultFile {
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]VaultFile, 0, len(v.files))
	for _, f := range v.files {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].UploadedAt.After(out[j].UploadedAt)
	})
	return out
}

// ResolvePath returns the disk path and metadata for a vault file ID.
func (v *FileVault) ResolvePath(id string) (VaultFile, string, bool) {
	v.mu.RLock()
	defer v.mu.RUnlock()
	vf, ok := v.files[id]
	if !ok {
		return VaultFile{}, "", false
	}
	return vf, filepath.Join(v.dir, vf.Name), true
}

// Delete removes a file from the vault index and deletes the underlying file from disk.
func (v *FileVault) Delete(id string) (VaultFile, bool, error) {
	v.mu.Lock()
	vf, ok := v.files[id]
	if !ok {
		v.mu.Unlock()
		return VaultFile{}, false, nil
	}
	delete(v.files, id)
	v.mu.Unlock()

	err := os.Remove(filepath.Join(v.dir, vf.Name))
	if os.IsNotExist(err) {
		err = nil
	}
	return vf, true, err
}
