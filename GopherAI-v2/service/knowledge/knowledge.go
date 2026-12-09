package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"os"
	"path/filepath"
	"strings"

	"GopherAI/common/chunker"
	"GopherAI/common/mysql"
	"GopherAI/common/parser"
	"GopherAI/common/pgvector"
	"GopherAI/common/postgres"
	"GopherAI/common/rag"
	"GopherAI/common/rabbitmq"
	"GopherAI/config"
	"GopherAI/model"
	kbmodel "GopherAI/model/knowledge"
	"GopherAI/utils"

	"github.com/streadway/amqp"
	"gorm.io/gorm"
)

// ParseQueueName 文档异步解析队列
const ParseQueueName = "kb_doc_parse"

// ================ 知识库 CRUD ================

// getUserOrAdmin 读取用户信息，用于部门/角色判断；查询失败按普通 member 处理
func getUserOrAdmin(username string) *model.User {
	u, err := mysql.GetUserByUsername(username)
	if err != nil || u == nil {
		return nil
	}
	return u
}

func isUserAdmin(u *model.User) bool {
	return u != nil && u.Role == model.RoleAdmin
}

func CreateKnowledgeBase(name, username string) (*kbmodel.KnowledgeBase, error) {
	if strings.TrimSpace(name) == "" {
		return nil, fmt.Errorf("知识库名称不能为空")
	}
	// 知识库归属创建者所在部门（权限过滤的依据）
	deptID := int64(1)
	if u := getUserOrAdmin(username); u != nil {
		deptID = u.DeptID
	}
	kb := &kbmodel.KnowledgeBase{
		ID:        utils.GenerateUUID(),
		Name:      name,
		DeptID:    deptID,
		CreatedBy: username,
	}
	if err := postgres.DB.Create(kb).Error; err != nil {
		return nil, err
	}
	return kb, nil
}

// ListKnowledgeBases 可见知识库：自己创建的 + 本部门的（admin 全部）
func ListKnowledgeBases(username string) ([]kbmodel.KnowledgeBase, error) {
	u := getUserOrAdmin(username)
	var kbs []kbmodel.KnowledgeBase
	if isUserAdmin(u) {
		err := postgres.DB.Order("created_at DESC").Find(&kbs).Error
		return kbs, err
	}
	deptID := int64(1)
	if u != nil {
		deptID = u.DeptID
	}
	err := postgres.DB.Where("created_by = ? OR dept_id = ?", username, deptID).
		Order("created_at DESC").Find(&kbs).Error
	return kbs, err
}

// getOwnedKB 校验知识库存在且当前用户有权访问（创建者或同部门；admin 全部）
func getOwnedKB(kbID, username string) (*kbmodel.KnowledgeBase, error) {
	u := getUserOrAdmin(username)
	kb := new(kbmodel.KnowledgeBase)
	q := postgres.DB.Where("id = ?", kbID)
	if !isUserAdmin(u) {
		deptID := int64(1)
		if u != nil {
			deptID = u.DeptID
		}
		q = q.Where("created_by = ? OR dept_id = ?", username, deptID)
	}
	if err := q.First(kb).Error; err != nil {
		return nil, fmt.Errorf("知识库不存在或无权访问")
	}
	return kb, nil
}

func DeleteKnowledgeBase(kbID, username string) error {
	kb, err := getOwnedKB(kbID, username)
	if err != nil {
		return err
	}
	// 删除该库下所有文档（文件 + chunks + 行）
	var docs []kbmodel.Document
	if err := postgres.DB.Where("kb_id = ?", kb.ID).Find(&docs).Error; err != nil {
		return err
	}
	for _, doc := range docs {
		removeDocArtifacts(doc.ID, doc.FilePath)
	}
	if err := postgres.DB.Where("kb_id = ?", kb.ID).Delete(&kbmodel.Document{}).Error; err != nil {
		return err
	}
	if err := postgres.DB.Where("kb_id = ?", kb.ID).Delete(&kbmodel.Chunk{}).Error; err != nil {
		return err
	}
	return postgres.DB.Delete(kb).Error
}

// ================ 文档管理 ================

// validateKbFile 知识库文档支持的扩展名
func validateKbFile(file *multipart.FileHeader) error {
	ext := strings.ToLower(filepath.Ext(file.Filename))
	if !parser.SupportedExts[ext] {
		return fmt.Errorf("文件类型不正确，支持 .md/.txt/.pdf/.docx，当前扩展名: %s", ext)
	}
	return nil
}

// UploadDocument 保存文件 -> 建 Document(pending) -> 发布异步解析任务
func UploadDocument(username, kbID string, file *multipart.FileHeader) (*kbmodel.Document, error) {
	kb, err := getOwnedKB(kbID, username)
	if err != nil {
		return nil, err
	}
	if err := validateKbFile(file); err != nil {
		return nil, err
	}

	// 落盘：uploads/<username>/<kbID>/<uuid>.<ext>
	dir := filepath.Join("uploads", username, kb.ID)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, fmt.Errorf("failed to create dir: %w", err)
	}
	ext := strings.ToLower(filepath.Ext(file.Filename))
	storedName := utils.GenerateUUID() + ext
	dstPath := filepath.Join(dir, storedName)

	src, err := file.Open()
	if err != nil {
		return nil, fmt.Errorf("failed to open upload: %w", err)
	}
	defer src.Close()
	dst, err := os.Create(dstPath)
	if err != nil {
		return nil, fmt.Errorf("failed to save upload: %w", err)
	}
	defer dst.Close()
	if _, err := io.Copy(dst, src); err != nil {
		return nil, fmt.Errorf("failed to write upload: %w", err)
	}

	pipeline := pipelineConfig()
	doc := &kbmodel.Document{
		ID:            utils.GenerateUUID(),
		KBID:          kb.ID,
		FileName:      file.Filename,
		StoredName:    storedName,
		FileType:      strings.TrimPrefix(ext, "."),
		FilePath:      dstPath,
		Status:        kbmodel.DocStatusPending,
		ChunkStrategy: string(pipeline.Strategy),
	}
	if err := postgres.DB.Create(doc).Error; err != nil {
		_ = os.Remove(dstPath)
		return nil, err
	}

	// 发布异步解析任务
	task := kbmodel.ParseTask{DocID: doc.ID, KBID: kb.ID, FilePath: dstPath, Strategy: string(pipeline.Strategy)}
	if err := publishParseTask(task); err != nil {
		log.Printf("[knowledge] publish parse task failed: %v", err)
		postgres.DB.Model(doc).Updates(map[string]any{"status": kbmodel.DocStatusFailed, "err_msg": "publish parse task failed"})
		return nil, fmt.Errorf("解析任务发布失败: %w", err)
	}
	return doc, nil
}

func ListDocuments(kbID, username string) ([]kbmodel.Document, error) {
	if _, err := getOwnedKB(kbID, username); err != nil {
		return nil, err
	}
	var docs []kbmodel.Document
	err := postgres.DB.Where("kb_id = ?", kbID).Order("created_at DESC").Find(&docs).Error
	return docs, err
}

func GetDocument(kbID, docID, username string) (*kbmodel.Document, error) {
	if _, err := getOwnedKB(kbID, username); err != nil {
		return nil, err
	}
	doc := new(kbmodel.Document)
	if err := postgres.DB.Where("id = ? AND kb_id = ?", docID, kbID).First(doc).Error; err != nil {
		return nil, fmt.Errorf("文档不存在")
	}
	return doc, nil
}

func DeleteDocument(kbID, docID, username string) error {
	if _, err := getOwnedKB(kbID, username); err != nil {
		return err
	}
	doc := new(kbmodel.Document)
	if err := postgres.DB.Where("id = ? AND kb_id = ?", docID, kbID).First(doc).Error; err != nil {
		return fmt.Errorf("文档不存在")
	}
	removeDocArtifacts(doc.ID, doc.FilePath)
	if err := postgres.DB.Where("doc_id = ?", doc.ID).Delete(&kbmodel.Chunk{}).Error; err != nil {
		return err
	}
	return postgres.DB.Delete(doc).Error
}

// removeDocArtifacts 删除文档的切片（PG + MySQL 镜像）与文件
func removeDocArtifacts(docID, filePath string) {
	if err := postgres.DB.Where("doc_id = ?", docID).Delete(&kbmodel.Chunk{}).Error; err != nil {
		log.Printf("[knowledge] delete chunks of doc %s failed: %v", docID, err)
	}
	if err := mysql.DB.Where("doc_id = ?", docID).Delete(&model.ChunkKeywordIndex{}).Error; err != nil {
		log.Printf("[knowledge] delete keyword index of doc %s failed: %v", docID, err)
	}
	if filePath != "" {
		if err := os.Remove(filePath); err != nil && !os.IsNotExist(err) {
			log.Printf("[knowledge] remove file %s failed: %v", filePath, err)
		}
	}
}

// ================ 文档级 ACL（跨部门授权） ================

// SetDocumentACL 覆盖式设置文档的跨部门授权（deptIDs 传空表示清除全部授权），返回最终授权部门
func SetDocumentACL(kbID, docID, username string, deptIDs []int64) ([]int64, error) {
	if _, err := getOwnedKB(kbID, username); err != nil {
		return nil, err
	}
	doc := new(kbmodel.Document)
	if err := postgres.DB.Where("id = ? AND kb_id = ?", docID, kbID).First(doc).Error; err != nil {
		return nil, fmt.Errorf("文档不存在")
	}
	if err := postgres.DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("doc_id = ?", docID).Delete(&kbmodel.DocumentACL{}).Error; err != nil {
			return err
		}
		if len(deptIDs) == 0 {
			return nil
		}
		rows := make([]*kbmodel.DocumentACL, 0, len(deptIDs))
		for _, dept := range deptIDs {
			rows = append(rows, &kbmodel.DocumentACL{DocID: docID, DeptID: dept})
		}
		return tx.Create(rows).Error
	}); err != nil {
		return nil, err
	}
	return GetDocumentACL(kbID, docID, username)
}

// GetDocumentACL 查询文档当前的授权部门
func GetDocumentACL(kbID, docID, username string) ([]int64, error) {
	if _, err := getOwnedKB(kbID, username); err != nil {
		return nil, err
	}
	var acls []kbmodel.DocumentACL
	if err := postgres.DB.Where("doc_id = ?", docID).Find(&acls).Error; err != nil {
		return nil, err
	}
	deptIDs := make([]int64, 0, len(acls))
	for _, a := range acls {
		deptIDs = append(deptIDs, a.DeptID)
	}
	return deptIDs, nil
}

// ================ 异步解析消费者 ================

func publishParseTask(task kbmodel.ParseTask) error {
	body, err := json.Marshal(task)
	if err != nil {
		return err
	}
	mq := rabbitmq.NewWorkRabbitMQ(ParseQueueName)
	defer mq.Destroy()
	return mq.Publish(body)
}

// StartParseConsumer 启动文档解析消费者（在 main 中 rabbitmq 初始化之后调用）
func StartParseConsumer() {
	mq := rabbitmq.NewWorkRabbitMQ(ParseQueueName)
	go func() {
		log.Printf("[knowledge] parse consumer started on queue %s", ParseQueueName)
		mq.Consume(handleParseDelivery)
	}()
}

func handleParseDelivery(msg *amqp.Delivery) error {
	var task kbmodel.ParseTask
	if err := json.Unmarshal(msg.Body, &task); err != nil {
		log.Printf("[knowledge] invalid parse task: %v", err)
		return nil // 消息格式错误，丢弃（auto-ack）
	}
	if err := processParseTask(context.Background(), &task); err != nil {
		log.Printf("[knowledge] parse doc %s failed: %v", task.DocID, err)
		postgres.DB.Model(&kbmodel.Document{}).Where("id = ?", task.DocID).
			Updates(map[string]any{"status": kbmodel.DocStatusFailed, "err_msg": err.Error()})
	}
	return nil
}

// IngestFile 解析 -> 切片 -> 入库（PG chunks 向量 + MySQL 关键词镜像）
// 供异步解析消费者与评测工具复用；幂等（入库前清旧数据）。
// docID 为文档行主键：消费者与评测都会先建好 Document 行再调本函数；
// OPENAI_API_KEY 未设置时降级：跳过向量化，仅写关键词镜像（评测纯关键词模式可用）。
func IngestFile(ctx context.Context, docID, kbID, fileName, filePath, strategy string) (pageCount int, chunkCount int, err error) {
	if docID == "" {
		return 0, 0, fmt.Errorf("docID is required")
	}
	row := kbmodel.Document{ID: docID, KBID: kbID, FileName: fileName, ChunkStrategy: strategy}

	// 1. 解析
	parsed, perr := parser.ParseFile(filePath)
	if perr != nil {
		return 0, 0, fmt.Errorf("parse failed: %w", perr)
	}

	// 2. 切片
	pages := make([]chunker.Page, len(parsed.Pages))
	for i, p := range parsed.Pages {
		pages[i] = chunker.Page{PageNo: p.PageNo, Text: p.Text}
	}
	cfg := pipelineConfig()
	if strategy != "" {
		cfg.Strategy = chunker.Strategy(strategy)
	}
	chunks := chunker.ChunkPages(pages, cfg)
	if len(chunks) == 0 {
		return parsed.PageCount, 0, fmt.Errorf("no chunks generated")
	}
	row.ChunkStrategy = string(cfg.Strategy)

	// 3. 清旧数据保证幂等
	if err := postgres.DB.Where("doc_id = ?", docID).Delete(&kbmodel.Chunk{}).Error; err != nil {
		return parsed.PageCount, 0, err
	}
	if err := mysql.DB.Where("doc_id = ?", docID).Delete(&model.ChunkKeywordIndex{}).Error; err != nil {
		return parsed.PageCount, 0, err
	}

	// 4. 向量化 + 写 PG chunks（有 Key 时）
	hasKey := os.Getenv("OPENAI_API_KEY") != ""
	if hasKey {
		embedder, err := rag.NewArkEmbedder(ctx)
		if err != nil {
			return parsed.PageCount, 0, fmt.Errorf("create embedder failed: %w", err)
		}
		indexer, err := pgvector.NewIndexer(&pgvector.IndexerConfig{
			DB:        postgres.DB,
			Embedder:  embedder,
			BatchSize: 10,
		})
		if err != nil {
			return parsed.PageCount, 0, fmt.Errorf("create indexer failed: %w", err)
		}
		if _, err := indexer.StoreChunks(ctx, docID, kbID, string(cfg.Strategy), chunks); err != nil {
			return parsed.PageCount, 0, fmt.Errorf("store chunks failed: %w", err)
		}
	} else {
		log.Printf("[knowledge] OPENAI_API_KEY not set, skip vector indexing for %s (keyword only)", fileName)
	}

	// 5. 写 MySQL 关键词镜像（无 Key 时 ChunkRowID 走自增，仅服务关键词检索）
	if err := syncKeywordIndex(&row, chunks, !hasKey); err != nil {
		return parsed.PageCount, len(chunks), fmt.Errorf("sync keyword index failed: %w", err)
	}
	return parsed.PageCount, len(chunks), nil
}

// processParseTask 解析 -> 切片 -> 向量化 -> 入库 -> 更新状态
func processParseTask(ctx context.Context, task *kbmodel.ParseTask) error {
	doc := new(kbmodel.Document)
	if err := postgres.DB.Where("id = ?", task.DocID).First(doc).Error; err != nil {
		return fmt.Errorf("document %s not found", task.DocID)
	}
	postgres.DB.Model(doc).Update("status", kbmodel.DocStatusParsing)

	pageCount, chunkCount, err := IngestFile(ctx, doc.ID, doc.KBID, doc.FileName, task.FilePath, task.Strategy)
	if err != nil {
		return err
	}

	// 更新文档状态
	return postgres.DB.Model(doc).Updates(map[string]any{
		"status":         kbmodel.DocStatusParsed,
		"page_count":     pageCount,
		"chunk_count":    chunkCount,
		"chunk_strategy": task.Strategy,
		"err_msg":        "",
	}).Error
}

// syncKeywordIndex 将切片同步到 MySQL 关键词镜像表（幂等）
// autoID=false 时以 PG chunks.id 作为镜像主键（两库可按 chunk_row_id 关联）；
// autoID=true（纯关键词模式）时主键走 MySQL 自增
func syncKeywordIndex(doc *kbmodel.Document, chunks []chunker.Chunk, autoID bool) error {
	if err := mysql.DB.Where("doc_id = ?", doc.ID).Delete(&model.ChunkKeywordIndex{}).Error; err != nil {
		return err
	}
	idByIndex := make(map[int]int64)
	if !autoID && doc.ID != "" {
		// 取 PG chunks.id 作为镜像表主键，保证两库可按 chunk_row_id 关联
		var pgChunks []kbmodel.Chunk
		if err := postgres.DB.Select("id, doc_id, chunk_index").
			Where("doc_id = ?", doc.ID).Order("chunk_index ASC").Find(&pgChunks).Error; err != nil {
			return err
		}
		for _, c := range pgChunks {
			idByIndex[c.ChunkIndex] = c.ID
		}
	}

	rows := make([]*model.ChunkKeywordIndex, 0, len(chunks))
	for _, c := range chunks {
		rows = append(rows, &model.ChunkKeywordIndex{
			ChunkRowID:    idByIndex[c.ChunkIndex],
			DocID:         doc.ID,
			KBID:          doc.KBID,
			ChunkIndex:    c.ChunkIndex,
			PageNo:        c.PageNo,
			ChunkStrategy: doc.ChunkStrategy,
			Content:       c.Content,
		})
	}
	if len(rows) == 0 {
		return nil
	}
	return mysql.DB.Create(rows).Error
}

// pipelineConfig 从全局配置读切片参数
func pipelineConfig() chunker.Options {
	c := config.GetConfig()
	return chunker.Options{
		Strategy:     chunker.Strategy(c.RagPipelineConfig.ChunkStrategy),
		ChunkSize:    c.RagPipelineConfig.ChunkSize,
		Overlap:      c.RagPipelineConfig.ChunkOverlap,
		MaxChunkSize: c.RagPipelineConfig.MaxChunkSize,
	}
}
