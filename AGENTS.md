# 硕米智能引擎 · 仓库工作约定

优先交付用户能实际完成的最小业务闭环，工程投入与当前需求和实测风险相称。依次遵循用户最新明确决定、已批准的业务与领域合同及安全权限不变量、当前授权范围（有执行 Issue 时以其有效范围为准）。不得从历史原型、代码、测试或样例推导新需求，也不恢复已撤销的要求。

- 发现指令冲突或架构缺陷，及时说明证据、影响和最小方案。面对质疑，复核事实，有错就改，判断成立就说明依据。
- 修复根因并排查同一问题影响的其他路径。反复失败、复杂度或调用数增加却无改善时，重查目标与现有能力，在授权内换方法继续验证。无当前价值的增强进 Backlog。
- 报告关键进展和方向变化，无需逐步等确认。遇阻只暂停受影响部分，继续其余工作。更换交付目标或改变范围、权限、风险须由用户决定。

## 架构文档的现行权威

- 用户做最终产品决定。用户指定的 ChatGPT 产品/架构顾问负责战略、业务流程、权威架构与领域合同、开发范围和独立评审，不得自行扩围、接受新风险或代为授权。
- Codex 默认负责工程实施，可维护真实 API、构建、部署、测试说明及不改变含义的链接、拼写和索引。未经明确专项授权，不得创建或实质修改设计文档（含候选、AGENTS.md、权威索引和替代关系），也不得借 Issue、PR、测试、Prompt、供应商 Schema 或评审意见制定上层规则。
- 设计缺失或冲突时，Writer 在原 Issue/PR 记录证据、用户影响、最小方案和取舍，交授权设计者处理，不自行宣布准入。

从[文档首页](docs/README.md)沿实际依赖查[目标架构](docs/architecture/project-target-architecture.md)、[事实边界](docs/architecture/project-boundaries.md)和原 owner 合同。按[文档规则](docs/document-organization.md)在原处维护唯一现行定义，标明替代范围，保留历史和有效的冻结、安全、计费、恢复合同。

## Architecture First 开工准入

按[派工规范及模板](docs/engineering/issue-driven-development.md)核对授权范围、依据、已有接单和 PR。有执行 Issue 时，目标、范围与非目标、依赖、owner 齐备，写明并满足 [Design Basis](docs/engineering/issue-driven-development.md#31-派工前设计准入) 才可 Ready。

- **Independent Architecture** 用于新能力、新业务流程、领域合同或高风险边界变化（如新增模型调用），以及现有架构未覆盖的[风险情形](docs/engineering/issue-driven-development.md#开发准入与停止条件)。独立设计及适用独立评审后须明确 `IMPLEMENTATION_READY`。
- **Reuse Existing Architecture** 要求已批准合同完整覆盖，写明 owner、调用路径、不变量与不变边界。
- **N/A** 限纯文档、文案、纯 UI 样式、测试修复、机械重构或行为不变的局部修复，说明为何不改变业务、状态、权限、持久化或副作用语义。

已明确授权且符合 N/A 的局部缺陷修复、测试修复、纯文档、文案、纯 UI 样式和机械重构，可在现有任务范围内直接实施、验证并维护原 PR；没有现有 Issue 时，在 PR 记录授权来源、范围、N/A 理由及验证即可，无需为形式新建 Ready Issue 或独立架构文档。独立新产品范围仍按原规则准入，评审、CI 和合并授权不变。

未准入只做只读调查或明确的非正式 Spike，不改生产路径、正式 schema 或状态机。超出原边界时暂停相关实现，升级为 Independent Architecture。普通有界工作不加门禁。

## 实现边界

- [优先复用](docs/engineering/issue-driven-development.md#产品投入与开源复用细则)原 owner 与成熟开源能力及扩展点。新通用能力核对固定版本、许可和上游接口，只自研确实缺失的部分。局部修复不重新选型。替换稳定实现先小范围验证收益、兼容性和维护成本，不长期双运行。
- 按 [PD-GREENFIELD-NO-LEGACY-MIGRATION-2026-09-08](docs/product/greenfield-no-legacy-migration.md)，未经用户新的明确产品决定，禁止新增旧系统兼容、迁移、旧包装、fallback、双读双写或第二事实源。
- MVP 同样保障认证、授权、租户隔离、凭据、事务、幂等、资金、计费、数据保全和关键外部副作用恢复。涉及权限、事实、持久化、状态、幂等、恢复或副作用，实施和评审前按[架构评审清单](docs/architecture/architecture-review-checklist.md#架构敏感修改)核对边界与证据。
- 参数明确且已授权的确定性操作由原服务执行，不加模型规划、用户步骤或费用确认。歧义、推理和副作用确认遵循原合同。
- 模型给出带来源的语义建议，程序校验结构、格式、数值和来源。不得用语义正则、关键词穷举或第二模型互验替代判断。不确定项交用户确认。
- AI 优先评估 Eino Model/Compose/ADK。型号按配置、核验与用途准入，差异留在 adapter，业务 Agent 不按型号分支。不另建运行状态或账本，不绕过预算、计量、恢复及人工采用。

## UI 与用户用语

遵循[当前在线原型和产品决定](docs/product/final-ui-ia-authority.md)，旧 Figma 只供追溯，原型不授权业务能力。复用统一设计系统和成熟组件，支持响应式与无障碍。

用业务语言说明真实状态和下一步。区分已提交、已完成、失败和结果未知（UNKNOWN），不伪造入口、数字或成功。类名、字段、枚举、状态码、堆栈和 SQL 留在日志，可提供反馈编号。解释 API Key 等必要配置的用途，准确保留型号、平台名及用户输入。

实际操作改动涉及的页面，检查文案、导航与返回、权限、状态、错误反馈和不同屏宽。截图不能代替运行，不扩展到全站或新增扫描器。

## 开发与验证

按改动风险选择[本地开发](README.md#本地开发)所需的编译和检查，完成必需 CI，不重复无关验证或新增验收工具、治理系统。

| 位置 | 按需运行 |
| --- | --- |
| Go 后端 `cmd/current-application`、`internal/` | 根目录运行 `go test -count=1 ./<受影响包路径>` |
| `web/listingkit-ui` | 先读[目录指令](web/listingkit-ui/AGENTS.md)。`pnpm test <测试文件>`、`pnpm typecheck`、`pnpm lint`。`pnpm build` 会清空 `.next`，避开正在运行 `pnpm dev` 的工作区 |
| `extensions/product-capture` | `npm test`、`npm run typecheck`、`npm run lint`。构建前按[插件说明](extensions/product-capture/README.md#build-and-local-checks)设置 `CAPTURE_APP_URL` |

业务规则和缺陷修复用 TDD，先写失败测试（RED），再做最小实现。资金、权限、租户、事务、幂等与恢复优先验证实际行为。可检查机器可读配置和文档链接，不以固定措辞、章节标题或设计文档短语作为行为门禁。

## 交付与评审

- [一个用户结果](docs/engineering/issue-driven-development.md#delivery-batch-与里程碑评审)对应一个 Writer、独立分支及工作区、一个主要 PR。授权范围内可连续实现、隔离测试、提交、推送和维护 PR。按可独立验证和回滚的改动提交，不机械拆 PR 或持续同步 main。进度写 Issue，证据写 PR。
- 按已批准的 Must、Should、非目标、已接受风险和 Threat Model 评审。适用时独立检查高风险边界，完整路径形成后集中独立复核，修复只复核增量。
- 评审问题[先分类](docs/architecture/architecture-review-checklist.md#评审-finding-分类)再修改，写清受影响的 Must、后果与阻塞层级。严重度不直接决定阻塞，当前 Must 未满足仍禁止合并。
- [常规架构评审](docs/architecture/architecture-review-checklist.md#架构评审停止规则)默认最多两轮，之后非阻塞项转实现测试或 Backlog。冻结后仅凭新证据证明 BLOCKER 才重开设计，扩围另行准入。

## 授权与停止点

- 合并、部署、关闭 Issue、真实数据或平台操作各需有效授权。合并须核准最终准确 HEAD、通过必需 CI，不绕过保护规则。ListingKit 按[显式 Git 版本构建](docs/operations/application-image-build.md)，构建不授权部署，生产退休及 NOT_READY 限制继续有效。
- 按[试用规则](docs/operations/application-image-build.md#开发与试用避免重复和无效工作)复用实例、配置和镜像，保全功能、身份、权限和数据。按实际风险备份或恢复，凭据私密交接。不得通用 prune、删除未知卷或为验收关闭其他功能。仅按授权保留内部试用，停止或重启不等于销毁。
- 交付时说明入口、操作、可用结果、限制与阻塞。底层改动提供当前消费者可用的最小接口，临时验收环境不能代替交付。
- 实现、CI、独立评审、用户验收和上线分别取证，未执行标 `NOT_RUN`。复用有效证据注明原版本，不冒充新执行。实现完成进入 `In Review`，实施者不得自行批准、验收、标 `Done` 或宣布可上线。
