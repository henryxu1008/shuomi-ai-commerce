# Repository Instructions

## 基本原则
- 以用户可完成的核心业务结果为目标；指令冲突或设计缺陷先反馈证据和最小方案。从根因修复并检查同根因路径，不增加无价值抽象、兼容、流程或工具。
- 依次遵循最新用户明确决定、已批准业务/领域合同及安全权限不变量、当前 Issue 有效范围；历史原型、代码、测试、样例不产生新需求，不恢复已撤销需求。
- 模型提出带来源的语义建议；程序校验确定的结构、格式、数值和来源，不用语义正则/关键词穷举或第二模型互验替代责任；不确定项由用户确认，普通格式校验不受限。

## UI 与用户用语
- 以[当前在线原型与产品决定](docs/product/final-ui-ia-authority.md)为准，旧 Figma 仅作历史参考。原型不授权业务能力；复用统一设计系统及成熟组件，支持响应式、无障碍。
- UI 使用业务语言，说明实际状态与下一步，不暴露类名、字段、枚举、状态码、堆栈或 SQL；日志保留诊断，可给反馈编号。API Key 等必要配置名解释用途，型号、平台名及用户输入保持准确；不掩盖失败/UNKNOWN，不把已提交写成已完成。
- 验收实际操作、导航/返回、权限、状态、错误反馈及不同屏宽，不用截图代替运行；修改相关页面同时核对文案，不扩大到全站或新增扫描器。

## 产品先行与工程投入
- 优先交付最小可用业务闭环。工程深度与当前需求和实测风险相称，不为样例固化产品限制，不以沉没成本开工。
- 参数明确且已授权的确定性操作由原服务执行，不增加模型规划、额外用户步骤或费用确认；歧义、推理和原副作用确认遵循合同。
- 复杂度、调用数或重复失败增加而成果无改善时检查根因、目标和更简单方案；范围内自主修正，范围/权限/风险变化须用户决定。无当前价值的增强入 Backlog。详见[任务范围与交付](docs/engineering/issue-driven-development.md#2-issue-粒度与分工)。

## 架构文档的现行权威
- 用户是最终产品决策者；用户指定的 ChatGPT 产品/架构顾问负责产品战略、业务流程、权威架构/领域合同、开发范围与独立评审；Codex 默认为工程实施者。未经明确专项授权，Codex 不得创建或实质修改设计文档（含候选、AGENTS.md、权威索引和替代关系），也不得借 Issue、PR、测试、Prompt、供应商 Schema 或评审意见制定上层规则。顾问也不得自行扩围、接受新风险或替代用户授权。
- 设计缺失或冲突时，Writer 在原 Issue/PR 提供证据、用户影响、最小方案与取舍，由授权设计者处理；仅暂停受影响正式实现。不得自行宣布设计准入。普通有界工作不因此增加设计文档或门禁。
- 可维护真实 API、构建、部署、测试说明及不改变含义的链接/拼写/索引；设计、实现和独立验收不得由同一实现者自行认定完成。
- 从[文档首页](docs/README.md)按任务读取[目标架构](docs/architecture/project-target-architecture.md)、[事实边界](docs/architecture/project-boundaries.md)及原 owner 合同。仅沿实际依赖扩展；同一现行规则只定义一次，优先更新原 owner、标明替代范围，历史可追溯，仍有效冻结/安全/计费/恢复合同不得删除。详见[文档组织](docs/document-organization.md)。

## 开源复用优先（Open Source First）
- 优先复用原 owner 与成熟开源原生能力、扩展点，最后最小自研；新通用能力核对上游接口、固定版本、许可及真实缺口。普通局部修复不重新选型。
- AI 优先评估 Eino Model/Compose/ADK 的真实能力；业务 Agent 不按型号分支，差异留 adapter，型号按配置、核验与用途准入。不建第二运行状态或账本，不绕过预算、计量、恢复及人工采用。
- 替换稳定实现须有真实收益、兼容性和维护成本证据；先有界验证，不长期双运行。详见[任务范围与复用](docs/engineering/issue-driven-development.md#2-issue-粒度与分工)。

## 当前架构与能力复用
- 新代码遵循当前领域 owner 和 [PD-GREENFIELD-NO-LEGACY-MIGRATION-2026-09-08](docs/product/greenfield-no-legacy-migration.md)；禁止新增旧系统兼容、迁移、旧包装、fallback、双读双写或第二事实源，只有用户新的明确产品决定可以改变本禁令。
- MVP 不豁免认证、授权、租户、凭据、事务、幂等、资金、计费、数据保全及关键外部副作用恢复；不伪造入口、数字或成功。测试保留现行合同，不把源码/测试当作需求授权。

## Architecture First 开工准入
### Design Basis 分级
- 每个执行 Issue 必须写 Design Basis：Independent Architecture（新能力、新业务流程或新增/改变领域合同及高风险边界；其他风险提示线命中且既有架构不足时也适用；独立设计及适用独立评审后明确 IMPLEMENTATION_READY）；Reuse Existing Architecture（已批准合同完整覆盖，引用 owner、调用路径、不变量及不改变边界）；N/A（纯文档、文案、纯 UI 样式、测试修复、机械重构或行为不变的局部修复，说明不改变业务/状态/权限/持久化/副作用语义的理由）。
### Ready 与开工
- 目标、范围/范围外、依赖、owner、Design Basis 满足方可 Ready。未准入只做只读调查或明确非正式 Spike，不改生产路径、正式 schema/state machine。边界变化升级准入，仅暂停受影响部分。
- 详细分类、独立设计必填内容、风险提示线及停止条件：[Issue 驱动开发 §3](docs/engineering/issue-driven-development.md#3-architecture-first开工并行和恢复)。

## 开发准入与停止条件
- 多子系统/一致性边界、大规模变更、基础设施重构与产品交付混合等风险提示线见[准入细则](docs/engineering/issue-driven-development.md#开发准入与停止条件)，不是机械拆 PR 的目标。

## Delivery Batch 与里程碑评审
- 一个用户结果、一个主要 PR、一个 Writer、独立分支/worktree；不机械拆 PR 或持续同步 main。高风险边界适用时独立检查，完整用户路径形成后集中最终复核；修复仅复核增量。有效旧证据可注明复用，不冒充新 SHA 执行。
- 详细交付、合并窗口与同步规则：[Issue 驱动规范](docs/engineering/issue-driven-development.md#delivery-batch-与里程碑评审)。

## 架构敏感修改
- 实施和审核涉及权限、事实、持久化、状态、幂等、恢复或副作用的改动前，按[架构评审清单](docs/architecture/architecture-review-checklist.md#架构敏感修改)核对实际边界及验证证据。
## 产品边界与 Threat Model
- 以已批准 Must/Should/Out of Scope/Accepted Risks 和 Threat Model 为限，不擅自扩风险模型或新建通用机制。详见[评审细则](docs/architecture/architecture-review-checklist.md#产品边界与-threat-model)。
## 评审 Finding 分类
- 先分类再修改：BLOCKER、IMPLEMENTATION_TEST、BACKLOG、ACCEPTED_RISK、NOT_APPLICABLE；严重度不自动等于阻塞。指出受影响 Must、具体后果及阻塞层级；[BLOCKER 判定](docs/architecture/architecture-review-checklist.md#评审-finding-分类)必须命中明确后果，当前 Must 未满足仍阻止合并。
## 架构评审停止规则
- 正常架构评审默认最多两轮，第二轮后非 Blocker 转实现测试或 Backlog；冻结设计仅因新证据证明 BLOCKER 重新打开，扩范围另行准入。[完整规则](docs/architecture/architecture-review-checklist.md#架构评审停止规则)。

## 测试职责
- 测试验证可观察的业务行为、安全/架构边界、机器可读配置和有效文档链接；不以固定自然语言措辞、章节标题或设计文档短语作为行为门禁。资金、权限、租户、事务、幂等与恢复优先由实际行为测试覆盖。

## 实施与验证
- 业务规则/缺陷修复 TDD（先 RED 后最小实现），其他改动做适用检查。风险匹配的必要自检、编译、相关测试和必需 CI；不重复无关验证或新增验收工具/治理系统。
- 同一批内可独立验证/回滚的小切片是提交边界，不默认拆 PR；修复先查 sibling paths。实现、CI、独立评审、用户验收和生产上线分别取证；无真实执行记 NOT_RUN。实现者不是最终验收者。
- ListingKit 按[显式 Git 版本构建](docs/operations/application-image-build.md)，构建不授权部署；生产退休/NOT_READY 门禁继续有效。

## 开发与试用：避免重复和无效工作（用户长期决定）
- 复用现有实例、配置、镜像和有效证据；保留原可用功能、身份、权限及数据，仅针对真实风险备份/恢复。不得通用 prune、删除未知卷或为验收关闭其他功能。详见[实例与资源规则](docs/operations/application-image-build.md#开发与试用避免重复和无效工作)。

## Issue 驱动派工
- 遵循[Issue 驱动派工规范](docs/engineering/issue-driven-development.md)及其模板；先读当前 Issue/依据，核对既有接单和 PR，记录接单。
- 范围内实现、测试、提交、推送和 PR 维护可连续执行；不默认授权合并、部署、关闭 Issue、真实数据/平台操作。合并须最终准确 HEAD、有效授权及必需 CI，不绕过保护规则。进度写 Issue，证据写 PR。

## 交付与停止点
- 交付可运行入口、操作步骤、实际可用功能和限制；底层工作给当前消费者可用的最小接口。实现完成进入 In Review，待独立验证/用户试用，不自行 Done 或认定可上线。
- 内部试用仅在授权范围内保留，临时验收环境不是交付；凭据私密交接，stop/restart 不等于 destroy。优先汇报能用什么、入口、实际阻塞和必要决策；无价值工具扩展停止，必要安全修复继续。
