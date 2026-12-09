package postgres

import (
	"GopherAI/config"
	"GopherAI/model/knowledge"
	"fmt"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// DB 知识库专用 PostgreSQL 连接（pgvector 向量库）
// 与 MySQL 业务库（common/mysql）并存，职责分离：
// MySQL 存用户/会话/消息等业务数据，PostgreSQL 存知识库/文档/向量切片
var DB *gorm.DB

func InitPostgres() error {
	c := config.GetConfig()
	dsn := fmt.Sprintf(
		"host=%s port=%d user=%s password=%s dbname=%s sslmode=%s",
		c.PostgresHost, c.PostgresPort, c.PostgresUser, c.PostgresPassword, c.PostgresDatabase, c.PostgresSSLMode,
	)

	var log logger.Interface
	if gin.Mode() == "debug" {
		log = logger.Default.LogMode(logger.Info)
	} else {
		log = logger.Default
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: log,
	})
	if err != nil {
		return fmt.Errorf("failed to connect postgres: %w", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		return err
	}
	sqlDB.SetMaxIdleConns(5)
	sqlDB.SetMaxOpenConns(50)
	sqlDB.SetConnMaxLifetime(time.Hour)

	DB = db

	// pgvector 扩展（幂等）
	if err := DB.Exec("CREATE EXTENSION IF NOT EXISTS vector").Error; err != nil {
		return fmt.Errorf("failed to create vector extension: %w", err)
	}

	return migration()
}

func migration() error {
	return DB.AutoMigrate(
		new(knowledge.KnowledgeBase),
		new(knowledge.Document),
		new(knowledge.Chunk),
		new(knowledge.DocumentACL),
	)
}
