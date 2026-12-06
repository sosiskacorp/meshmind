package search

import (
	"math"
	"sort"
	"strings"
	"sync"
	"unicode"

	"meshmind/internal/indexer"
)

var stopWords = map[string]bool{
	"и": true, "в": true, "во": true, "не": true, "что": true, "на": true, "с": true, "со": true,
	"как": true, "а": true, "то": true, "все": true, "так": true, "но": true, "к": true, "у": true,
	"за": true, "по": true, "из": true, "от": true, "для": true, "или": true, "это": true, "при": true,
	"the": true, "and": true, "for": true, "with": true, "that": true, "this": true, "from": true,
	"are": true, "was": true, "into": true, "which": true, "can": true, "use": true,
}

// SearchHit represents a ranked search match combining BM25 and vector cosine similarity.
type SearchHit struct {
	Chunk       indexer.Chunk `json:"chunk"`
	Score       float64       `json:"score"`
	BM25Score   float64       `json:"bm25Score"`
	VectorScore float64       `json:"vectorScore"`
}

// GraphNode represents a document node in the knowledge graph.
type GraphNode struct {
	ID        string   `json:"id"`
	Label     string   `json:"label"`
	RelPath   string   `json:"relPath"`
	Ext       string   `json:"ext"`
	WordCount int      `json:"wordCount"`
	Tags      []string `json:"tags"`
}

// GraphEdge represents a semantic or manual link between two documents.
type GraphEdge struct {
	ID         string  `json:"id,omitempty"`
	Source     string  `json:"source"`
	Target     string  `json:"target"`
	Weight     float64 `json:"weight"`
	SharedTerm string  `json:"sharedTerm,omitempty"`
	Label      string  `json:"label,omitempty"`
	Manual     bool    `json:"manual,omitempty"`
}

// GraphData is the serialized knowledge graph returned to the frontend.
type GraphData struct {
	Nodes []GraphNode `json:"nodes"`
	Edges []GraphEdge `json:"edges"`
}

// Engine maintains BM25 + TF-IDF cosine vector indices and the semantic document graph.
type Engine struct {
	mu           sync.RWMutex
	chunks       []indexer.Chunk
	chunkTokens  [][]string
	chunkVecs    []map[string]float64
	chunkNorms   []float64
	df           map[string]int
	avgChunkLen  float64
	graph        GraphData
}

func NewEngine() *Engine {
	return &Engine{
		df: make(map[string]int),
	}
}

// Rebuild updates all search indices and computes document-to-document graph edges.
func (e *Engine) Rebuild(snap indexer.Snapshot) {
	chunks := snap.Chunks
	n := len(chunks)
	df := make(map[string]int)
	tokensPerChunk := make([][]string, n)
	totalLen := 0

	for i, c := range chunks {
		toks := tokenize(c.DocName + " " + c.Text)
		tokensPerChunk[i] = toks
		totalLen += len(toks)
		seen := make(map[string]bool)
		for _, t := range toks {
			if !seen[t] {
				df[t]++
				seen[t] = true
			}
		}
	}

	avgLen := 1.0
	if n > 0 {
		avgLen = float64(totalLen) / float64(n)
		if avgLen < 1 {
			avgLen = 1
		}
	}

	vecs := make([]map[string]float64, n)
	norms := make([]float64, n)
	for i := 0; i < n; i++ {
		vec, norm := buildTFIDFVector(tokensPerChunk[i], df, n)
		vecs[i] = vec
		norms[i] = norm
	}

	graph := buildKnowledgeGraph(snap.Docs)

	e.mu.Lock()
	e.chunks = chunks
	e.chunkTokens = tokensPerChunk
	e.chunkVecs = vecs
	e.chunkNorms = norms
	e.df = df
	e.avgChunkLen = avgLen
	e.graph = graph
	e.mu.Unlock()
}

// Search performs hybrid BM25 + Cosine Vector search fused via Reciprocal Rank Fusion (RRF).
func (e *Engine) Search(query string, topK int) []SearchHit {
	if topK <= 0 {
		topK = 8
	}
	e.mu.RLock()
	defer e.mu.RUnlock()

	n := len(e.chunks)
	if n == 0 {
		return nil
	}

	qTokens := tokenize(query)
	if len(qTokens) == 0 {
		return nil
	}

	qVec, qNorm := buildTFIDFVector(qTokens, e.df, n)
	bm25Scores := make([]float64, n)
	vecScores := make([]float64, n)

	const k1 = 1.5
	const b = 0.75

	for i := 0; i < n; i++ {
		// BM25 lexical scoring
		tf := make(map[string]int)
		for _, t := range e.chunkTokens[i] {
			tf[t]++
		}
		docLen := float64(len(e.chunkTokens[i]))
		var bm float64
		for _, qt := range qTokens {
			freq := float64(tf[qt])
			if freq == 0 {
				// Prefix stem match fallback for inflected words
				stem := stemToken(qt)
				for tok, cnt := range tf {
					if strings.HasPrefix(tok, stem) {
						freq += float64(cnt) * 0.85
					}
				}
			}
			if freq > 0 {
				dfVal := float64(e.df[qt])
				idf := math.Log((float64(n)-dfVal+0.5)/(dfVal+0.5) + 1.0)
				bm += idf * ((freq * (k1 + 1)) / (freq + k1*(1-b+b*(docLen/e.avgChunkLen))))
			}
		}
		bm25Scores[i] = bm

		// Cosine vector similarity
		if qNorm > 0 && e.chunkNorms[i] > 0 {
			var dot float64
			for term, qw := range qVec {
				if dw, ok := e.chunkVecs[i][term]; ok {
					dot += qw * dw
				}
			}
			vecScores[i] = dot / (qNorm * e.chunkNorms[i])
		}
	}

	bmOrder := sortIndicesByScore(bm25Scores)
	vecOrder := sortIndicesByScore(vecScores)

	bmRank := make([]int, n)
	vecRank := make([]int, n)
	for rank, idx := range bmOrder {
		bmRank[idx] = rank + 1
	}
	for rank, idx := range vecOrder {
		vecRank[idx] = rank + 1
	}

	const rrfK = 20.0
	var hits []SearchHit
	for i := 0; i < n; i++ {
		if bm25Scores[i] == 0 && vecScores[i] == 0 {
			continue
		}
		rrf := (1.0 / (rrfK + float64(bmRank[i]))) + (1.0 / (rrfK + float64(vecRank[i])))
		hits = append(hits, SearchHit{
			Chunk:       e.chunks[i],
			Score:       math.Round(rrf*10000) / 10000,
			BM25Score:   math.Round(bm25Scores[i]*1000) / 1000,
			VectorScore: math.Round(vecScores[i]*1000) / 1000,
		})
	}

	sort.Slice(hits, func(i, j int) bool {
		return hits[i].Score > hits[j].Score
	})
	if len(hits) > topK {
		hits = hits[:topK]
	}
	return hits
}

// Graph returns the precomputed semantic knowledge graph.
func (e *Engine) Graph() GraphData {
	e.mu.RLock()
	defer e.mu.RUnlock()
	return e.graph
}

func buildKnowledgeGraph(docs []indexer.Document) GraphData {
	n := len(docs)
	if n == 0 {
		return GraphData{Nodes: []GraphNode{}, Edges: []GraphEdge{}}
	}

	df := make(map[string]int)
	docTokens := make([][]string, n)
	for i, d := range docs {
		toks := tokenize(d.Name + " " + d.Content)
		docTokens[i] = toks
		seen := make(map[string]bool)
		for _, t := range toks {
			if !seen[t] {
				df[t]++
				seen[t] = true
			}
		}
	}

	vecs := make([]map[string]float64, n)
	norms := make([]float64, n)
	nodes := make([]GraphNode, n)

	for i, d := range docs {
		vecs[i], norms[i] = buildTFIDFVector(docTokens[i], df, n)
		nodes[i] = GraphNode{
			ID:        d.ID,
			Label:     d.Name,
			RelPath:   d.RelPath,
			Ext:       d.Ext,
			WordCount: d.WordCount,
			Tags:      topTerms(vecs[i], 4),
		}
	}

	edgeMap := detectStructuralEdges(docs)
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			if norms[i] == 0 || norms[j] == 0 {
				continue
			}
			var dot float64
			var bestTerm string
			var bestContrib float64
			for term, wi := range vecs[i] {
				if wj, ok := vecs[j][term]; ok {
					contrib := wi * wj
					dot += contrib
					if contrib > bestContrib && !strings.HasPrefix(term, "~") {
						bestContrib = contrib
						bestTerm = term
					}
				}
			}
			sim := dot / (norms[i] * norms[j])
			if sim >= 0.08 {
				addStructuralEdge(edgeMap, docs[i].ID, docs[j].ID, math.Round(sim*100)/100, bestTerm)
			}
		}
	}

	candidates := make([]GraphEdge, 0, len(edgeMap))
	for _, e := range edgeMap {
		candidates = append(candidates, e)
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].Weight != candidates[j].Weight {
			return candidates[i].Weight > candidates[j].Weight
		}
		return candidates[i].Source < candidates[j].Source
	})

	// Keep the graph crisp on larger imported projects by capping auto-edges per node.
	const maxEdgesPerNode = 6
	degree := make(map[string]int, n)
	edges := make([]GraphEdge, 0, len(candidates))
	for _, e := range candidates {
		if degree[e.Source] >= maxEdgesPerNode || degree[e.Target] >= maxEdgesPerNode {
			continue
		}
		degree[e.Source]++
		degree[e.Target]++
		edges = append(edges, e)
	}
	return GraphData{Nodes: nodes, Edges: edges}
}

func tokenize(text string) []string {
	var tokens []string
	var cur strings.Builder

	flush := func() {
		if cur.Len() == 0 {
			return
		}
		w := strings.ToLower(cur.String())
		cur.Reset()
		runes := []rune(w)
		if len(runes) < 2 || stopWords[w] {
			return
		}
		tokens = append(tokens, w)
		// Add character 3-gram features prefixed with ~ for fuzzy/semantic vector matching
		if len(runes) >= 4 {
			for i := 0; i <= len(runes)-3; i++ {
				tokens = append(tokens, "~"+string(runes[i:i+3]))
			}
		}
	}

	for _, r := range text {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			cur.WriteRune(unicode.ToLower(r))
		} else {
			flush()
		}
	}
	flush()
	return tokens
}

func stemToken(tok string) string {
	r := []rune(tok)
	if len(r) > 5 {
		return string(r[:len(r)-2])
	}
	if len(r) > 3 {
		return string(r[:len(r)-1])
	}
	return tok
}

func buildTFIDFVector(tokens []string, df map[string]int, numDocs int) (map[string]float64, float64) {
	tf := make(map[string]int)
	for _, t := range tokens {
		tf[t]++
	}
	vec := make(map[string]float64, len(tf))
	var normSq float64
	for t, count := range tf {
		idf := math.Log(float64(numDocs+1)/float64(df[t]+1)) + 1.0
		w := (1.0 + math.Log(float64(count))) * idf
		vec[t] = w
		normSq += w * w
	}
	return vec, math.Sqrt(normSq)
}

func sortIndicesByScore(scores []float64) []int {
	idx := make([]int, len(scores))
	for i := range idx {
		idx[i] = i
	}
	sort.Slice(idx, func(a, b int) bool {
		return scores[idx[a]] > scores[idx[b]]
	})
	return idx
}

func topTerms(vec map[string]float64, limit int) []string {
	type kv struct {
		k string
		v float64
	}
	var items []kv
	for k, v := range vec {
		if !strings.HasPrefix(k, "~") && len([]rune(k)) >= 3 {
			items = append(items, kv{k, v})
		}
	}
	sort.Slice(items, func(i, j int) bool {
		return items[i].v > items[j].v
	})
	if len(items) > limit {
		items = items[:limit]
	}
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.k
	}
	return out
}
