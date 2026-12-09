// Package embed OpenAI 兼容 Embedding API 客户端。
package embed

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"time"
)

type Client struct {
	BaseURL string
	APIKey  string
	Model   string
	hc      *http.Client
}

func New(baseURL, apiKey, model string) *Client {
	return &Client{BaseURL: baseURL, APIKey: apiKey, Model: model, hc: &http.Client{Timeout: 60 * time.Second}}
}

type embedRequest struct {
	Model string   `json:"model"`
	Input []string `json:"input"`
}

type embedResponse struct {
	Data []struct {
		Index     int       `json:"index"`
		Embedding []float32 `json:"embedding"`
	} `json:"data"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Embed 批量向量化,自动按 32 条分批;返回与输入顺序一致的向量。
func (c *Client) Embed(ctx context.Context, inputs []string) ([][]float32, error) {
	const batch = 32
	out := make([][]float32, 0, len(inputs))
	for start := 0; start < len(inputs); start += batch {
		end := start + batch
		if end > len(inputs) {
			end = len(inputs)
		}
		vecs, err := c.embedBatch(ctx, inputs[start:end])
		if err != nil {
			return nil, err
		}
		out = append(out, vecs...)
	}
	return out, nil
}

func (c *Client) embedBatch(ctx context.Context, inputs []string) ([][]float32, error) {
	body, _ := json.Marshal(embedRequest{Model: c.Model, Input: inputs})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/embeddings", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	resp, err := c.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("embedding API %d: %s", resp.StatusCode, truncate(string(data), 300))
	}
	var er embedResponse
	if err := json.Unmarshal(data, &er); err != nil {
		return nil, fmt.Errorf("embedding 响应解析失败: %w", err)
	}
	if er.Error != nil {
		return nil, fmt.Errorf("embedding API 错误: %s", er.Error.Message)
	}
	if len(er.Data) != len(inputs) {
		return nil, fmt.Errorf("embedding 返回条数 %d 与输入 %d 不一致", len(er.Data), len(inputs))
	}
	sort.Slice(er.Data, func(i, j int) bool { return er.Data[i].Index < er.Data[j].Index })
	out := make([][]float32, len(er.Data))
	for i, d := range er.Data {
		if len(d.Embedding) == 0 {
			return nil, fmt.Errorf("embedding 第 %d 条向量为空", i)
		}
		out[i] = d.Embedding
	}
	return out, nil
}

// Dim 探测向量维度(建集合用)。
func (c *Client) Dim(ctx context.Context) (int, error) {
	vecs, err := c.embedBatch(ctx, []string{"dim-probe"})
	if err != nil {
		return 0, err
	}
	return len(vecs[0]), nil
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "..."
}
