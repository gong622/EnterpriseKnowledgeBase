package pgvector

import (
	"context"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/embedding"
	einoretriever "github.com/cloudwego/eino/components/retriever"
	"github.com/cloudwego/eino/schema"
	"gorm.io/gorm"
)

// RetrievalResult 检索命中结果（携带距离/相似度，供 RRF 融合与引用溯源使用）
type RetrievalResult struct {
	ID            int64
	DocID         string
	KBID          string
	ChunkIndex    int
	Content       string
	PageNo        int
	ChunkStrategy string
	Distance      float64 // 余弦距离，越小越相似
	Score         float64 // 1 - distance
}

// Retriever pgvector 版 eino Retriever 组件：余弦距离 KNN 检索
type Retriever struct {
	db       *gorm.DB
	embedder embedding.Embedder
	topK     int
}

type RetrieverConfig struct {
	DB       *gorm.DB
	Embedder embedding.Embedder
	TopK     int
}

var _ einoretriever.Retriever = (*Retriever)(nil)

func NewRetriever(cfg *RetrieverConfig) (*Retriever, error) {
	if cfg.DB == nil {
		return nil, fmt.Errorf("pgvector retriever: db is required")
	}
	if cfg.Embedder == nil {
		return nil, fmt.Errorf("pgvector retriever: embedder is required")
	}
	k := cfg.TopK
	if k <= 0 {
		k = 20
	}
	return &Retriever{db: cfg.DB, embedder: cfg.Embedder, topK: k}, nil
}

// Retrieve 实现 eino retriever.Retriever 接口，返回 schema.Document（MetaData 含 score）
func (r *Retriever) Retrieve(ctx context.Context, query string, _ ...einoretriever.Option) ([]*schema.Document, error) {
	results, err := r.Search(ctx, query)
	if err != nil {
		return nil, err
	}
	docs := make([]*schema.Document, 0, len(results))
	for _, res := range results {
		docs = append(docs, &schema.Document{
			ID:      fmt.Sprintf("%s_%d", res.DocID, res.ChunkIndex),
			Content: res.Content,
			MetaData: map[string]any{
				"chunk_row_id":   res.ID,
				"doc_id":         res.DocID,
				"kb_id":          res.KBID,
				"chunk_index":    res.ChunkIndex,
				"page_no":        res.PageNo,
				"chunk_strategy": res.ChunkStrategy,
				"distance":       res.Distance,
				"score":          res.Score,
				"source":         "pgvector",
			},
		})
	}
	return docs, nil
}

// Search 向量检索：query 向量化后执行 <=> 余弦距离 KNN
func (r *Retriever) Search(ctx context.Context, query string) ([]RetrievalResult, error) {
	vectors, err := r.embedder.EmbedStrings(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("failed to embed query: %w", err)
	}
	if len(vectors) == 0 {
		return nil, fmt.Errorf("embedder returned no vector for query")
	}
	return r.SearchByVector(ctx, FromFloat64(vectors[0]))
}

// SearchInKBs 向量检索并限定知识库范围（权限过滤在召回 SQL 层完成）
// kbIDs 为空表示不过滤（仅限内部/离线评测使用）
func (r *Retriever) SearchInKBs(ctx context.Context, query string, kbIDs []string) ([]RetrievalResult, error) {
	vectors, err := r.embedder.EmbedStrings(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("failed to embed query: %w", err)
	}
	if len(vectors) == 0 {
		return nil, fmt.Errorf("embedder returned no vector for query")
	}
	return r.searchByVectorFiltered(ctx, FromFloat64(vectors[0]), kbIDs, nil, nil)
}

// SearchInScope 向量检索：可见范围 = kb_id IN kbIDs OR doc_id IN docIDs
// 两条件均为空时返回空结果（权限兜底）
func (r *Retriever) SearchInScope(ctx context.Context, query string, kbIDs, docIDs []string) ([]RetrievalResult, error) {
	if len(kbIDs) == 0 && len(docIDs) == 0 {
		return nil, nil
	}
	vectors, err := r.embedder.EmbedStrings(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("failed to embed query: %w", err)
	}
	if len(vectors) == 0 {
		return nil, fmt.Errorf("embedder returned no vector for query")
	}
	return r.searchByVectorFiltered(ctx, FromFloat64(vectors[0]), kbIDs, docIDs, nil)
}

// SearchInScopeStrategies 同 SearchInScope，额外按切片策略过滤（A/B 评测用）
func (r *Retriever) SearchInScopeStrategies(ctx context.Context, query string, kbIDs, docIDs, strategies []string) ([]RetrievalResult, error) {
	if len(kbIDs) == 0 && len(docIDs) == 0 {
		return nil, nil
	}
	vectors, err := r.embedder.EmbedStrings(ctx, []string{query})
	if err != nil {
		return nil, fmt.Errorf("failed to embed query: %w", err)
	}
	if len(vectors) == 0 {
		return nil, fmt.Errorf("embedder returned no vector for query")
	}
	return r.searchByVectorFiltered(ctx, FromFloat64(vectors[0]), kbIDs, docIDs, strategies)
}

// SearchByVector 直接用给定向量检索（评测工具可离线复用）
func (r *Retriever) SearchByVector(ctx context.Context, queryVec Vector) ([]RetrievalResult, error) {
	return r.searchByVectorFiltered(ctx, queryVec, nil, nil, nil)
}

func (r *Retriever) searchByVectorFiltered(ctx context.Context, queryVec Vector, kbIDs, docIDs, strategies []string) ([]RetrievalResult, error) {
	literal := VectorLiteral(queryVec)
	sql := `
SELECT id, doc_id, kb_id, chunk_index, content, page_no, chunk_strategy,
       embedding <=> ?::vector AS distance
FROM chunks`
	// SELECT 中的 ?::vector 占位符对应 literal；
	// ORDER BY 的第二个 literal 与 topK 在 WHERE 条件拼完后统一追加
	args := []any{literal}
	// 权限范围条件（OR 关系）
	permConds := make([]string, 0, 2)
	if len(kbIDs) > 0 {
		permConds = append(permConds, expandIN("kb_id", kbIDs, &args))
	}
	if len(docIDs) > 0 {
		permConds = append(permConds, expandIN("doc_id", docIDs, &args))
	}
	// 策略过滤条件（与权限范围 AND 关系）
	var whereParts []string
	if len(permConds) > 0 {
		whereParts = append(whereParts, "("+strings.Join(permConds, " OR ")+")")
	}
	if len(strategies) > 0 {
		whereParts = append(whereParts, expandIN("chunk_strategy", strategies, &args))
	}
	if len(whereParts) > 0 {
		sql += `
WHERE ` + strings.Join(whereParts, " AND ")
	}
	sql += `
ORDER BY embedding <=> ?::vector
LIMIT ?`
	args = append(args, literal, r.topK)

	var rows []RetrievalResult
	err := r.db.WithContext(ctx).Raw(sql, args...).Scan(&rows).Error
	if err != nil {
		return nil, fmt.Errorf("pgvector knn query failed: %w", err)
	}
	for i := range rows {
		rows[i].Score = 1 - rows[i].Distance
	}
	return rows, nil
}

// expandIN 生成 "col IN (?,?,...)" 片段并按序平铺参数
// gorm Raw 不做 IN slice 展开，必须手动展开占位符（GORM 会把 ? 转写为 $n）
func expandIN(col string, values []string, args *[]any) string {
	if len(values) == 0 {
		return "1 = 0"
	}
	var sb strings.Builder
	sb.WriteString(col)
	sb.WriteString(" IN (")
	for i, v := range values {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteByte('?')
		*args = append(*args, v)
	}
	sb.WriteByte(')')
	return sb.String()
}
