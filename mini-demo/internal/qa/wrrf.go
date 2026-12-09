package qa

import (
	"sort"

	"minidemo/internal/index"
)

// Candidate wRRF 融合后的候选切片。
type Candidate struct {
	ChunkID    string
	Score      float64
	DenseRank  int // 0 表示未命中该路
	SparseRank int
}

// WRRF 加权倒数排名融合:score = Σ 1/(k+rank),按 chunk_id 去重(方案 §5.2)。
func WRRF(dense, sparse []index.ScoredPoint) []Candidate {
	const k = 60.0
	m := map[string]*Candidate{}
	get := func(p index.ScoredPoint) *Candidate {
		id, _ := p.Payload["chunk_id"].(string)
		if id == "" {
			return nil
		}
		c, ok := m[id]
		if !ok {
			c = &Candidate{ChunkID: id}
			m[id] = c
		}
		return c
	}
	for rank, p := range dense {
		if c := get(p); c != nil {
			c.Score += 1 / (k + float64(rank) + 1)
			c.DenseRank = rank + 1
		}
	}
	for rank, p := range sparse {
		if c := get(p); c != nil {
			c.Score += 1 / (k + float64(rank) + 1)
			c.SparseRank = rank + 1
		}
	}
	out := make([]Candidate, 0, len(m))
	for _, c := range m {
		out = append(out, *c)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].ChunkID < out[j].ChunkID
	})
	return out
}
