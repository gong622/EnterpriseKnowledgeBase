package model

import (
	"time"

	"gorm.io/gorm"
)

// 用户角色常量
const (
	RoleAdmin  = "admin"  // 可见全部知识库与文档
	RoleMember = "member" // 仅见本部门知识库 + 文档级 ACL 授权
)

type User struct {
	ID        int64          `gorm:"primaryKey" json:"id"`
	Name      string         `gorm:"type:varchar(50)" json:"name"`
	Email     string         `gorm:"type:varchar(100);index" json:"email"`
	Username  string         `gorm:"type:varchar(50);uniqueIndex" json:"username"` // 唯一索引
	Password  string         `gorm:"type:varchar(255)" json:"-"`                   // 不返回给前端
	DeptID    int64          `gorm:"not null;default:1" json:"dept_id"`            // 所属部门（权限过滤维度）
	Role      string         `gorm:"type:varchar(16);not null;default:member" json:"role"` // admin / member
	CreatedAt time.Time      `json:"created_at"`                                   // 自动时间戳
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"` // 支持软删除
}
