package search

import (
	"path"
	"regexp"
	"strings"

	"meshmind/internal/indexer"
)

var (
	reJSImport      = regexp.MustCompile(`(?m)(?:import\s+[^;\n]*?\sfrom\s+|require\s*\(|@import\s+)['"]([^'"]+)['"]`)
	reGoImport      = regexp.MustCompile(`(?m)^\s*(?:[a-zA-Z_][a-zA-Z0-9_]*\s+)?"([^"\s]+)"`)
	rePyImport      = regexp.MustCompile(`(?m)^(?:from\s+([a-zA-Z0-9_.]+)\s+import|import\s+([a-zA-Z0-9_.]+))`)
	reCInclude      = regexp.MustCompile(`(?m)#include\s+"([^"]+)"`)
	reRustMod       = regexp.MustCompile(`(?m)(?:mod\s+([a-zA-Z0-9_]+)\s*;|use\s+crate::([a-zA-Z0-9_:]+))`)
	reMDLink        = regexp.MustCompile(`\[[^\]]*\]\(([^)#?\s]+)\)`)
	reWikiLink      = regexp.MustCompile(`\[\[([^\]|#]+)(?:\|[^\]]*)?\]\]`)
	reSymbolDef     = regexp.MustCompile(`(?m)^\s*(?:export\s+(?:default\s+)?)?(?:async\s+)?(?:func|type|class|interface|function|def|struct|enum)\s+(?:\([^)]+\)\s+)?([A-Za-z_][A-Za-z0-9_]{4,})\b`)
	commonStopSyms  = map[string]bool{"index": true, "config": true, "utils": true, "error": true, "value": true, "state": true, "props": true, "handler": true, "server": true, "client": true}
)

type docLookup struct {
	docs        []indexer.Document
	byID        map[string]indexer.Document
	byRelLower  map[string]string
	byNoExt     map[string]string
	byBaseLower map[string][]string
	byStemLower map[string][]string
	byDirLower  map[string][]string
}

func newDocLookup(docs []indexer.Document) *docLookup {
	l := &docLookup{
		docs:        docs,
		byID:        make(map[string]indexer.Document, len(docs)),
		byRelLower:  make(map[string]string, len(docs)),
		byNoExt:     make(map[string]string, len(docs)),
		byBaseLower: make(map[string][]string, len(docs)),
		byStemLower: make(map[string][]string, len(docs)),
		byDirLower:  make(map[string][]string, len(docs)),
	}
	for _, d := range docs {
		l.byID[d.ID] = d
		rel := strings.ToLower(strings.TrimPrefix(d.RelPath, "./"))
		noExt := strings.TrimSuffix(rel, strings.ToLower(d.Ext))
		base := strings.ToLower(d.Name)
		stem := strings.TrimSuffix(base, strings.ToLower(d.Ext))
		dir := path.Dir(rel)

		l.byRelLower[rel] = d.ID
		l.byNoExt[noExt] = d.ID
		l.byBaseLower[base] = append(l.byBaseLower[base], d.ID)
		l.byStemLower[stem] = append(l.byStemLower[stem], d.ID)
		if dir != "." && dir != "" {
			l.byDirLower[dir] = append(l.byDirLower[dir], d.ID)
		}
	}
	return l
}

func (l *docLookup) resolveRef(from indexer.Document, ref string) []string {
	clean := strings.TrimSpace(strings.ReplaceAll(ref, "\\", "/"))
	clean = strings.SplitN(clean, "#", 2)[0]
	clean = strings.SplitN(clean, "?", 2)[0]
	clean = strings.TrimSuffix(clean, "/")
	if clean == "" || strings.HasPrefix(clean, "http://") || strings.HasPrefix(clean, "https://") {
		return nil
	}
	lower := strings.ToLower(clean)

	// 1. Direct relative path resolution (e.g. ./auth, ../utils/hash)
	if strings.HasPrefix(lower, ".") {
		fromDir := path.Dir(strings.ToLower(from.RelPath))
		joined := strings.TrimPrefix(path.Clean(path.Join(fromDir, lower)), "./")
		if id, ok := l.byRelLower[joined]; ok && id != from.ID {
			return []string{id}
		}
		if id, ok := l.byNoExt[joined]; ok && id != from.ID {
			return []string{id}
		}
		if ids := l.byDirLower[joined]; len(ids) > 0 {
			return filterOutID(ids, from.ID, 3)
		}
	}

	// 2. Direct path or suffix match (Go packages, tsconfig paths, markdown relative paths)
	if id, ok := l.byRelLower[lower]; ok && id != from.ID {
		return []string{id}
	}
	if id, ok := l.byNoExt[lower]; ok && id != from.ID {
		return []string{id}
	}
	for dir, ids := range l.byDirLower {
		if dir == lower || strings.HasSuffix(lower, "/"+dir) {
			return filterOutID(ids, from.ID, 3)
		}
	}

	// 3. Python dotted import or basename/stem match
	slashForm := strings.ReplaceAll(lower, ".", "/")
	if id, ok := l.byNoExt[slashForm]; ok && id != from.ID {
		return []string{id}
	}
	base := path.Base(lower)
	if ids := l.byBaseLower[base]; len(ids) == 1 && ids[0] != from.ID {
		return ids
	}
	if ids := l.byStemLower[strings.TrimSuffix(base, path.Ext(base))]; len(ids) == 1 && ids[0] != from.ID {
		return ids
	}
	return nil
}

func filterOutID(ids []string, selfID string, limit int) []string {
	var out []string
	for _, id := range ids {
		if id != selfID {
			out = append(out, id)
			if len(out) >= limit {
				break
			}
		}
	}
	return out
}

func addStructuralEdge(edgeMap map[string]GraphEdge, srcID, dstID string, weight float64, reason string) {
	if srcID == "" || dstID == "" || srcID == dstID {
		return
	}
	a, b := srcID, dstID
	if a > b {
		a, b = b, a
	}
	key := a + "|" + b
	if existing, ok := edgeMap[key]; ok && existing.Weight >= weight {
		return
	}
	edgeMap[key] = GraphEdge{
		Source:     a,
		Target:     b,
		Weight:     weight,
		SharedTerm: reason,
	}
}

// detectStructuralEdges finds explicit code imports, markdown/wikilinks, filename mentions, and unique shared symbols.
func detectStructuralEdges(docs []indexer.Document) map[string]GraphEdge {
	edges := make(map[string]GraphEdge)
	if len(docs) < 2 {
		return edges
	}
	lookup := newDocLookup(docs)

	// Index symbol definitions and exact filename bases
	symOwners := make(map[string][]string)
	symDisplay := make(map[string]string)
	for _, d := range docs {
		for _, m := range reSymbolDef.FindAllStringSubmatch(d.Content, 30) {
			sym := m[1]
			low := strings.ToLower(sym)
			if commonStopSyms[low] {
				continue
			}
			symDisplay[low] = sym
			if !containsString(symOwners[low], d.ID) {
				symOwners[low] = append(symOwners[low], d.ID)
			}
		}
	}

	// Tokenize plain word tokens per doc for fast symbol/filename cross-referencing
	docWordSets := make([]map[string]bool, len(docs))
	for i, d := range docs {
		set := make(map[string]bool)
		for _, t := range tokenize(d.Content) {
			if !strings.HasPrefix(t, "~") {
				set[t] = true
			}
		}
		docWordSets[i] = set
	}

	for i, d := range docs {
		linkRef := func(ref string, weight float64, prefix string) {
			for _, targetID := range lookup.resolveRef(d, ref) {
				if targetDoc, ok := lookup.byID[targetID]; ok {
					addStructuralEdge(edges, d.ID, targetID, weight, prefix+targetDoc.Name)
				}
			}
		}

		// Signal 1: Language-specific imports / includes
		for _, m := range reJSImport.FindAllStringSubmatch(d.Content, 40) {
			linkRef(m[1], 0.95, "импорт · ")
		}
		if strings.EqualFold(d.Ext, ".go") {
			for _, m := range reGoImport.FindAllStringSubmatch(d.Content, 40) {
				linkRef(m[1], 0.95, "импорт · ")
			}
		}
		if strings.EqualFold(d.Ext, ".py") {
			for _, m := range rePyImport.FindAllStringSubmatch(d.Content, 40) {
				ref := m[1]
				if ref == "" {
					ref = m[2]
				}
				linkRef(ref, 0.95, "импорт · ")
			}
		}
		for _, m := range reCInclude.FindAllStringSubmatch(d.Content, 40) {
			linkRef(m[1], 0.95, "include · ")
		}
		for _, m := range reRustMod.FindAllStringSubmatch(d.Content, 40) {
			ref := m[1]
			if ref == "" {
				ref = strings.ReplaceAll(m[2], "::", "/")
			}
			linkRef(ref, 0.95, "модуль · ")
		}

		// Signal 2: Markdown links, Wikilinks & explicit filename mentions
		for _, m := range reMDLink.FindAllStringSubmatch(d.Content, 40) {
			linkRef(m[1], 0.88, "ссылка · ")
		}
		for _, m := range reWikiLink.FindAllStringSubmatch(d.Content, 40) {
			linkRef(m[1], 0.88, "ссылка · ")
		}
		contentLow := strings.ToLower(d.Content)
		for j, other := range docs {
			if i == j || len(other.Name) < 5 {
				continue
			}
			if strings.Contains(contentLow, strings.ToLower(other.Name)) {
				addStructuralEdge(edges, d.ID, other.ID, 0.84, "упоминание · "+other.Name)
			}
		}

		// Signal 3: References to unique exported/top-level symbols defined in other files
		for symLow, owners := range symOwners {
			if len(owners) == 0 || len(owners) > 2 {
				continue
			}
			if !docWordSets[i][symLow] {
				continue
			}
			for _, ownerID := range owners {
				if ownerID != d.ID {
					addStructuralEdge(edges, d.ID, ownerID, 0.72, "символ · "+symDisplay[symLow])
				}
			}
		}
	}

	return edges
}

func containsString(list []string, target string) bool {
	for _, v := range list {
		if v == target {
			return true
		}
	}
	return false
}
