package rerank

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"time"

	"GopherAI/config"
)

// Result 重排返回的单条结果
type Result struct {
	Index  int     `json:"index"`          // 输入文档下标
	Score  float64 `json:"relevance_score"` // 相关性得分
}

// Reranker dashscope 文本重排客户端（gte-rerank 系列模型）
type Reranker struct {
	model   string
	topN    int
	timeout time.Duration
	apiKey  string
}

// NewDashscopeReranker 从配置创建重排客户端；apiKey 取环境变量 OPENAI_API_KEY
func NewDashscopeReranker() *Reranker {
	cfg := config.GetConfig()
	return &Reranker{
		model:   cfg.RerankConfig.RerankModel,
		topN:    cfg.RerankConfig.RerankTopN,
		timeout: time.Duration(cfg.RerankConfig.RerankTimeout) * time.Second,
		apiKey:  os.Getenv("OPENAI_API_KEY"),
	}
}

const dashscopeRerankURL = "https://dashscope.aliyuncs.com/api/v1/services/rerank/text-rerank/text-rerank"

type rerankRequest struct {
	Model      string `json:"model"`
	Input      struct {
		Query     string   `json:"query"`
		Documents []string `json:"documents"`
	} `json:"input"`
	Parameters struct {
		TopN            int  `json:"top_n"`
		ReturnDocuments bool `json:"return_documents"`
	} `json:"parameters"`
}

type rerankResponse struct {
	Output struct {
		Results []Result `json:"results"`
	} `json:"output"`
	StatusCode int    `json:"status_code"`
	Message    string `json:"message"`
}

// Rerank 对文档列表按与 query 的相关性重排，返回排序后的下标与得分
func (r *Reranker) Rerank(ctx context.Context, query string, documents []string) ([]Result, error) {
	if r.apiKey == "" {
		return nil, fmt.Errorf("rerank: OPENAI_API_KEY not set")
	}
	if len(documents) == 0 {
		return nil, nil
	}
	req := rerankRequest{Model: r.model}
	req.Input.Query = query
	req.Input.Documents = documents
	req.Parameters.TopN = r.topN
	req.Parameters.ReturnDocuments = false

	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, dashscopeRerankURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+r.apiKey)

	client := &http.Client{Timeout: r.timeout}
	resp, err := client.Do(httpReq)
	if err != nil {
		return nil, fmt.Errorf("rerank request failed: %w", err)
	}
	defer resp.Body.Close()

	var out rerankResponse
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("rerank decode response failed: %w", err)
	}
	if out.StatusCode != 0 && out.StatusCode != 200 {
		return nil, fmt.Errorf("rerank api error: status=%d msg=%s", out.StatusCode, out.Message)
	}
	return out.Output.Results, nil
}
