package model

// ChunkKeywordIndex 关键词检索镜像表（MySQL，FULLTEXT ngram 中文分词）
// 向量数据存于 PostgreSQL chunks 表；关键词召回走 MySQL 全文索引，两路结果做 RRF 融合
type ChunkKeywordIndex struct {
	ChunkRowID    int64  `gorm:"primaryKey" json:"chunk_row_id"` // 对应 PG chunks.id，非自增
	DocID         string `gorm:"type:varchar(36);index;not null" json:"doc_id"`
	KBID          string `gorm:"type:varchar(36);index;not null" json:"kb_id"`
	ChunkIndex    int    `json:"chunk_index"`
	PageNo        int    `json:"page_no"`
	ChunkStrategy string `gorm:"type:varchar(16)" json:"chunk_strategy"`
	Content       string `gorm:"type:text;not null" json:"content"`
}

func (ChunkKeywordIndex) TableName() string { return "chunk_keyword_index" }
