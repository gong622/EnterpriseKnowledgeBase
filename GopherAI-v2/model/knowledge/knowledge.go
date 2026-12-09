package knowledge

import (
	"time"

	"gorm.io/gorm"
)

// KnowledgeBase 知识库（部门维度的文档集合）
type KnowledgeBase struct {
	ID        string         `gorm:"primaryKey;type:varchar(36)" json:"id"`
	Name      string         `gorm:"type:varchar(100);not null" json:"name"`
	DeptID    int64          `gorm:"not null;default:1" json:"dept_id"` // 阶段3 权限过滤使用
	CreatedBy string         `gorm:"type:varchar(64);index;not null" json:"created_by"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

func (KnowledgeBase) TableName() string { return "knowledge_bases" }

// Document 知识库文档（解析状态机: pending -> parsed / failed）
type Document struct {
	ID            string         `gorm:"primaryKey;type:varchar(36)" json:"id"`
	KBID          string         `gorm:"type:varchar(36);index;not null" json:"kb_id"`
	FileName      string         `gorm:"type:varchar(255);not null" json:"file_name"` // 原始文件名
	StoredName    string         `gorm:"type:varchar(64);not null" json:"stored_name"` // 落盘的 uuid 文件名
	FileType      string         `gorm:"type:varchar(16);not null" json:"file_type"`
	FilePath      string         `gorm:"type:varchar(255);not null" json:"file_path"`
	Status        string         `gorm:"type:varchar(16);not null;default:pending;index" json:"status"`
	PageCount     int            `json:"page_count"`
	ChunkCount    int            `json:"chunk_count"`
	ChunkStrategy string         `gorm:"type:varchar(16)" json:"chunk_strategy"`
	ErrMsg        string         `gorm:"type:text" json:"err_msg,omitempty"`
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	DeletedAt     gorm.DeletedAt `gorm:"index" json:"-"`
}

func (Document) TableName() string { return "documents" }

// 文档状态常量
const (
	DocStatusPending = "pending"
	DocStatusParsing = "parsing"
	DocStatusParsed  = "parsed"
	DocStatusFailed  = "failed"
)

// Chunk 向量切片：检索的最小单元
type Chunk struct {
	ID            int64          `gorm:"primaryKey;autoIncrement" json:"id"`
	DocID         string         `gorm:"type:varchar(36);index:idx_chunks_doc;not null" json:"doc_id"`
	KBID          string         `gorm:"type:varchar(36);index:idx_chunks_kb;not null" json:"kb_id"`
	ChunkIndex    int            `json:"chunk_index"`
	Content       string          `gorm:"type:text;not null" json:"content"`
	Embedding     Vector          `gorm:"column:embedding;type:vector(1024)" json:"-"`
	PageNo        int            `json:"page_no"`
	ChunkStrategy string         `gorm:"type:varchar(16)" json:"chunk_strategy"`
	CreatedAt     time.Time      `json:"created_at"`
}

func (Chunk) TableName() string { return "chunks" }

// DocumentACL 文档级授权：把某个文档额外授权给其他部门可见
type DocumentACL struct {
	ID        int64     `gorm:"primaryKey;autoIncrement" json:"id"`
	DocID     string    `gorm:"type:varchar(36);index:idx_acl_doc;not null" json:"doc_id"`
	DeptID    int64     `gorm:"index:idx_acl_dept;not null" json:"dept_id"`
	CreatedAt time.Time `json:"created_at"`
}

func (DocumentACL) TableName() string { return "document_acl" }

// ParseTask RabbitMQ 异步解析任务的消息体
type ParseTask struct {
	DocID    string `json:"docId"`
	KBID     string `json:"kbId"`
	FilePath string `json:"filePath"`
	Strategy string `json:"strategy"`
}
