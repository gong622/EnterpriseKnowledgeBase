package rag

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"

	"GopherAI/common/mysql"
	"GopherAI/common/pgvector"
	"GopherAI/common/postgres"
	"GopherAI/common/rerank"
	"GopherAI/config"
	"GopherAI/model"
	kbmodel "GopherAI/model/knowledge"

	"github.com/cloudwego/eino/components/embedding"
)

// Citation 引用溯源信息：随 SSE citation 事件下发，也用于构建带编号的 Prompt
type Citation struct {
	Index      int     `json:"index"`       // 引用编号 [1]..[n]
	ChunkRowID int64   `json:"chunkRowId"`  // PG chunks.id
	DocID      string  `json:"docId"`
	KBID       string  `json:"kbId"`
	FileName   string  `json:"fileName"`
	ChunkIndex int     `json:"chunkIndex"`
	PageNo     int     `json:"pageNo"`
	Score      float64 `json:"score"`       // 最终排序得分（rerank 或 RRF）
	Source     string  `json:"source"`      // vector / keyword / fused
	Content    string  `json:"content"`     // 切片原文
}

// Pipeline 混合检索管道：
// pgvector 向量召回 + MySQL FULLTEXT(ngram) 关键词召回 -> RRF 融合 -> rerank 精排
type Pipeline struct {
	vectorTopK  int
	keywordTopK int
	finalTopK   int
	rrfK        int
	embedder    embedding.Embedder
	retriever   *pgvector.Retriever
	reranker    *rerank.Reranker // nil 表示 rerank 关闭（降级）
}

// NewPipeline 创建检索管道（embedder 与检索器按配置初始化）
func NewPipeline(ctx context.Context) (*Pipeline, error) {
	cfg := config.GetConfig()
	return newPipelineWithRerank(ctx, cfg.RerankConfig.RerankEnabled)
}

// NewPipelineOpts 创建检索管道并显式指定是否启用 rerank（评测工具用于 A/B 控制变量）
func NewPipelineOpts(ctx context.Context, rerankEnabled bool) (*Pipeline, error) {
	return newPipelineWithRerank(ctx, rerankEnabled)
}

func newPipelineWithRerank(ctx context.Context, rerankEnabled bool) (*Pipeline, error) {
	cfg := config.GetConfig()
	embedder, err := NewArkEmbedder(ctx)
	if err != nil {
		return nil, err
	}
	retriever, err := pgvector.NewRetriever(&pgvector.RetrieverConfig{
		DB:       postgres.DB,
		Embedder: embedder,
		TopK:     cfg.RagPipelineConfig.VectorTopK,
	})
	if err != nil {
		return nil, err
	}
	p := &Pipeline{
		vectorTopK:  cfg.RagPipelineConfig.VectorTopK,
		keywordTopK: cfg.RagPipelineConfig.KeywordTopK,
		finalTopK:   cfg.RagPipelineConfig.FinalTopK,
		rrfK:        cfg.RagPipelineConfig.RrfK,
		embedder:    embedder,
		retriever:   retriever,
	}
	if rerankEnabled {
		p.reranker = rerank.NewDashscopeReranker()
	}
	return p, nil
}

// VisibleScope 用户检索可见范围
// KBIDs: 可见知识库（本部门知识库，admin 为全部）
// DocIDs: 文档级 ACL 额外授权的文档（可跨部门）
type VisibleScope struct {
	KBIDs  []string
	DocIDs []string
}

// Empty 是否无任何可见范围
func (s VisibleScope) Empty() bool {
	return len(s.KBIDs) == 0 && len(s.DocIDs) == 0
}

// UserVisibleScope 计算用户检索可见范围（权限过滤在召回 SQL 层完成）
// member: 本部门(dept_id)知识库 + document_acl 授权文档；admin: 全部
func UserVisibleScope(username string) (VisibleScope, error) {
	var u model.User
	if err := mysql.DB.Where("username = ?", username).First(&u).Error; err != nil {
		return VisibleScope{}, err
	}

	if u.Role == model.RoleAdmin {
		var allKbs []kbmodel.KnowledgeBase
		if err := postgres.DB.Select("id").Find(&allKbs).Error; err != nil {
			return VisibleScope{}, err
		}
		scope := VisibleScope{}
		for _, kb := range allKbs {
			scope.KBIDs = append(scope.KBIDs, kb.ID)
		}
		return scope, nil
	}

	// member：本部门知识库
	var kbs []kbmodel.KnowledgeBase
	if err := postgres.DB.Select("id").Where("dept_id = ?", u.DeptID).Find(&kbs).Error; err != nil {
		return VisibleScope{}, err
	}
	scope := VisibleScope{}
	for _, kb := range kbs {
		scope.KBIDs = append(scope.KBIDs, kb.ID)
	}
	// 文档级 ACL 授权
	var acls []kbmodel.DocumentACL
	if err := postgres.DB.Select("doc_id").Where("dept_id = ?", u.DeptID).Find(&acls).Error; err != nil {
		return VisibleScope{}, err
	}
	for _, a := range acls {
		scope.DocIDs = append(scope.DocIDs, a.DocID)
	}
	return scope, nil
}

// RetrieveOptions 检索选项
type RetrieveOptions struct {
	Scope      VisibleScope
	Strategies []string // 切片策略过滤（A/B 评测用）；空=全部
}

// Retrieve 执行混合检索，返回按最终得分排序的引用列表
// scope 为检索可见范围（权限过滤在两路召回的 SQL 层完成）
func (p *Pipeline) Retrieve(ctx context.Context, query string, scope VisibleScope) ([]Citation, error) {
	return p.RetrieveWithOpts(ctx, query, RetrieveOptions{Scope: scope})
}

// RetrieveWithOpts 带选项的混合检索
func (p *Pipeline) RetrieveWithOpts(ctx context.Context, query string, opts RetrieveOptions) ([]Citation, error) {
	scope := opts.Scope
	if scope.Empty() {
		return nil, nil
	}

	// 1. 双路召回（均带权限过滤与策略过滤）
	vectorResults, err := p.retriever.SearchInScopeStrategies(ctx, query, scope.KBIDs, scope.DocIDs, opts.Strategies)
	if err != nil {
		return nil, fmt.Errorf("vector retrieval failed: %w", err)
	}
	keywordResults, kerr := p.searchKeyword(ctx, query, opts)
	if kerr != nil {
		// 关键词召回失败不阻断链路：降级为纯向量检索
		log.Printf("[pipeline] keyword retrieval failed, fallback to vector only: %v", kerr)
		keywordResults = nil
	}

	// 2. RRF 融合
	fused := p.fuseRRF(vectorResults, keywordResults)
	if len(fused) == 0 {
		return nil, nil
	}

	// 3. rerank 精排（失败/关闭时降级使用 RRF 结果）
	fused = p.applyRerank(ctx, query, fused)

	// 4. 取 TopK 并补全文档名
	topN := fused
	if len(topN) > p.finalTopK {
		topN = topN[:p.finalTopK]
	}
	citations, err := p.decorate(ctx, topN)
	if err != nil {
		return nil, err
	}
	return citations, nil
}

// KeywordHit 关键词召回结果
type KeywordHit struct {
	ChunkRowID    int64
	DocID         string
	KBID          string
	ChunkIndex    int
	PageNo        int
	ChunkStrategy string
	Content       string
	Score         float64
}

// searchKeyword MySQL FULLTEXT(ngram) 关键词召回（NATURAL LANGUAGE MODE）
// 权限条件与向量召回一致：kb_id IN 可见库 OR doc_id IN ACL 文档
func (p *Pipeline) searchKeyword(ctx context.Context, query string, opts RetrieveOptions) ([]KeywordHit, error) {
	if strings.TrimSpace(query) == "" {
		return nil, nil
	}
	scope := opts.Scope
	args := []any{query, query}
	sql := `
SELECT chunk_row_id, doc_id, kb_id, chunk_index, page_no, chunk_strategy, content,
       MATCH(content) AGAINST(? IN NATURAL LANGUAGE MODE) AS score
FROM chunk_keyword_index
WHERE MATCH(content) AGAINST(? IN NATURAL LANGUAGE MODE)`
	sql += permFilterSQL(scope, "kb_id", "doc_id", &args)
	if len(opts.Strategies) > 0 {
		sql += ` AND ` + expandINSQL("chunk_strategy", opts.Strategies, &args)
	}
	sql += ` ORDER BY score DESC LIMIT ?`
	args = append(args, p.keywordTopK)

	var hits []KeywordHit
	if err := mysql.DB.WithContext(ctx).Raw(sql, args...).Scan(&hits).Error; err != nil {
		return nil, err
	}
	return hits, nil
}

// permFilterSQL 生成召回层权限过滤 SQL 片段：kb_id IN (?,?,...) OR doc_id IN (?,?,...)
// 值全部走参数绑定；gorm Raw 不展开 IN slice，需手动生成占位符
func permFilterSQL(scope VisibleScope, kbCol, docCol string, args *[]any) string {
	conds := make([]string, 0, 2)
	if len(scope.KBIDs) > 0 {
		conds = append(conds, expandINSQL(kbCol, scope.KBIDs, args))
	}
	if len(scope.DocIDs) > 0 {
		conds = append(conds, expandINSQL(docCol, scope.DocIDs, args))
	}
	if len(conds) == 0 {
		// 无可见范围：给恒假条件，保证不返回任何数据
		return ` AND 1 = 0`
	}
	return ` AND (` + strings.Join(conds, " OR ") + `)`
}

// expandINSQL 生成 "col IN (?,?,...)" 并按序追加参数
func expandINSQL(col string, values []string, args *[]any) string {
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

// fusedHit RRF 融合后的候选
type fusedHit struct {
	KeywordHit
	VectorScore float64
	VectorRank  int
	KeywordRank int
	RRFScore    float64
	FinalScore  float64
	Source      string
}

// fuseRRF Reciprocal Rank Fusion：score = Σ 1/(k + rank)
func (p *Pipeline) fuseRRF(vectorResults []pgvector.RetrievalResult, keywordResults []KeywordHit) []fusedHit {
	m := make(map[int64]*fusedHit) // key: chunk_row_id
	addVector := func(rank int, r pgvector.RetrievalResult) {
		h, ok := m[r.ID]
		if !ok {
			h = &fusedHit{KeywordHit: KeywordHit{
				ChunkRowID: r.ID, DocID: r.DocID, KBID: r.KBID,
				ChunkIndex: r.ChunkIndex, PageNo: r.PageNo,
				ChunkStrategy: r.ChunkStrategy, Content: r.Content,
			}}
			m[r.ID] = h
		}
		h.VectorRank = rank + 1
		h.VectorScore = r.Score
		h.RRFScore += 1.0 / float64(p.rrfK+rank+1)
	}
	addKeyword := func(rank int, h2 KeywordHit) {
		h, ok := m[h2.ChunkRowID]
		if !ok {
			h = &fusedHit{KeywordHit: h2}
			m[h2.ChunkRowID] = h
		}
		h.KeywordRank = rank + 1
		if h.Content == "" {
			h.Content = h2.Content
		}
		h.RRFScore += 1.0 / float64(p.rrfK+rank+1)
	}
	for i, r := range vectorResults {
		addVector(i, r)
	}
	for i, h2 := range keywordResults {
		addKeyword(i, h2)
	}

	out := make([]fusedHit, 0, len(m))
	for _, h := range m {
		h.FinalScore = h.RRFScore
		switch {
		case h.VectorRank > 0 && h.KeywordRank > 0:
			h.Source = "fused"
		case h.VectorRank > 0:
			h.Source = "vector"
		default:
			h.Source = "keyword"
		}
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RRFScore > out[j].RRFScore })
	return out
}

// applyRerank rerank 精排；失败时降级返回 RRF 结果
func (p *Pipeline) applyRerank(ctx context.Context, query string, fused []fusedHit) []fusedHit {
	if p.reranker == nil || len(fused) == 0 {
		return fused
	}
	// 候选控制在 topN*2 内，控制 rerank 成本
	candidates := fused
	limit := p.finalTopK * 2
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	docs := make([]string, len(candidates))
	for i, h := range candidates {
		docs[i] = h.Content
	}
	results, err := p.reranker.Rerank(ctx, query, docs)
	if err != nil {
		log.Printf("[pipeline] rerank failed, fallback to rrf order: %v", err)
		return fused
	}
	reordered := make([]fusedHit, 0, len(results))
	for _, r := range results {
		if r.Index < 0 || r.Index >= len(candidates) {
			continue
		}
		h := candidates[r.Index]
		h.FinalScore = r.Score
		reordered = append(reordered, h)
	}
	sort.Slice(reordered, func(i, j int) bool { return reordered[i].FinalScore > reordered[j].FinalScore })
	return reordered
}

// decorate 补全文档名并组装 Citation（编号从 1 开始）
func (p *Pipeline) decorate(ctx context.Context, hits []fusedHit) ([]Citation, error) {
	// 查文档名
	docIDs := make([]string, 0, len(hits))
	for _, h := range hits {
		docIDs = append(docIDs, h.DocID)
	}
	nameMap := make(map[string]string)
	if len(docIDs) > 0 {
		var docs []kbmodel.Document
		if err := postgres.DB.WithContext(ctx).Where("id IN ?", docIDs).Find(&docs).Error; err == nil {
			for _, d := range docs {
				nameMap[d.ID] = d.FileName
			}
		}
	}

	citations := make([]Citation, 0, len(hits))
	for i, h := range hits {
		citations = append(citations, Citation{
			Index:      i + 1,
			ChunkRowID: h.ChunkRowID,
			DocID:      h.DocID,
			KBID:       h.KBID,
			FileName:   nameMap[h.DocID],
			ChunkIndex: h.ChunkIndex,
			PageNo:     h.PageNo,
			Score:      h.FinalScore,
			Source:     h.Source,
			Content:    h.Content,
		})
	}
	return citations, nil
}

// BuildCitedPrompt 构建带编号引用的 RAG Prompt：要求答案标注 [n] 引用来源
func BuildCitedPrompt(query string, citations []Citation) string {
	if len(citations) == 0 {
		return query
	}
	var sb strings.Builder
	sb.WriteString("基于以下参考资料回答用户的问题。规则：\n")
	sb.WriteString("1. 优先依据参考资料回答，并在关键结论后用 [编号] 标注引用来源，例如 [1][2]。\n")
	sb.WriteString("2. 如果参考资料中没有相关信息，请明确说明无法从资料中找到答案。\n")
	sb.WriteString("3. 不要编造资料中不存在的内容。\n\n参考资料：\n\n")
	for _, c := range citations {
		source := c.FileName
		if source == "" {
			source = c.DocID
		}
		sb.WriteString(fmt.Sprintf("[%d] (来源: %s 第%d页)\n%s\n\n", c.Index, source, c.PageNo, c.Content))
	}
	sb.WriteString("用户问题：")
	sb.WriteString(query)
	sb.WriteString("\n\n请提供准确、完整的回答：")
	return sb.String()
}
