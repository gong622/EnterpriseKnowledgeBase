package model

import (
	"time"
)

type Message struct {
	ID        uint      `gorm:"primaryKey;autoIncrement" json:"id"`
	SessionID string    `gorm:"index;not null;type:varchar(36)" json:"session_id"`
	UserName  string    `gorm:"type:varchar(20)" json:"username"`
	Content   string    `gorm:"type:text" json:"content"`
	IsUser    bool      `gorm:"not null;" json:"is_user"`
	Citations string    `gorm:"type:text" json:"citations"` // AI 回答使用的引用溯源（JSON 数组字符串，留痕审计）
	CreatedAt time.Time `json:"created_at"`
}

type History struct {
	IsUser    bool   `json:"is_user"`
	Content   string `json:"content"`
	Citations string `json:"citations,omitempty"` // 引用溯源 JSON 字符串
}
