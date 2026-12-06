package indexer

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

var allowedExts = map[string]bool{
	".md":       true,
	".markdown": true,
	".txt":      true,
	".rst":      true,
	".csv":      true,
	".go":       true,
	".ts":       true,
	".tsx":      true,
	".js":       true,
	".jsx":      true,
	".mjs":      true,
	".cjs":      true,
	".py":       true,
	".rs":       true,
	".java":     true,
	".kt":       true,
	".c":        true,
	".h":        true,
	".cpp":      true,
	".hpp":      true,
	".cc":       true,
	".cs":       true,
	".rb":       true,
	".php":      true,
	".swift":    true,
	".dart":     true,
	".lua":      true,
	".sh":       true,
	".bash":     true,
	".ps1":      true,
	".sql":      true,
	".json":     true,
	".yaml":     true,
	".yml":      true,
	".toml":     true,
	".xml":      true,
	".ini":      true,
	".css":      true,
	".scss":     true,
	".html":     true,
	".htm":      true,
	".vue":      true,
	".svelte":   true,
	".graphql":  true,
	".proto":    true,
}

var allowedBasenames = map[string]bool{
	"dockerfile": true,
	"makefile":   true,
	"readme":     true,
	"license":    true,
	"go.mod":     true,
}

var ignoredDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"build":        true,
	"target":       true,
	"vendor":       true,
	".venv":        true,
	"venv":         true,
	"__pycache__":  true,
	".next":        true,
	".nuxt":        true,
	".idea":        true,
	".vscode":      true,
	"bin":          true,
	"obj":          true,
	"coverage":     true,
}

// IsAllowedFile returns true when a filename matches a supported code, markup, or text format.
func IsAllowedFile(filename string) bool {
	base := strings.ToLower(filepath.Base(filename))
	if allowedBasenames[base] {
		return true
	}
	return allowedExts[strings.ToLower(filepath.Ext(base))]
}

// IsIgnoredDir returns true for VCS, dependency, build-output, and hidden directories.
func IsIgnoredDir(name string) bool {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" || lower == "." || lower == ".." {
		return false
	}
	return ignoredDirs[lower] || strings.HasPrefix(lower, ".")
}

// IsTextBytes returns true when raw content appears to be UTF-8/plain text without NUL bytes.
func IsTextBytes(raw []byte) bool {
	limit := len(raw)
	if limit > 512 {
		limit = 512
	}
	return bytes.IndexByte(raw[:limit], 0) < 0
}

// Chunk represents an indexed slice of a document with line bounds.
type Chunk struct {
	ID        string `json:"id"`
	DocID     string `json:"docId"`
	DocName   string `json:"docName"`
	RelPath   string `json:"relPath"`
	StartLine int    `json:"startLine"`
	EndLine   int    `json:"endLine"`
	Text      string `json:"text"`
}

// Document represents an indexed workspace file.
type Document struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	RelPath   string    `json:"relPath"`
	Ext       string    `json:"ext"`
	Content   string    `json:"content"`
	Hash      string    `json:"hash"`
	WordCount int       `json:"wordCount"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Snapshot is an immutable read-only view of indexed documents and chunks.
type Snapshot struct {
	Docs   []Document
	Chunks []Chunk
}

// Indexer recursively scans a root directory and keeps an in-memory snapshot updated.
type Indexer struct {
	root   string
	mu     sync.RWMutex
	docs   map[string]Document
	chunks []Chunk
	onSync func(Snapshot)
}

func New(root string, onSync func(Snapshot)) *Indexer {
	return &Indexer{
		root:   root,
		docs:   make(map[string]Document),
		onSync: onSync,
	}
}

// ScanOnce walks the root folder, re-parses changed files, and rebuilds chunks if anything changed.
func (idx *Indexer) ScanOnce() (bool, error) {
	if err := os.MkdirAll(idx.root, 0o755); err != nil {
		return false, err
	}

	found := make(map[string]Document)
	err := filepath.WalkDir(idx.root, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if path != idx.root && IsIgnoredDir(d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		if !IsAllowedFile(d.Name()) {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > 2*1024*1024 {
			return nil
		}
		raw, err := os.ReadFile(path)
		if err != nil || !IsTextBytes(raw) {
			return nil
		}
		rel, err := filepath.Rel(idx.root, path)
		if err != nil {
			rel = d.Name()
		}
		rel = filepath.ToSlash(rel)
		sum := sha256.Sum256(raw)
		hashHex := hex.EncodeToString(sum[:8])
		docID := docIDFromPath(rel)
		content := string(raw)

		ext := strings.ToLower(filepath.Ext(d.Name()))
		found[docID] = Document{
			ID:        docID,
			Name:      d.Name(),
			RelPath:   rel,
			Ext:       ext,
			Content:   content,
			Hash:      hashHex,
			WordCount: len(strings.Fields(content)),
			UpdatedAt: info.ModTime(),
		}
		return nil
	})
	if err != nil {
		return false, err
	}

	idx.mu.Lock()
	changed := len(found) != len(idx.docs)
	if !changed {
		for k, v := range found {
			old, ok := idx.docs[k]
			if !ok || old.Hash != v.Hash {
				changed = true
				break
			}
		}
	}

	if changed {
		idx.docs = found
		idx.chunks = buildChunks(found)
		snap := idx.snapshotLocked()
		idx.mu.Unlock()
		if idx.onSync != nil {
			idx.onSync(snap)
		}
		return true, nil
	}

	idx.mu.Unlock()
	return false, nil
}

// StartWatcher periodically scans the folder in the background until stopCh is closed.
func (idx *Indexer) StartWatcher(interval time.Duration, stopCh <-chan struct{}) {
	ticker := time.NewTicker(interval)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				_, _ = idx.ScanOnce()
			case <-stopCh:
				return
			}
		}
	}()
}

// Snapshot returns the current sorted list of documents and chunks.
func (idx *Indexer) Snapshot() Snapshot {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	return idx.snapshotLocked()
}

// GetDocument returns a single document by ID.
func (idx *Indexer) GetDocument(id string) (Document, bool) {
	idx.mu.RLock()
	defer idx.mu.RUnlock()
	doc, ok := idx.docs[id]
	return doc, ok
}

func (idx *Indexer) snapshotLocked() Snapshot {
	docs := make([]Document, 0, len(idx.docs))
	for _, d := range idx.docs {
		docs = append(docs, d)
	}
	sort.Slice(docs, func(i, j int) bool {
		return docs[i].RelPath < docs[j].RelPath
	})
	chunks := make([]Chunk, len(idx.chunks))
	copy(chunks, idx.chunks)
	return Snapshot{Docs: docs, Chunks: chunks}
}

func docIDFromPath(rel string) string {
	sum := sha256.Sum256([]byte(rel))
	return hex.EncodeToString(sum[:6])
}

func buildChunks(docs map[string]Document) []Chunk {
	const maxLines = 18
	const stride = 14
	var out []Chunk

	keys := make([]string, 0, len(docs))
	for k := range docs {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, k := range keys {
		doc := docs[k]
		lines := strings.Split(strings.ReplaceAll(doc.Content, "\r\n", "\n"), "\n")
		if len(lines) == 0 {
			continue
		}
		chunkNum := 0
		for start := 0; start < len(lines); start += stride {
			end := start + maxLines
			if end > len(lines) {
				end = len(lines)
			}
			text := strings.TrimSpace(strings.Join(lines[start:end], "\n"))
			if text != "" {
				chunkNum++
				out = append(out, Chunk{
					ID:        doc.ID + "-" + string(rune('0'+chunkNum%10)) + hex.EncodeToString([]byte{byte(chunkNum)}),
					DocID:     doc.ID,
					DocName:   doc.Name,
					RelPath:   doc.RelPath,
					StartLine: start + 1,
					EndLine:   end,
					Text:      text,
				})
			}
			if end == len(lines) {
				break
			}
		}
	}
	return out
}
