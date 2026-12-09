package config

import (
	"log"

	"github.com/BurntSushi/toml"
)

type MainConfig struct {
	Port    int    `toml:"port"`
	AppName string `toml:"appName"`
	Host    string `toml:"host"`
}

type EmailConfig struct {
	Authcode string `toml:"authcode"`
	Email    string `toml:"email" `
}

type RedisConfig struct {
	RedisPort     int    `toml:"port"`
	RedisDb       int    `toml:"db"`
	RedisHost     string `toml:"host"`
	RedisPassword string `toml:"password"`
}

type MysqlConfig struct {
	MysqlPort         int    `toml:"port"`
	MysqlHost         string `toml:"host"`
	MysqlUser         string `toml:"user"`
	MysqlPassword     string `toml:"password"`
	MysqlDatabaseName string `toml:"databaseName"`
	MysqlCharset      string `toml:"charset"`
}

type JwtConfig struct {
	ExpireDuration int    `toml:"expire_duration"`
	Issuer         string `toml:"issuer"`
	Subject        string `toml:"subject"`
	Key            string `toml:"key"`
}

type Rabbitmq struct {
	RabbitmqPort     int    `toml:"port"`
	RabbitmqHost     string `toml:"host"`
	RabbitmqUsername string `toml:"username"`
	RabbitmqPassword string `toml:"password"`
	RabbitmqVhost    string `toml:"vhost"`
}

type RagModelConfig struct {
	RagEmbeddingModel string `toml:"embeddingModel"`
	RagChatModelName  string `toml:"chatModelName"`
	RagDocDir         string `toml:"docDir"`
	RagBaseUrl        string `toml:"baseUrl"`
	RagDimension      int    `toml:"dimension"`
}

// PostgresConfig 知识库向量库（PostgreSQL + pgvector）连接配置
type PostgresConfig struct {
	PostgresHost     string `toml:"host"`
	PostgresPort     int    `toml:"port"`
	PostgresUser     string `toml:"user"`
	PostgresPassword string `toml:"password"`
	PostgresDatabase string `toml:"databaseName"`
	PostgresSSLMode  string `toml:"sslMode"`
}

// RerankConfig 重排（Rerank）服务配置：阿里 dashscope gte-rerank
type RerankConfig struct {
	RerankModel   string `toml:"model"`
	RerankTopN    int    `toml:"topN"`
	RerankTimeout int    `toml:"timeoutSeconds"`
	// RerankEnabled 为 false 时降级：跳过 rerank，直接使用混合检索 RRF 融合结果
	RerankEnabled bool `toml:"enabled"`
}

// RagPipelineConfig RAG 检索链路参数（切片策略 / 召回倍数 / 融合权重）
type RagPipelineConfig struct {
	// ChunkStrategy: "fixed"（固定窗口+重叠）或 "heading"（按标题/段落切分）
	ChunkStrategy string `toml:"chunkStrategy"`
	// ChunkSize 固定窗口切片的近似字符数（中文场景 1 字符 ≈ 1 token 的粗略估计）
	ChunkSize int `toml:"chunkSize"`
	// ChunkOverlap 相邻切片的重叠字符数
	ChunkOverlap int `toml:"chunkOverlap"`
	// MaxChunkSize heading 策略下超长段落的二次切分阈值
	MaxChunkSize int `toml:"maxChunkSize"`
	// VectorTopK 向量召回数量
	VectorTopK int `toml:"vectorTopK"`
	// KeywordTopK 关键词（MySQL FULLTEXT）召回数量
	KeywordTopK int `toml:"keywordTopK"`
	// FinalTopK 重排后保留的最终引用数量
	FinalTopK int `toml:"finalTopK"`
	// RrfK RRF 融合公式 1/(rrfK+rank) 中的常数
	RrfK int `toml:"rrfK"`
}

type VoiceServiceConfig struct {
	VoiceServiceApiKey    string `toml:"voiceServiceApiKey"`
	VoiceServiceSecretKey string `toml:"voiceServiceSecretKey"`
}

type Config struct {
	EmailConfig        `toml:"emailConfig"`
	RedisConfig        `toml:"redisConfig"`
	MysqlConfig        `toml:"mysqlConfig"`
	JwtConfig          `toml:"jwtConfig"`
	MainConfig         `toml:"mainConfig"`
	Rabbitmq           `toml:"rabbitmqConfig"`
	RagModelConfig     `toml:"ragModelConfig"`
	PostgresConfig     `toml:"postgresConfig"`
	RerankConfig       `toml:"rerankConfig"`
	RagPipelineConfig  `toml:"ragPipelineConfig"`
	VoiceServiceConfig `toml:"voiceServiceConfig"`
}

type RedisKeyConfig struct {
	CaptchaPrefix   string
	IndexName       string
	IndexNamePrefix string
}

var DefaultRedisKeyConfig = RedisKeyConfig{
	CaptchaPrefix:   "captcha:%s",
	IndexName:       "rag_docs:%s:idx",
	IndexNamePrefix: "rag_docs:%s:",
}

var config *Config

// InitConfig 初始化项目配置
func InitConfig() error {
	// 设置配置文件路径（相对于 main.go 所在的目录）
	if _, err := toml.DecodeFile("config/config.toml", config); err != nil {
		log.Fatal(err.Error())
		return err
	}
	applyRagDefaults()
	return nil
}

// applyRagDefaults 为 RAG 链路配置补齐默认值，避免 toml 缺项时出现 0 值
func applyRagDefaults() {
	p := &config.RagPipelineConfig
	if p.ChunkStrategy == "" {
		p.ChunkStrategy = "fixed"
	}
	if p.ChunkSize <= 0 {
		p.ChunkSize = 512
	}
	if p.ChunkOverlap < 0 {
		p.ChunkOverlap = 0
	}
	if p.ChunkOverlap >= p.ChunkSize {
		p.ChunkOverlap = p.ChunkSize / 8
	}
	if p.MaxChunkSize <= 0 {
		p.MaxChunkSize = 1024
	}
	if p.VectorTopK <= 0 {
		p.VectorTopK = 20
	}
	if p.KeywordTopK <= 0 {
		p.KeywordTopK = 20
	}
	if p.FinalTopK <= 0 {
		p.FinalTopK = 5
	}
	if p.RrfK <= 0 {
		p.RrfK = 60
	}
	r := &config.RerankConfig
	if r.RerankModel == "" {
		r.RerankModel = "gte-rerank-v2"
	}
	if r.RerankTopN <= 0 {
		r.RerankTopN = 5
	}
	if r.RerankTimeout <= 0 {
		r.RerankTimeout = 10
	}
	if config.PostgresConfig.PostgresSSLMode == "" {
		config.PostgresConfig.PostgresSSLMode = "disable"
	}
}

func GetConfig() *Config {
	if config == nil {
		config = new(Config)
		_ = InitConfig()
	}
	return config
}
