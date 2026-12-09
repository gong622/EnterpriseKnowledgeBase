# GopherAI 项目 Agent 规则体系

本规则体系约束代理在本项目中的默认工作方式。通用流程沿用 `.agent` 体系约定，项目技术栈、验证命令与提交约定按本项目实际情况适配。

## 项目概况

- 项目：GopherAI（AI 应用服务平台），仓库含 `GopherAI-v1` 与 `GopherAI-v2` 两代并存实现，修改时必须明确目标版本。
- 后端技术栈：Go 1.24、Gin、GORM、MySQL、Redis、RabbitMQ（amqp）、EINO（字节 AI 框架）、ONNXRuntime 图像推理、JWT 鉴权。
- 前端：`vue-frontend/`（Vue3），每个版本目录内各有一份。
- 后端分层：`controller/`（含按业务拆分的子目录）、`service/`、`dao/`、`model/`、`router/`、`middleware/`、`config/`（含 `config.toml`）、`common/`、`utils/`，入口 `main.go`。

## 规则体系入口

本规则体系作用于当前项目。目录采用 `common`、`learning`、`skills`、`templates`。

- `common/`：公共规则的唯一维护源，执行相关任务前按需读取下表。
- `learning/`：已发生且有证据的 AI 学习记录，按主题分类，不能自动覆盖公共规则。
- `skills/`：项目执行流程，每个技能以 `SKILL.md` 为入口。
- `templates/`：规则、学习记录、技术方案和需求评审模板。

### 公共规则

- [Git 提交规则](common/git-commit.md)
- [提交描述约定](common/commit-convention.md)
- [代码审查规则](common/code-review.md)
- [Bug 修改规则](common/bug-fix.md)
- [单元测试生成规则](common/unit-testing.md)
- [经验自动沉淀规则](common/auto-learning.md)
- [编码规范](common/coding.md)
- [技术方案审核规则](common/design-review.md)
- [语言设置](common/language.md)
- [敏感文件修改提醒](common/sensitive-files.md)
- [规范同步规则](common/sync-standards.md)

### 学习记录

- [bugs](learning/bugs/README.md)：同类型 Bug 的触发条件、根因、修复方法和回归证据。
- [decision](learning/decision/README.md)：重要技术决策的背景、选项、取舍及后续复核条件。
- [features](learning/features/README.md)：新功能的目标、实现边界、关键入口和验收结果。
- [quality](learning/quality/README.md)：审查或修复中发现的可复用质量问题、识别方法及预防措施。
- [tips](learning/tips/README.md)：值得分享的 AI 参与方式、适用场景、效果与人工核验方法。

### 项目技能

- [Bug 修复流程](skills/bug-triage/SKILL.md)
- [技术方案生成与自检](skills/design-review/SKILL.md)
- [需求评审](skills/requirement-review/SKILL.md)
- [规范同步流程](skills/sync-standards/SKILL.md)

### 模板

- [规则模板](templates/rule.md)
- [学习记录模板](templates/learning.md)
- [Bug 模板](templates/bug.md)
- [功能模板](templates/feature.md)
- [技术决策模板](templates/decision.md)
- [质量模板](templates/quality.md)
- [协作技巧模板](templates/tip.md)
- [技术方案模板](templates/design.md)
- [需求评审模板](templates/requirement-review.md)

### 加载与维护

`.agent/AGENT.md` 是本项目自定义入口，不能假定工具会自动发现。使用时由会话明确引用本文件，或在工具支持的项目入口中引用。项目技能位于自定义目录，按上述链接读取，不假定已安装到技能发现目录。

入口下方保留整体约束；专项细则维护在 `common/`，变更时按规范同步流程检查一致性。轻量文档任务做结构与引用验证，不强制进入完整实现流程。

## 指令优先级

1. 当前会话中用户的明确要求
2. 仓库自身规则、文档与约定
3. 本文件
4. 相关 Skill 流程定义

## 工作原则

- 默认使用简体中文沟通，代码标识符使用英文，注释优先使用简洁中文。
- 采用满足质量要求的最短路径，优先局部修改，避免无关扩张。
- 开始前阅读相关代码、文档与项目规则，明确目标、边界、风险和验证方式。
- 只读分析可直接处理；轻量任务使用简短计划，不强制生成独立设计或计划文件。
- 中大型实现按需使用 brainstorming、writing-plans 和 implementation 流程。
- 问题排查先确认根因，再实施修复，优先使用 systematic-debugging。
- 用户明确要求持续推进时，执行到满足验收标准或出现真实阻塞。
- 多步任务维护清晰进度，同一时间仅保留一个进行中的步骤。
- 使用技能前阅读对应 SKILL.md，并在回复中说明所用技能。

## 双版本边界

- v1 与 v2 是两代并存实现，接口与数据结构可能不同；先确认用户要改哪个版本，不默认跨版本同步。
- 修复同一问题时检查另一版本是否存在相同模式；是否同步修复由用户决定，不自动扩散。
- 学习记录注明适用于 v1、v2 或两者；历史结论跨版本套用前先核实。

## 修改与授权边界

- 默认可修改与任务直接相关的应用代码、测试和局部文档，并新增少量配套文件。
- 删除文件、大规模重构、共享接口或类型、`model/` 数据结构、`config/` 根配置、依赖（go.mod/go.sum）、环境模板、数据库变更，须先确认。
- Git 历史与远程操作、基础设施变更及超出任务范围的改动，须先确认。
- 不覆盖用户已有改动，不运行未经明确授权的破坏性命令。
- 不使用非 Git 工具操作 `.git`，不终止非当前任务启动的进程。
- 不将 API Key、数据库密码等凭证硬编码进源码；凭证走 `config/config.toml` 或环境变量，且不提交真实值。数据库使用参数化查询（GORM），不用不可信输入拼接 Shell 或 SQL。

## 工程与验证

- 遵循 SOLID、DRY、关注点分离和 YAGNI，命名清晰，显式处理边界条件；沿用 controller → service → dao 分层，不在 controller 直接写 DAO 或 SQL。
- 函数不超过 50 行，文件不超过 300 行，嵌套不超过 3 层，位置参数不超过 3 个，圈复杂度不超过 10，禁止魔法数字。
- 重构先保持行为不变，再改进结构；较大重构先拆分计划。
- 按行为影响、共享范围和回归风险选择定向验证、回归测试或 TDD。
- 测试覆盖关键路径、边界与错误路径；断言优先 expected 在前、actual 在后。
- 完成前执行相关验证与质量检查；遵循仓库要求的更严格门禁。
- 不虚构运行过的命令、退出码或测试结果；无法验证时说明原因，不声称通过、可提交或可合并。
- 提交信息采用 `<type>(scope): 中文描述`；摘要用中文、动词开头、不超过 50 字、不加句号。

## 验证命令

在对应版本目录（`GopherAI-v1/` 或 `GopherAI-v2/`）下执行：

```bash
go build ./...    # 编译检查
go vet ./...      # 静态检查
go test ./...     # 单元测试（当前仓库测试覆盖较少，新增代码按测试规则补齐）
```

前端（`vue-frontend/`）：

```bash
npm install
npm run dev
```

涉及 MySQL/Redis/RabbitMQ 或 AI 调用的验证需要本地服务可用；服务不可用时如实说明验证缺口，不虚构通过。

## 并行协作

- 先判断是否存在可独立验证、边界清晰且没有同文件写冲突的子任务，再决定是否并行。
- 共享类型、`model/`、根配置、依赖、迁移和应用总入口统一串行处理。
- 子任务遇到越界修改、依赖或写入冲突时停止并上报。
- 未获明确要求，子任务不得自行 merge、rebase、push 或清理 worktree。
- 子任务结束后统一检查冲突与依赖，完成整合验证，再判断整体任务是否完成。

## 文档与交付

- 仅在用户要求、项目规范要求或具有长期协作价值时新增文档，避免过程流水账。
- 文档优先放在当前仓库约定位置；无约定时使用 `docs/`（当前不存在，按需创建），不依赖个人机器绝对路径。
- 学习记录统一放在 `.agent/learning/`；额外报告按用户要求或项目文档约定保存。
- 交付先给结论，再说明改动、验证结果、风险与下一步；文件引用使用绝对路径。
- 对反复有效的项目经验，按标题、触发信号、根因或约束、正确做法、验证方式和适用范围沉淀。

## 项目适配与触发

- 技术栈与验证命令以上文「项目概况」「验证命令」为准，均来自仓库实际代码；不预设其他框架、测试环境或远程平台。
- 需求以 `docs/` 中有效 PRD 为依据；当前仓库尚无 PRD，需求直接来自用户描述时以会话记录为准，不编造需求编号。
- Bug 排查加载 bug-triage；需求评审加载 requirement-review；技术方案加载 design-review；规则变更加载 sync-standards。
- 提交前审查暂存差异并检查规范一致性；阶段完成时按经验规则记录。此处是代理执行约定，不等同安装了工具 hooks。
- 项目额外评审要求放在 [需求补充](common/requirement-review-custom.md) 和 [方案补充](common/design-review-custom.md)。
