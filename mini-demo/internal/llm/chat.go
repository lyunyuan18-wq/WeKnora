// Package llm Chat(OpenAI 兼容)与 Rerank(SiliconFlow 格式)客户端。
package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

type ChatClient struct {
	BaseURL string
	APIKey  string
	Model   string
	hc      *http.Client
}

func NewChat(baseURL, apiKey, model string) *ChatClient {
	return &ChatClient{BaseURL: baseURL, APIKey: apiKey, Model: model, hc: &http.Client{Timeout: 120 * time.Second}}
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
	Stream      bool          `json:"stream"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *ChatClient) Chat(ctx context.Context, system, user string) (string, error) {
	body, _ := json.Marshal(chatRequest{
		Model: c.Model,
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
		Temperature: 0.2,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	resp, err := c.hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("chat API %d: %s", resp.StatusCode, string(data[:min(len(data), 300)]))
	}
	var cr chatResponse
	if err := json.Unmarshal(data, &cr); err != nil {
		return "", fmt.Errorf("chat 响应解析失败: %w", err)
	}
	if cr.Error != nil {
		return "", fmt.Errorf("chat API 错误: %s", cr.Error.Message)
	}
	if len(cr.Choices) == 0 {
		return "", fmt.Errorf("chat 响应无 choices")
	}
	return cr.Choices[0].Message.Content, nil
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

type RerankClient struct {
	BaseURL string
	APIKey  string
	Model   string
	hc      *http.Client
}

func NewRerank(baseURL, apiKey, model string, timeout time.Duration) *RerankClient {
	if baseURL == "" {
		return nil
	}
	return &RerankClient{BaseURL: baseURL, APIKey: apiKey, Model: model, hc: &http.Client{Timeout: timeout}}
}

type rerankRequest struct {
	Model     string   `json:"model"`
	Query     string   `json:"query"`
	Documents []string `json:"documents"`
	TopN      int      `json:"top_n"`
}

type RerankResult struct {
	Index int     `json:"index"`
	Score float64 `json:"relevance_score"`
}

type rerankResponse struct {
	Results []struct {
		Index          int     `json:"index"`
		RelevanceScore float64 `json:"relevance_score"`
	} `json:"results"`
}

// Rerank 返回按相关度降序的 (原下标, 得分)。
func (r *RerankClient) Rerank(ctx context.Context, query string, docs []string, topN int) ([]RerankResult, error) {
	body, _ := json.Marshal(rerankRequest{Model: r.Model, Query: query, Documents: docs, TopN: topN})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.BaseURL+"/rerank", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+r.APIKey)
	resp, err := r.hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("rerank API %d: %s", resp.StatusCode, string(data[:min(len(data), 300)]))
	}
	var rr rerankResponse
	if err := json.Unmarshal(data, &rr); err != nil {
		return nil, fmt.Errorf("rerank 响应解析失败: %w", err)
	}
	out := make([]RerankResult, 0, len(rr.Results))
	for _, item := range rr.Results {
		if item.Index < 0 || item.Index >= len(docs) {
			return nil, fmt.Errorf("rerank 返回下标 %d 越界(共 %d 文档)", item.Index, len(docs))
		}
		out = append(out, RerankResult{Index: item.Index, Score: item.RelevanceScore})
	}
	return out, nil
}
