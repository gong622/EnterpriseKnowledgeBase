package pgvector

import (
	"context"
	"fmt"

	"GopherAI/common/chunker"
	kbmodel "GopherAI/model/knowledge"

	"github.com/cloudwego/eino/components/embedding"
	einoindexer "github.com/cloudwego/eino/components/indexer"
	"github.com/cloudwego/eino/schema"
	"gorm.io/gorm"
)

// Indexer pgvector 版 eino Indexer 组件：
// 将 schema.Document 切片批量向量化并写入 PostgreSQL chunks 表
type Indexer struct {
	db        *gorm.DB
	embedder  embedding.Embedder
	batchSize int
}

type IndexerConfig struct {
	DB        *gorm.DB
	Embedder  embedding.Embedder
	BatchSize int // 向量化批次大小
}

var _ einoindexer.Indexer = (*Indexer)(nil)

func NewIndexer(cfg *IndexerConfig) (*Indexer, error) {
	if cfg.DB == nil {
		return nil, fmt.Errorf("pgvector indexer: db is required")
	}
	if cfg.Embedder == nil {
		return nil, fmt.Errorf("pgvector indexer: embedder is required")
	}
	bs := cfg.BatchSize
	if bs <= 0 {
		bs = 10
	}
	return &Indexer{db: cfg.DB, embedder: cfg.Embedder, batchSize: bs}, nil
}

// Store 实现 eino indexer.Indexer 接口：
// 文档的 Content 为切片文本，MetaData 携带 doc_id/kb_id/chunk_index/page_no/chunk_strategy
func (i *Indexer) Store(ctx context.Context, docs []*schema.Document, _ ...einoindexer.Option) ([]string, error) {
	if len(docs) == 0 {
		return nil, nil
	}
	ids := make([]string, 0, len(docs))
	for start := 0; start < len(docs); start += i.batchSize {
		end := start + i.batchSize
		if end > len(docs) {
			end = len(docs)
		}
		batch := docs[start:end]

		// 1. 批量向量化
		texts := make([]string, len(batch))
		for j, doc := range batch {
			texts[j] = doc.Content
		}
		vectors, err := i.embedder.EmbedStrings(ctx, texts)
		if err != nil {
			return nil, fmt.Errorf("failed to embed batch [%d,%d): %w", start, end, err)
		}
		if len(vectors) != len(batch) {
			return nil, fmt.Errorf("embedder returned %d vectors for %d texts", len(vectors), len(batch))
		}

		// 2. 组装 chunk 行并写入
		rows := make([]*kbmodel.Chunk, 0, len(batch))
		for j, doc := range batch {
			md := doc.MetaData
			row := &kbmodel.Chunk{
				DocID:         metaString(md, "doc_id"),
				KBID:          metaString(md, "kb_id"),
				ChunkIndex:    int(metaInt(md, "chunk_index")),
				Content:       doc.Content,
				Embedding:     FromFloat64(vectors[j]),
				PageNo:        int(metaInt(md, "page_no")),
				ChunkStrategy: metaString(md, "chunk_strategy"),
			}
			rows = append(rows, row)
			ids = append(ids, doc.ID)
		}
		if err := i.db.WithContext(ctx).Create(rows).Error; err != nil {
			return nil, fmt.Errorf("failed to insert chunks: %w", err)
		}
	}
	return ids, nil
}

// StoreChunks 便捷方法：直接对 chunker 输出建 Document 并入库
func (i *Indexer) StoreChunks(ctx context.Context, docID, kbID, strategy string, chunks []chunker.Chunk) (int, error) {
	docs := make([]*schema.Document, 0, len(chunks))
	for _, c := range chunks {
		docs = append(docs, &schema.Document{
			ID:      fmt.Sprintf("%s_%d", docID, c.ChunkIndex),
			Content: c.Content,
			MetaData: map[string]any{
				"doc_id":         docID,
				"kb_id":          kbID,
				"chunk_index":    c.ChunkIndex,
				"page_no":        c.PageNo,
				"chunk_strategy": strategy,
			},
		})
	}
	_, err := i.Store(ctx, docs)
	return len(chunks), err
}

func metaString(md map[string]any, key string) string {
	if v, ok := md[key].(string); ok {
		return v
	}
	return ""
}

func metaInt(md map[string]any, key string) int64 {
	switch v := md[key].(type) {
	case int:
		return int64(v)
	case int64:
		return v
	case int32:
		return int64(v)
	case float64:
		return int64(v)
	}
	return 0
}
