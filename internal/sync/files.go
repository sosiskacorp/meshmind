package sync

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const defaultVaultSession = "default"

func normalizeVaultSession(sid string) string {
	trimmed := strings.TrimSpace(sid)
	if trimmed == "" || trimmed == "." || trimmed == ".." || strings.ContainsAny(trimmed, `/\`) {
		return defaultVaultSession
	}
	return trimmed
}

// VaultFile describes a file stored in the shared LAN vault with integrity checksum.
type VaultFile struct {
	ID         string    `json:"id"`
	SessionID  string    `json:"sessionId,omitempty"`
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

func vaultFileID(sessionID, fileSHA string) string {
	sid := normalizeVaultSession(sessionID)
	if sid == defaultVaultSession {
		return fileSHA[:12]
	}
	sum := sha256.Sum256([]byte(sid + ":" + fileSHA))
	return hex.EncodeToString(sum[:6])
}

func (v *FileVault) sessionDir(sessionID string) string {
	sid := normalizeVaultSession(sessionID)
	if sid == defaultVaultSession {
		return v.dir
	}
	return filepath.Join(v.dir, sid)
}

func (v *FileVault) diskPath(vf VaultFile) string {
	return filepath.Join(v.sessionDir(vf.SessionID), vf.Name)
}

func (v *FileVault) indexDiskFile(sessionID, fullPath, name string, size int64, uploadedAt time.Time) {
	f, err := os.Open(fullPath)
	if err != nil {
		return
	}
	h := sha256.New()
	_, _ = io.Copy(h, f)
	_ = f.Close()
	sum := hex.EncodeToString(h.Sum(nil))
	sid := normalizeVaultSession(sessionID)
	id := vaultFileID(sid, sum)
	v.files[id] = VaultFile{
		ID:         id,
		SessionID:  sid,
		Name:       name,
		Size:       size,
		SHA256:     sum,
		UploadedBy: "Локальный узел",
		UploadedAt: uploadedAt,
	}
}

func (v *FileVault) loadExisting() error {
	entries, err := os.ReadDir(v.dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		if entry.IsDir() {
			subSID := normalizeVaultSession(name)
			subDir := filepath.Join(v.dir, name)
			subEntries, subErr := os.ReadDir(subDir)
			if subErr != nil {
				continue
			}
			for _, sub := range subEntries {
				if sub.IsDir() || strings.HasPrefix(sub.Name(), ".") {
					continue
				}
				info, iErr := sub.Info()
				if iErr != nil {
					continue
				}
				v.indexDiskFile(subSID, filepath.Join(subDir, sub.Name()), sub.Name(), info.Size(), info.ModTime())
			}
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		v.indexDiskFile(defaultVaultSession, filepath.Join(v.dir, name), name, info.Size(), info.ModTime())
	}
	return nil
}

// Save stores an uploaded stream into the default session vault and computes its SHA-256 digest.
func (v *FileVault) Save(filename, uploader string, r io.Reader) (VaultFile, error) {
	return v.SaveInSession(defaultVaultSession, filename, uploader, r)
}

// SaveInSession stores an uploaded stream inside the directory scoped to sessionID.
func (v *FileVault) SaveInSession(sessionID, filename, uploader string, r io.Reader) (VaultFile, error) {
	sid := normalizeVaultSession(sessionID)
	targetDir := v.sessionDir(sid)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return VaultFile{}, err
	}

	safeName := filepath.Base(filename)
	tmpPath := filepath.Join(targetDir, ".tmp-"+safeName)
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

	finalPath := filepath.Join(targetDir, safeName)
	if err := os.Rename(tmpPath, finalPath); err != nil {
		_ = os.Remove(tmpPath)
		return VaultFile{}, err
	}

	sum := hex.EncodeToString(h.Sum(nil))
	vf := VaultFile{
		ID:         vaultFileID(sid, sum),
		SessionID:  sid,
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

// List returns all files across sessions sorted newest-first.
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

// ListBySession returns files belonging to sessionID sorted newest-first.
func (v *FileVault) ListBySession(sessionID string) []VaultFile {
	sid := normalizeVaultSession(sessionID)
	v.mu.RLock()
	defer v.mu.RUnlock()
	out := make([]VaultFile, 0)
	for _, f := range v.files {
		if normalizeVaultSession(f.SessionID) == sid {
			out = append(out, f)
		}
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
	return vf, v.diskPath(vf), true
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

	err := os.Remove(v.diskPath(vf))
	if os.IsNotExist(err) {
		err = nil
	}
	return vf, true, err
}

// ClearSession removes all vault files belonging to sessionID from memory and disk.
func (v *FileVault) ClearSession(sessionID string) (int, error) {
	sid := normalizeVaultSession(sessionID)
	var targets []VaultFile

	v.mu.Lock()
	for id, vf := range v.files {
		if normalizeVaultSession(vf.SessionID) == sid {
			targets = append(targets, vf)
			delete(v.files, id)
		}
	}
	v.mu.Unlock()

	var firstErr error
	for _, vf := range targets {
		if err := os.Remove(v.diskPath(vf)); err != nil && !os.IsNotExist(err) && firstErr == nil {
			firstErr = err
		}
	}
	if sid != defaultVaultSession {
		_ = os.RemoveAll(v.sessionDir(sid))
	}
	return len(targets), firstErr
}
