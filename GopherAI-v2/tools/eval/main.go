// 评测工具：RAG 检索效果量化与切片策略 A/B 对比
//
// 用法（在 GopherAI-v2 仓库根目录执行）：
//
//	go run ./tools/eval --strategy=both                  # 检索指标（Recall@5/10、MRR），默认离线
//	go run ./tools/eval --strategy=fixed                 # 只跑固定窗口切片
//	go run ./tools/eval --strategy=both --rerank         # 开启 rerank 参与排序
//	go run ./tools/eval --strategy=both --full           # 额外生成答案 + LLM judge 打分
//	go run ./tools/eval --strategy=both --keep           # 保留评测灌入的数据（默认清理）
//
// 依赖：PostgreSQL(pgvector) 与 MySQL 运行中；--full 需 OPENAI_API_KEY。
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"GopherAI/common/mysql"
	"GopherAI/common/postgres"
	"GopherAI/common/rag"
	"GopherAI/config"
	"GopherAI/model"
	kbmodel "GopherAI/model/knowledge"
	"GopherAI/service/knowledge"
)

// chatMessage / chatRequest / chatResponse：OpenAI 兼容协议结构
type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatRequest struct {
	Model       string        `json:"model"`
	Messages    []chatMessage `json:"messages"`
	Temperature float64       `json:"temperature"`
}

type chatResponse struct {
	Choices []struct {
		Message chatMessage `json:"message"`
	} `json:"choices"`
}

// EvalItem 评测集条目
type EvalItem struct {
	ID            int      `json:"id"`
	Question      string   `json:"question"`
	ExpectDoc     string   `json:"expectDoc"`     // 期望命中的文档名子串（空=不限）
	ExpectKeyword []string `json:"expectKeywords"` // 命中判定关键词（切片内容包含其一即算）
	Reference     string   `json:"reference"`      // 参考答案（LLM judge 用）
}

// StrategyResult 单个切片策略的整体指标
type StrategyResult struct {
	Strategy  string  `json:"strategy"`
	RecallAt5 float64 `json:"recall_at_5"`
	RecallAt10 float64 `json:"recall_at_10"`
	MRR       float64 `json:"mrr"`
	AvgJudge  float64 `json:"avg_judge_score"` // --full 时有效，否则 0
	ChunkCount int    `json:"chunk_count"`
	Details   []ItemResult `json:"-"`
}

// ItemResult 单题结果
type ItemResult struct {
	ID        int      `json:"id"`
	Question  string   `json:"question"`
	FirstHitRank int   `json:"first_hit_rank"` // 0=未命中
	HitTop5   bool     `json:"hit_top5"`
	HitTop10  bool     `json:"hit_top10"`
	TopSources []string `json:"top_sources"` // 前 5 条引用的 文档名#页码
	JudgeScore int      `json:"judge_score"` // --full 时有效
}

var (
	flagStrategy = flag.String("strategy", "both", "fixed | heading | both")
	flagRerank   = flag.Bool("rerank", false, "启用 rerank 参与排序")
	flagFull     = flag.Bool("full", false, "生成答案并做 LLM judge 打分")
	flagKeep     = flag.Bool("keep", false, "保留评测灌入的数据")
	flagLimit    = flag.Int("limit", 0, "只跑前 N 条评测题（0=全部）")
)

const evalCreator = "eval-runner"

func main() {
	flag.Parse()
	log.SetFlags(log.LstdFlags | log.Lshortfile)

	// 配置与数据库（cwd 必须为仓库根，config 按相对路径读取）
	_ = config.GetConfig()
	if err := mysql.InitMysql(); err != nil {
		log.Fatalf("init mysql failed: %v", err)
	}
	if err := postgres.InitPostgres(); err != nil {
		log.Fatalf("init postgres failed: %v", err)
	}

	ctx := context.Background()

	// 检索管道：embedder 需要 OPENAI_API_KEY；缺失时退化为纯关键词检索
	var pipeline *rag.Pipeline
	hasEmbedding := os.Getenv("OPENAI_API_KEY") != ""
	if hasEmbedding {
		p, err := rag.NewPipelineOpts(ctx, *flagRerank)
		if err != nil {
			log.Fatalf("create pipeline failed: %v", err)
		}
		pipeline = p
	} else {
		log.Println("[warn] OPENAI_API_KEY 未设置，退化为纯关键词检索模式（仅统计关键词召回指标）")
	}
	if *flagFull && !hasEmbedding {
		log.Fatalf("--full 需要 OPENAI_API_KEY")
	}

	strategies := parseStrategies(*flagStrategy)

	// 加载评测集
	items, err := loadEvalset("tools/eval/evalset.jsonl")
	if err != nil {
		log.Fatalf("load evalset failed: %v", err)
	}
	if *flagLimit > 0 && *flagLimit < len(items) {
		items = items[:*flagLimit]
	}
	log.Printf("loaded %d eval items, strategies=%v rerank=%v full=%v", len(items), strategies, *flagRerank, *flagFull)

	results := make([]StrategyResult, 0, len(strategies))
	createdKBIDs := make([]string, 0, len(strategies))
	for _, strategy := range strategies {
		res, kbID, err := runStrategy(ctx, pipeline, strategy, items, hasEmbedding)
		if err != nil {
			log.Fatalf("run strategy %s failed: %v", strategy, err)
		}
		results = append(results, res)
		createdKBIDs = append(createdKBIDs, kbID)
		log.Printf("[%s] Recall@5=%.2f Recall@10=%.2f MRR=%.3f chunks=%d",
			strategy, res.RecallAt5, res.RecallAt10, res.MRR, res.ChunkCount)
	}

	// 输出报告
	if err := writeReports(results); err != nil {
		log.Fatalf("write reports failed: %v", err)
	}
	log.Println("reports written to tools/eval/results/")

	// 清理评测数据
	if !*flagKeep {
		cleanupEvalData(createdKBIDs)
		log.Println("eval data cleaned")
	} else {
		log.Printf("eval data kept (kb ids: %v)", createdKBIDs)
	}
}

func parseStrategies(s string) []string {
	switch s {
	case "fixed":
		return []string{"fixed"}
	case "heading":
		return []string{"heading"}
	default:
		return []string{"fixed", "heading"}
	}
}

func loadEvalset(path string) ([]EvalItem, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	items := make([]EvalItem, 0, 50)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var it EvalItem
		if err := json.Unmarshal([]byte(line), &it); err != nil {
			return nil, fmt.Errorf("bad line %q: %w", line, err)
		}
		items = append(items, it)
	}
	return items, nil
}

// runStrategy 为一个切片策略灌入样例文档并跑全部评测题
func runStrategy(ctx context.Context, pipeline *rag.Pipeline, strategy string, items []EvalItem, hasEmbedding bool) (StrategyResult, string, error) {
	res := StrategyResult{Strategy: strategy}

	// 1. 建评测知识库
	kb := &kbmodel.KnowledgeBase{
		ID:        newUUID(),
		Name:      "eval-" + strategy + "-" + time.Now().Format("0102150405"),
		DeptID:    1,
		CreatedBy: evalCreator,
	}
	if err := postgres.DB.Create(kb).Error; err != nil {
		return res, "", err
	}

	// 2. 灌入样例文档
	docFiles, err := filepath.Glob("tools/eval/sample_docs/*.md")
	if err != nil {
		return res, kb.ID, err
	}
	totalChunks := 0
	for _, f := range docFiles {
		fileName := filepath.Base(f)
		doc := &kbmodel.Document{
			ID:            newUUID(),
			KBID:          kb.ID,
			FileName:      fileName,
			StoredName:    fileName,
			FileType:      "md",
			FilePath:      f,
			Status:        kbmodel.DocStatusParsed,
			ChunkStrategy: strategy,
		}
		if err := postgres.DB.Create(doc).Error; err != nil {
			return res, kb.ID, err
		}
		_, chunkCount, err := knowledge.IngestFile(ctx, doc.ID, kb.ID, fileName, f, strategy)
		if err != nil {
			return res, kb.ID, fmt.Errorf("ingest %s: %w", fileName, err)
		}
		totalChunks += chunkCount
	}
	res.ChunkCount = totalChunks

	scope := rag.VisibleScope{KBIDs: []string{kb.ID}}

	// 3. 逐题检索
	for _, item := range items {
		ir := ItemResult{ID: item.ID, Question: item.Question}
		var citations []rag.Citation
		if pipeline != nil {
			citations, err = pipeline.RetrieveWithOpts(ctx, item.Question, rag.RetrieveOptions{
				Scope:      scope,
				Strategies: []string{strategy},
			})
			if err != nil {
				return res, kb.ID, err
			}
		} else {
			citations = keywordOnlyRetrieve(ctx, item.Question, kb.ID, strategy)
		}

		rank := 0
		for i, c := range citations {
			if isExpectedHit(c, item) {
				if rank == 0 {
					rank = i + 1
				}
			}
			if i < 5 {
				ir.TopSources = append(ir.TopSources, fmt.Sprintf("%s#p%d(%s)", c.FileName, c.PageNo, c.Source))
			}
		}
		ir.FirstHitRank = rank
		ir.HitTop5 = rank > 0 && rank <= 5
		ir.HitTop10 = rank > 0 && rank <= 10
		if rank > 0 {
			res.MRR += 1.0 / float64(rank)
		}

		// 4. --full：生成答案 + LLM judge
		if *flagFull {
			answer, err := generateAnswer(ctx, item.Question, citations)
			if err != nil {
				return res, kb.ID, err
			}
			score, err := judgeAnswer(ctx, item.Question, answer, item.Reference)
			if err != nil {
				log.Printf("[judge] item %d failed: %v", item.ID, err)
				score = 0
			}
			ir.JudgeScore = score
			res.AvgJudge += float64(score)
		}
		res.Details = append(res.Details, ir)
	}

	n := float64(len(items))
	if n > 0 {
		for _, d := range res.Details {
			if d.HitTop5 {
				res.RecallAt5++
			}
			if d.HitTop10 {
				res.RecallAt10++
			}
		}
		res.RecallAt5 /= n
		res.RecallAt10 /= n
		res.MRR /= n
		if *flagFull {
			res.AvgJudge /= n
		}
	}
	return res, kb.ID, nil
}

// keywordOnlyRetrieve 无 embedding 时的纯关键词检索
func keywordOnlyRetrieve(ctx context.Context, query, kbID, strategy string) []rag.Citation {
	args := []any{query, query, kbID, strategy, 10}
	sql := `
SELECT chunk_row_id, doc_id, kb_id, chunk_index, page_no, chunk_strategy, content,
       MATCH(content) AGAINST(? IN NATURAL LANGUAGE MODE) AS score
FROM chunk_keyword_index
WHERE MATCH(content) AGAINST(? IN NATURAL LANGUAGE MODE) AND kb_id = ? AND chunk_strategy = ?
ORDER BY score DESC LIMIT ?`
	var rows []struct {
		rag.KeywordHit
		Strategy string `gorm:"column:chunk_strategy"`
	}
	if err := mysql.DB.WithContext(ctx).Raw(sql, args...).Scan(&rows).Error; err != nil {
		log.Printf("[keyword-only] query failed: %v", err)
		return nil
	}
	citations := make([]rag.Citation, 0, len(rows))
	nameMap := docNameMap(kbID)
	for i, r := range rows {
		citations = append(citations, rag.Citation{
			Index:      i + 1,
			ChunkRowID: r.ChunkRowID,
			DocID:      r.DocID,
			KBID:       r.KBID,
			FileName:   nameMap[r.DocID],
			ChunkIndex: r.ChunkIndex,
			PageNo:     r.PageNo,
			Score:      r.Score,
			Source:     "keyword",
			Content:    r.Content,
		})
	}
	return citations
}

func docNameMap(kbID string) map[string]string {
	var docs []kbmodel.Document
	nameMap := make(map[string]string)
	if err := postgres.DB.Where("kb_id = ?", kbID).Find(&docs).Error; err == nil {
		for _, d := range docs {
			nameMap[d.ID] = d.FileName
		}
	}
	return nameMap
}

// isExpectedHit 命中判定：文档名含期望子串（若有）且切片内容包含任一关键词
func isExpectedHit(c rag.Citation, item EvalItem) bool {
	if item.ExpectDoc != "" && !strings.Contains(c.FileName, item.ExpectDoc) {
		return false
	}
	for _, kw := range item.ExpectKeyword {
		if strings.Contains(c.Content, kw) {
			return true
		}
	}
	return false
}

// ================ LLM 调用（OpenAI 兼容协议） ================

// chatOnce 调用 OpenAI 兼容 chat/completions
func chatOnce(ctx context.Context, prompt string) (string, error) {
	cfg := config.GetConfig()
	payload := chatRequest{
		Model: cfg.RagModelConfig.RagChatModelName,
		Messages: []chatMessage{
			{Role: "user", Content: prompt},
		},
		Temperature: 0.1,
	}
	body, _ := json.Marshal(payload)
	url := strings.TrimSuffix(cfg.RagModelConfig.RagBaseUrl, "/") + "/chat/completions"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+os.Getenv("OPENAI_API_KEY"))

	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("chat request failed: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", err
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("chat api error: %d %s", resp.StatusCode, string(raw))
	}
	var out chatResponse
	if err := json.Unmarshal(raw, &out); err != nil {
		return "", fmt.Errorf("chat decode failed: %w", err)
	}
	if len(out.Choices) == 0 {
		return "", fmt.Errorf("chat api returned no choices")
	}
	return out.Choices[0].Message.Content, nil
}

// generateAnswer 基于引用生成答案
func generateAnswer(ctx context.Context, question string, citations []rag.Citation) (string, error) {
	return chatOnce(ctx, rag.BuildCitedPrompt(question, citations))
}

var scoreRe = regexp.MustCompile(`[1-5]`)

// judgeAnswer LLM judge：对比答案与参考答案打 1~5 分
func judgeAnswer(ctx context.Context, question, answer, reference string) (int, error) {
	prompt := fmt.Sprintf(`你是 RAG 答案质量评审员。请对比"AI回答"与"参考答案"，评估 AI 回答是否正确、完整地回答了问题。
评分标准（只输出一个 1-5 的整数，不要输出其他内容）：
5=与参考答案一致且完整；4=大体正确有小遗漏；3=部分正确；2=大部分错误；1=完全错误或答非所问。

用户问题：%s
参考答案：%s
AI回答：%s`, question, reference, answer)
	out, err := chatOnce(ctx, prompt)
	if err != nil {
		return 0, err
	}
	m := scoreRe.FindString(strings.TrimSpace(out))
	if m == "" {
		return 0, fmt.Errorf("no score in judge output: %q", out)
	}
	return int(m[0] - '0'), nil
}

// ================ 报告输出 ================

func writeReports(results []StrategyResult) error {
	if err := os.MkdirAll("tools/eval/results", 0755); err != nil {
		return err
	}
	stamp := time.Now().Format("20060102-150405")

	// Markdown 汇总表
	var sb strings.Builder
	sb.WriteString("# RAG 切片策略 A/B 评测报告\n\n")
	sb.WriteString(fmt.Sprintf("生成时间：%s；rerank=%v；full=%v\n\n", stamp, *flagRerank, *flagFull))
	sb.WriteString("| 策略 | Recall@5 | Recall@10 | MRR | 平均 Judge 分 | 切片数 |\n")
	sb.WriteString("|---|---|---|---|---|---|\n")
	for _, r := range results {
		judge := "-"
		if *flagFull {
			judge = fmt.Sprintf("%.2f", r.AvgJudge)
		}
		sb.WriteString(fmt.Sprintf("| %s | %.2f | %.2f | %.3f | %s | %d |\n",
			r.Strategy, r.RecallAt5, r.RecallAt10, r.MRR, judge, r.ChunkCount))
	}
	sb.WriteString("\n## 未命中题目\n\n")
	for _, r := range results {
		missed := 0
		for _, d := range r.Details {
			if d.FirstHitRank == 0 {
				missed++
			}
		}
		sb.WriteString(fmt.Sprintf("- **%s**: %d 题未命中\n", r.Strategy, missed))
	}
	mdPath := filepath.Join("tools/eval/results", fmt.Sprintf("eval-%s.md", stamp))
	if err := os.WriteFile(mdPath, []byte(sb.String()), 0644); err != nil {
		return err
	}

	// CSV 明细
	csvPath := filepath.Join("tools/eval/results", fmt.Sprintf("eval-%s.csv", stamp))
	var csv strings.Builder
	csv.WriteString("strategy,id,question,first_hit_rank,hit_top5,hit_top10,judge_score,top_sources\n")
	for _, r := range results {
		for _, d := range r.Details {
			top := strings.Join(d.TopSources, " | ")
			csv.WriteString(fmt.Sprintf("%s,%d,%q,%d,%v,%v,%d,%q\n",
				r.Strategy, d.ID, d.Question, d.FirstHitRank, d.HitTop5, d.HitTop10, d.JudgeScore, top))
		}
	}
	if err := os.WriteFile(csvPath, []byte(csv.String()), 0644); err != nil {
		return err
	}

	fmt.Println("\n==== 评测汇总 ====")
	for _, r := range results {
		fmt.Printf("  %-8s Recall@5=%.2f  Recall@10=%.2f  MRR=%.3f  chunks=%d\n",
			r.Strategy, r.RecallAt5, r.RecallAt10, r.MRR, r.ChunkCount)
	}
	fmt.Printf("报告: %s\n明细: %s\n", mdPath, csvPath)
	return nil
}

// cleanupEvalData 删除评测灌入的知识库/文档/切片/镜像数据
func cleanupEvalData(kbIDs []string) {
	for _, kbID := range kbIDs {
		var docs []kbmodel.Document
		if err := postgres.DB.Where("kb_id = ?", kbID).Find(&docs).Error; err == nil {
			for _, d := range docs {
				postgres.DB.Where("doc_id = ?", d.ID).Delete(&kbmodel.Chunk{})
				mysql.DB.Where("doc_id = ?", d.ID).Delete(&model.ChunkKeywordIndex{})
			}
		}
		postgres.DB.Where("kb_id = ?", kbID).Delete(&kbmodel.Chunk{})
		postgres.DB.Where("kb_id = ?", kbID).Delete(&kbmodel.Document{})
		postgres.DB.Where("id = ?", kbID).Delete(&kbmodel.KnowledgeBase{})
	}
}

// ================ 小工具 ================

var uuidSeed = time.Now().UnixNano()

func newUUID() string {
	// 简易唯一 ID（评测专用，避免引入额外依赖）
	id := fmt.Sprintf("eval-%08x-%06x", uuidSeed, time.Now().UnixNano()%1e9)
	uuidSeed++
	return id
}
