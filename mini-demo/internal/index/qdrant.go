// Package index 向量与稀疏索引层(Qdrant REST)。
//
// 集合设计(方案 §4.2):
//   - mini_chunks:命名向量 dense(Embedding,余弦)+ sparse(词项 ID → BM25 权重);
//     payload 带 version_id / chunk_id / index_build_id,权限过滤直接下推为 filter。
//   - mini_wiki  :命名向量 dense,承载按读者范围拆分的主题页向量。
// 点位 ID 由 version_id + chunk_id 确定性生成(见 pipeline.PointID),重复投递不产生重复点。
package index

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

const (
	// CollectionChunks 文档切片集合(dense + sparse 双向量)。
	CollectionChunks = "mini_chunks"
	// CollectionWiki Wiki 主题页集合(dense)。
	CollectionWiki = "mini_wiki"
)

type Client struct {
	base string
	hc   *http.Client
}

func New(base string) *Client {
	return &Client{base: base, hc: &http.Client{Timeout: 30 * time.Second}}
}

func (c *Client) Ping(ctx context.Context) error {
	_, code, err := c.do(ctx, http.MethodGet, "/collections", nil)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("qdrant /collections 返回 %d", code)
	}
	return nil
}

func (c *Client) do(ctx context.Context, method, path string, body any) ([]byte, int, error) {
	var rdr io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return nil, 0, err
		}
		rdr = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.base+path, rdr)
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return data, resp.StatusCode, nil
}

// ChunkPoint 待写入的切片向量点。
type ChunkPoint struct {
	ID            string // 确定性点位 ID(UUID)
	VersionID     string
	ChunkID       string
	AssetID       string
	Domain        string
	SecurityLevel int
	IndexBuildID  string
	Dense         []float32
	SparseIndices []uint32
	SparseValues  []float32
	Content       string
}

type ScoredPoint struct {
	ID      string         `json:"id"`
	Score   float64        `json:"score"`
	Payload map[string]any `json:"payload"`
}

// EnsureCollections 建集合;维度不符时删除重建(demo 便利项)。
func (c *Client) EnsureCollections(ctx context.Context, dim int) error {
	if err := c.ensureCollection(ctx, CollectionChunks, dim, true); err != nil {
		return err
	}
	return c.ensureCollection(ctx, CollectionWiki, dim, false)
}

func (c *Client) ensureCollection(ctx context.Context, name string, dim int, withSparse bool) error {
	data, code, err := c.do(ctx, http.MethodGet, "/collections/"+name, nil)
	if err != nil {
		return err
	}
	if code == http.StatusOK {
		var info struct {
			Result struct {
				Config struct {
					Params struct {
						Vectors map[string]struct {
							Size int `json:"size"`
						} `json:"vectors"`
					} `json:"params"`
				} `json:"config"`
			} `json:"result"`
		}
		if err := json.Unmarshal(data, &info); err == nil {
			if v, ok := info.Result.Config.Params.Vectors["dense"]; ok && v.Size == dim {
				return nil
			}
		}
		fmt.Printf("[index] 集合 %s 维度不符,删除重建(dim=%d)\n", name, dim)
		if _, _, err := c.do(ctx, http.MethodDelete, "/collections/"+name, nil); err != nil {
			return err
		}
	} else if code != http.StatusNotFound {
		return fmt.Errorf("qdrant 查询集合 %s 返回 %d: %s", name, code, truncate(string(data)))
	}
	body := map[string]any{
		"vectors": map[string]any{"dense": map[string]any{"size": dim, "distance": "Cosine"}},
	}
	if withSparse {
		body["sparse_vectors"] = map[string]any{"sparse": map[string]any{}}
	}
	data, code, err = c.do(ctx, http.MethodPut, "/collections/"+name, body)
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("qdrant 创建集合 %s 失败 %d: %s", name, code, truncate(string(data)))
	}
	return nil
}

// UpsertChunks 幂等写入切片向量点(点位 ID 确定性)。
func (c *Client) UpsertChunks(ctx context.Context, points []ChunkPoint) error {
	for start := 0; start < len(points); start += 64 {
		end := start + 64
		if end > len(points) {
			end = len(points)
		}
		batch := make([]map[string]any, 0, end-start)
		for _, p := range points[start:end] {
			vec := map[string]any{"dense": p.Dense}
			if len(p.SparseIndices) > 0 {
				vec["sparse"] = map[string]any{"indices": p.SparseIndices, "values": p.SparseValues}
			}
			batch = append(batch, map[string]any{
				"id": p.ID, "vector": vec,
				"payload": map[string]any{
					"asset_id": p.AssetID, "version_id": p.VersionID, "chunk_id": p.ChunkID,
					"index_build_id": p.IndexBuildID, "knowledge_domain": p.Domain,
					"security_level": p.SecurityLevel,
				},
			})
		}
		data, code, err := c.do(ctx, http.MethodPut, "/collections/"+CollectionChunks+"/points?wait=true",
			map[string]any{"points": batch})
		if err != nil {
			return err
		}
		if code != http.StatusOK {
			return fmt.Errorf("qdrant upsert 失败 %d: %s", code, truncate(string(data)))
		}
	}
	return nil
}

// CountByBuild 对账:某索引批次的点位数。
func (c *Client) CountByBuild(ctx context.Context, buildID string) (int, error) {
	data, code, err := c.do(ctx, http.MethodPost, "/collections/"+CollectionChunks+"/points/count",
		map[string]any{"exact": true, "filter": filterBuild(buildID)})
	if err != nil {
		return 0, err
	}
	if code != http.StatusOK {
		return 0, fmt.Errorf("qdrant count 失败 %d: %s", code, truncate(string(data)))
	}
	var cr struct {
		Result struct {
			Count int `json:"count"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &cr); err != nil {
		return 0, err
	}
	return cr.Result.Count, nil
}

// QueryDense 稠密召回:余弦相似度,权限过滤(version_id IN ...)下推。
func (c *Client) QueryDense(ctx context.Context, versionIDs []string, vec []float32, limit int) ([]ScoredPoint, error) {
	if len(versionIDs) == 0 {
		return nil, nil
	}
	return c.query(ctx, CollectionChunks, "dense", vec, filterVersions(versionIDs), limit)
}

// QuerySparse 稀疏召回:查询侧 IDF 权重与入库侧 BM25 权重点积(Qdrant 稀疏倒排)。
func (c *Client) QuerySparse(ctx context.Context, versionIDs []string, indices []uint32, values []float32, limit int) ([]ScoredPoint, error) {
	if len(versionIDs) == 0 || len(indices) == 0 {
		return nil, nil
	}
	sparse := map[string]any{"indices": indices, "values": values}
	return c.query(ctx, CollectionChunks, "sparse", sparse, filterVersions(versionIDs), limit)
}

func (c *Client) query(ctx context.Context, collection, using string, query any, filter map[string]any, limit int) ([]ScoredPoint, error) {
	body := map[string]any{"using": using, "query": query, "limit": limit, "with_payload": true}
	if filter != nil {
		body["filter"] = filter
	}
	data, code, err := c.do(ctx, http.MethodPost, "/collections/"+collection+"/points/query", body)
	if err != nil {
		return nil, err
	}
	if code != http.StatusOK {
		return nil, fmt.Errorf("qdrant query %s/%s 失败 %d: %s", collection, using, code, truncate(string(data)))
	}
	var qr struct {
		Result struct {
			Points []ScoredPoint `json:"points"`
		} `json:"result"`
	}
	if err := json.Unmarshal(data, &qr); err != nil {
		return nil, fmt.Errorf("qdrant query 响应解析失败: %w", err)
	}
	return qr.Result.Points, nil
}

// WikiPoint 维基页面向量点。
type WikiPoint struct {
	RevisionID string
	PageID     string
	Domain     string
	Title      string
	Summary    string
	Dense      []float32
}

func (c *Client) UpsertWiki(ctx context.Context, points []WikiPoint) error {
	batch := make([]map[string]any, 0, len(points))
	for _, p := range points {
		batch = append(batch, map[string]any{
			"id": p.RevisionID,
			"vector": map[string]any{"dense": p.Dense},
			"payload": map[string]any{
				"page_id": p.PageID, "revision_id": p.RevisionID, "knowledge_domain": p.Domain,
			},
		})
	}
	if len(batch) == 0 {
		return nil
	}
	data, code, err := c.do(ctx, http.MethodPut, "/collections/"+CollectionWiki+"/points?wait=true",
		map[string]any{"points": batch})
	if err != nil {
		return err
	}
	if code != http.StatusOK {
		return fmt.Errorf("qdrant upsert wiki 失败 %d: %s", code, truncate(string(data)))
	}
	return nil
}

// QueryWikiDense 页面向量召回(过滤当前用户可见页面)。
func (c *Client) QueryWikiDense(ctx context.Context, pageIDs []string, vec []float32, limit int) ([]ScoredPoint, error) {
	if len(pageIDs) == 0 {
		return nil, nil
	}
	return c.query(ctx, CollectionWiki, "dense", vec, filterPages(pageIDs), limit)
}

func filterVersions(versionIDs []string) map[string]any {
	return map[string]any{"must": []any{
		map[string]any{"key": "version_id", "match": map[string]any{"any": versionIDs}},
	}}
}

func filterPages(pageIDs []string) map[string]any {
	return map[string]any{"must": []any{
		map[string]any{"key": "page_id", "match": map[string]any{"any": pageIDs}},
	}}
}

func filterBuild(buildID string) map[string]any {
	return map[string]any{"must": []any{
		map[string]any{"key": "index_build_id", "match": map[string]any{"value": buildID}},
	}}
}

func truncate(s string) string {
	r := []rune(s)
	if len(r) > 300 {
		return string(r[:300]) + "..."
	}
	return s
}
