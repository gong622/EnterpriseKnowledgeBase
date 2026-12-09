# GopherAI 企业知识库问答平台（RAG 二次开发）

基于 GopherAI（Gin + 字节 EINO 框架）二次开发的企业级知识库问答（RAG）系统，覆盖 **解析 → 切片 → 混合检索 → 重排 → 引用溯源 → 流式生成** 全链路，并包含检索层权限过滤与效果量化评测。

## 核心特性

### 1. RAG 全链路
- **文档解析**：txt/md 直读；PDF 逐页提取（`github.com/ledongthuc/pdf`）；docx 标准库 zip+xml 流式解析（零第三方依赖）
- **切片策略（A/B 可切换）**：`fixed`（512 字符窗口 + 64 重叠滑动）/ `heading`（Markdown 标题/段落语义切分 + 超长二次切分），切片携带文档名/页码/策略元数据
- **向量化入库**：阿里 dashscope `text-embedding-v4`（1024 维），自研 **pgvector 版 eino Indexer/Retriever 组件**（eino-ext 无现成实现）
- **混合检索**：pgvector 余弦 KNN 召回（TopK=20）+ MySQL FULLTEXT ngram 中文关键词召回（TopK=20）→ **RRF 融合**（`1/(60+rank)`）→ dashscope `gte-rerank-v2` 精排（失败自动降级 RRF）
- **引用溯源**：每条引用带编号/文档名/页码/相关度/来源路（vector/keyword/fused）；Prompt 要求答案标注 `[n]`；SSE 以 JSON 事件下发引用
- **流式输出**：SSE JSON 事件协议（`session` → `citation` → `content` → `done`），前端同步改造

### 2. 检索层权限过滤（ToB 难点）
- 用户模型增加 `DeptID` / `Role(admin|member)`
- member 可见：本部门知识库 + `document_acl` 文档级跨部门授权；admin 全可见
- **权限过滤在召回 SQL 层完成**（`WHERE kb_id IN (...) OR doc_id IN (...)`），从源头避免越权内容进入生成上下文；空范围恒假兜底
- AI 回答的引用随消息落库留痕（`messages.citations` JSON），支持审计与历史回放

### 3. 效果量化与迭代
- 评测工具 `tools/eval`：40 条评测集、Recall@5 / Recall@10 / MRR、`--full` 模式生成答案并 LLM judge 打分、`--rerank` 控制变量
- 切片策略 A/B 对比一键出报告（Markdown 汇总 + CSV 明细）

## 架构

```
Vue3 前端 (聊天 SSE / 知识库管理)
        │ /api
Gin 9090 ── 中间件: JWT
  ├── service/knowledge   知识库/文档 CRUD + RabbitMQ 异步解析消费者
  ├── service/session     多轮会话 + SSE 流式
  ├── common/aihelper     多模型工厂（OpenAI 兼容 / RAG / MCP / Ollama）
  ├── common/rag          混合检索 pipeline（RRF + Rerank + 引用）
  ├── common/pgvector     自研 eino Indexer/Retriever（pgvector 版）
  ├── common/parser       txt/md/pdf/docx 解析
  ├── common/chunker      fixed / heading 切片策略
  ├── common/rerank       dashscope gte-rerank 客户端
  ├── MySQL :3307         业务库：用户/会话/消息(含引用留痕)/chunk_keyword_index(FULLTEXT ngram)
  ├── PostgreSQL+pgvector :5432   知识库：knowledge_bases / documents / chunks(vector 1024) / document_acl
  ├── Redis               验证码 / (旧 RAG 索引保留兼容)
  └── RabbitMQ            消息异步落库 + 文档异步解析队列 kb_doc_parse
```

## 快速启动

```bash
# 1. 基础设施（PostgreSQL+pgvector / MySQL）
docker compose -f deploy/docker-compose.yml up -d

# 2. 配置 API Key（dashscope，兼容 OpenAI 协议）
#    Windows PowerShell:  $env:OPENAI_API_KEY = "sk-xxx"
export OPENAI_API_KEY=sk-xxx

# 3. 启动后端（config/config.toml 默认 9090）
go run .

# 4. 启动前端
cd vue-frontend && npm install && npm run serve
```

环境变量约定：`OPENAI_API_KEY`（embedding/rerank/chat 共用）、`OPENAI_BASE_URL`、`OPENAI_MODEL_NAME`（纯对话模型用）。

## 评测

```bash
# 检索指标（Recall@5/10、MRR），切片策略 A/B
go run ./tools/eval --strategy=both

# 完整指标：向量召回 + rerank + 答案生成 + LLM judge
go run ./tools/eval --strategy=both --rerank --full
```

报告输出到 `tools/eval/results/`（Markdown 汇总 + CSV 明细）。

**实测数据**（40 条评测集，5 份企业制度文档；关键词模式基线，无 embedding/rerank）：

| 策略 | Recall@5 | Recall@10 | MRR | 切片数 |
|---|---|---|---|---|
| fixed（512+64 重叠） | 1.00 | 1.00 | 0.895 | 5 |
| heading（标题/段落语义切分） | 1.00 | 1.00 | **0.938** | 5 |

heading 策略因语义分块让关键句独立成片，排序质量（MRR）优于固定窗口；配置 `config.toml [ragPipelineConfig].chunkStrategy` 可切换在线策略。

## API 一览（前缀 /api/v1，除登录注册外均需 JWT）

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | /user/register · /user/login · /user/captcha | 注册/登录/验证码 |
| GET/PUT | /user/profile · /user/profile/dept | 用户信息 / 设置部门 |
| POST/GET/DELETE | /kb-base/kb | 知识库 CRUD |
| POST/GET/DELETE | /kb-base/kb/:kbId/documents | 文档上传（异步解析）/列表/删除 |
| GET/PUT | /kb-base/kb/:kbId/documents/:docId/acl | 文档跨部门授权 |
| POST | /AI/chat/send-stream · send-stream-new-session | SSE 流式问答（citation/content/done 事件） |
| POST | /AI/chat/send · /AI/chat/sessions · /AI/chat/history | 同步问答/会话列表/历史 |

## 已知边界

- PDF 解析仅支持文本型 PDF（扫描件需 OCR，不在范围）
- rerank/embedding 依赖 dashscope 外网 API，无 Key 时自动降级（跳过 rerank、纯关键词检索）
- 角色授予（admin）仅支持数据库操作，不开放自助接口（演示用部门自助切换接口已提供）
