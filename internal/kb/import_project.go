package kb

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"meshmind/internal/indexer"
	"meshmind/internal/store"
)

const (
	maxImportFiles      = 250
	maxImportTotalBytes = 25 * 1024 * 1024
	maxImportFileBytes  = 2 * 1024 * 1024
)

// ProjectFileInput holds an in-memory file to import into the Knowledge Base.
type ProjectFileInput struct {
	RelPath string
	Data    []byte
}

// ImportProjectReq configures a multi-file, folder, or archive project import.
type ImportProjectReq struct {
	SessionID   string
	ProjectName string
	CategoryID  string
	Tags        []string
	AuthorID    string
	AuthorName  string
	Files       []ProjectFileInput
	SkipScan    bool
}

// ImportProjectResult summarizes the outcome of importing a project into the KB.
type ImportProjectResult struct {
	ProjectName   string   `json:"projectName"`
	CategoryID    string   `json:"categoryId"`
	TopicID       string   `json:"topicId"`
	ImportedFiles int      `json:"importedFiles"`
	SkippedFiles  int      `json:"skippedFiles"`
	AutoEdges     int      `json:"autoEdges"`
	Files         []string `json:"files"`
}

func sanitizeProjectRelPath(raw string) (string, bool) {
	slash := strings.TrimSpace(strings.ReplaceAll(raw, "\\", "/"))
	slash = strings.TrimLeft(slash, "/")
	if slash == "" {
		return "", false
	}
	cleaned := path.Clean(slash)
	if cleaned == "." || cleaned == ".." || strings.HasPrefix(cleaned, "../") || path.IsAbs(cleaned) {
		return "", false
	}
	parts := strings.Split(cleaned, "/")
	for i, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			return "", false
		}
		// Check directory segments (all except final filename) against ignored dirs
		if i < len(parts)-1 && indexer.IsIgnoredDir(seg) {
			return "", false
		}
	}
	if !indexer.IsAllowedFile(parts[len(parts)-1]) {
		return "", false
	}
	return cleaned, true
}

// ExpandZipBytes extracts supported text and source code files from an uploaded .zip archive.
func ExpandZipBytes(zipData []byte) ([]ProjectFileInput, int, error) {
	zr, err := zip.NewReader(bytes.NewReader(zipData), int64(len(zipData)))
	if err != nil {
		return nil, 0, fmt.Errorf("некорректный zip-архив: %w", err)
	}
	var out []ProjectFileInput
	skipped := 0
	var totalRead int64

	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		cleanRel, ok := sanitizeProjectRelPath(f.Name)
		if !ok || len(out) >= maxImportFiles || f.UncompressedSize64 > maxImportFileBytes {
			skipped++
			continue
		}
		rc, err := f.Open()
		if err != nil {
			skipped++
			continue
		}
		raw, err := io.ReadAll(io.LimitReader(rc, maxImportFileBytes+1))
		_ = rc.Close()
		if err != nil || len(raw) > maxImportFileBytes || !indexer.IsTextBytes(raw) {
			skipped++
			continue
		}
		totalRead += int64(len(raw))
		if totalRead > maxImportTotalBytes {
			skipped++
			break
		}
		out = append(out, ProjectFileInput{RelPath: cleanRel, Data: raw})
	}
	return out, skipped, nil
}

// ImportProject persists project source/text files into the vault, re-indexes, and updates KB metadata.
func (m *Manager) ImportProject(req ImportProjectReq) (ImportProjectResult, error) {
	projName := strings.TrimSpace(req.ProjectName)
	if projName == "" {
		projName = "Импорт " + time.Now().Format("02.01 15:04")
	}
	authorID := strings.TrimSpace(req.AuthorID)
	authorName := strings.TrimSpace(req.AuthorName)
	if authorID == "" {
		authorID = "anon"
	}
	if authorName == "" {
		authorName = "Участник"
	}

	catID := strings.TrimSpace(req.CategoryID)
	if catID == "" {
		cat, err := m.CreateCategory("Проекты", "#0a84ff")
		if err != nil {
			return ImportProjectResult{}, err
		}
		catID = cat.ID
	}
	topic, err := m.CreateTopic(projName, catID)
	if err != nil {
		return ImportProjectResult{}, err
	}

	sid := store.NormalizeSessionID(req.SessionID)
	projSlug := sanitizeFilename(projName)
	baseRel := path.Join("projects", projSlug)
	if sid != store.DefaultSessionID {
		baseRel = path.Join("sessions", sid, "projects", projSlug)
	}

	type savedEntry struct {
		docID   string
		relPath string
		title   string
		extTag  string
	}
	var saved []savedEntry
	var importedPaths []string
	skipped := 0
	var totalBytes int64

	for _, f := range req.Files {
		cleanRel, ok := sanitizeProjectRelPath(f.RelPath)
		if !ok || len(saved) >= maxImportFiles || len(f.Data) > maxImportFileBytes || !indexer.IsTextBytes(f.Data) {
			skipped++
			continue
		}
		totalBytes += int64(len(f.Data))
		if totalBytes > maxImportTotalBytes {
			skipped++
			break
		}

		vaultRel := path.Join(baseRel, cleanRel)
		diskPath := filepath.Join(m.vaultDir, filepath.FromSlash(vaultRel))
		if err := os.MkdirAll(filepath.Dir(diskPath), 0o755); err != nil {
			skipped++
			continue
		}
		if err := os.WriteFile(diskPath, f.Data, 0o644); err != nil {
			skipped++
			continue
		}

		ext := strings.ToLower(path.Ext(cleanRel))
		extTag := strings.TrimPrefix(ext, ".")
		title := cleanRel
		if ext == ".md" || ext == ".markdown" {
			extracted := extractTitle(path.Base(cleanRel), string(f.Data))
			if extracted != "" {
				title = extracted
			}
		}

		saved = append(saved, savedEntry{
			docID:   shortDocID(vaultRel),
			relPath: vaultRel,
			title:   title,
			extTag:  extTag,
		})
		importedPaths = append(importedPaths, vaultRel)
	}

	if len(saved) == 0 {
		return ImportProjectResult{}, fmt.Errorf("не найдено поддерживаемых текстовых или кодовых файлов для импорта")
	}

	baseTags := append([]string{projSlug}, req.Tags...)
	now := time.Now()
	if err := m.store.Update(func(st *store.DBState) {
		for _, item := range saved {
			delete(st.DeletedMaterials, item.docID)
			tags := cleanTags(append(append([]string{}, baseTags...), item.extTag))
			st.Materials[item.docID] = store.MaterialMeta{
				ID:             item.docID,
				SessionID:      sid,
				Title:          item.title,
				RelPath:        item.relPath,
				AuthorID:       authorID,
				AuthorName:     authorName,
				CreatedAt:      now,
				LastEditorID:   authorID,
				LastEditorName: authorName,
				UpdatedAt:      now,
				CategoryID:     catID,
				TopicID:        topic.ID,
				Tags:           tags,
			}
		}
	}); err != nil {
		return ImportProjectResult{}, err
	}

	if !req.SkipScan {
		_, _ = m.indexer.ScanOnce()
	}

	return ImportProjectResult{
		ProjectName:   projName,
		CategoryID:    catID,
		TopicID:       topic.ID,
		ImportedFiles: len(saved),
		SkippedFiles:  skipped,
		Files:         importedPaths,
	}, nil
}
