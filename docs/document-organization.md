# 文档组织与分批迁移规则

本页是文档维护规则，不是新的架构准入或业务权限。产品与架构设计文档的编写、修改权限及工程事实文档例外统一遵循 [AGENTS.md 的现行权威规则](../AGENTS.md#架构文档的现行权威)。沿 [#1340](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1340) 已建立的分类体系；[#1796](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1796) 收敛现行权威和阅读负担，不重启全仓目录迁移。

## 1. 目标与当前基线

开发者从 [文档首页](README.md) 找到当前任务所需的少量合同，而不是阅读所有历史设计。领域归属以 [项目边界](architecture/project-boundaries.md) 为准；准确代码、部署与交付事实分别查源码、实例和 Issue/PR。

原盘点以 `b67c8d7ee5c6f543d4723c3e768219fa314fd35` 为基线：354 个文件（351 份 Markdown、3 份其他资产，架构根层 242 份 Markdown），26 组跨分类同名。[原盘点及证据](https://github.com/henryxu1008/shuomi-ai-commerce/blob/45dd7c5d577557c6a8fc89cb8decb763925318e2/docs/document-organization.md#L5-L14) 和 [CSV 清单](document-inventory.csv) 是历史盘点与逐文件核对依据，不是当前文档数量或新的待办列表。

## 2. 各层唯一职责

| 文档层 | 只回答 | 首选入口 |
| --- | --- | --- |
| Product | 用户、业务流程、确认与输出 | [产品](product/README.md) |
| Architecture | 领域 owner、合同、技术选型、状态、授权、事务、恢复 | [架构](architecture/README.md) |
| Development | 源码、构建、配置、测试入口 | [开发](development/README.md) |
| Engineering | 接单、设计准入、评审与工程交接 | [工程](engineering/README.md)、[AGENTS.md](../AGENTS.md) |
| Operations | 安装、操作、排查、恢复 | [运行](operations/README.md) |

### 架构阅读与权威收敛

1. **项目级**：先读 [目标架构](architecture/project-target-architecture.md) 和 [事实边界](architecture/project-boundaries.md)，得到技术方向与跨域不变量。
2. **领域级**：从原领域导航选择本次业务的现行 owner 合同；导航只提供链接与适用范围，不重新定义业务规则。若没有领域索引，沿现有根索引定位，不要求新增文件。
3. **专项设计**：只有当前任务确实超出既有合同，且满足 [AGENTS.md](../AGENTS.md) 的独立设计条件时，才维护必要的专项合同。优先在现有 owner 文档收敛同一规则；专项增量可以独立保留，但应链接原合同、注明准确适用范围和被替代的段落。

一次任务默认只读以上直接相关材料及当前 Issue；出现真实依赖、冲突或恢复边界时再沿链接扩展。不以固定文件数量或字数限制必要安全合同。

| 文档内容 | 处理方式 |
| --- | --- |
| 现行已批准合同 | 明确适用范围、唯一 owner、必要不变量；正文只定义一次，消费者链接 |
| 未准入设计 / 试点 | 标明候选、准确范围及尚未验证的边界；不能当通用产品要求 |
| 被替代的决定 | 在原位置明确替代者与范围，保留精确 Git/Issue 链接；仍服务冻结任务的合同继续有效 |
| 实施、CI、真实调用、部署、验收 | 在对应 Issue/PR 记录准确版本和证据；架构正文不滚动追加施工日志 |
| 一次性历史过程 | 核实没有现行义务或引用损失后，用固定 Git/Issue 链接代替长篇过程；不新建 archive 目录 |

维护现行合同不是抹除历史：新决定只覆盖明确冲突的范围；原权限、账本、事务、幂等、UNKNOWN、未完任务恢复及用户数据保护继续有效。不得把候选或历史验收写成当前已实现。无法确定适用性时保留正文并注明待核实，不自动退休。

## 3. 目标目录（渐进式，不立即迁移）

沿既有 `docs/product/`、`docs/architecture/`（根级总合同、`domains/`、`platform/`）、`docs/development/`、`docs/engineering/` 与 `docs/operations/` 分类。保持高引用路径；不预先创建空目录、复制总合同或按文件名前缀移动。完整旧目录草案见 [原设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/45dd7c5d577557c6a8fc89cb8decb763925318e2/docs/document-organization.md#L30-L83)。

## 已核实迁移与 CSV 使用说明（2026-11-17）

原迁移记录、修正 354 条基线及逐批 PR 链接见 [固定历史记录](https://github.com/henryxu1008/shuomi-ai-commerce/blob/45dd7c5d577557c6a8fc89cb8decb763925318e2/docs/document-organization.md#L85-L115)。逐文件状态仍见 [CSV](document-inventory.csv)。不把已关闭 #1340 的历史施工计划当作现行开发前置。

## 4. 逐文件清单的解释

- `path`：已核实迁移的行指向真实路径；其他行是原基线快照。每次使用先核对当前 main。
- `layer`、`domain`、`candidate_path`、`related_paths`、`size_bytes`：分类、候选路径、跨层同名和大小；候选路径不授权移动。
- `action`：KEEP_PATH / KEEP_ASSET / REVIEW_MOVE / REVIEW_CROSS_LAYER / REVIEW_LIFECYCLE；`review_status`：MOVED_VERIFIED 仅证明路径与相对引用核实，PROPOSED_ONLY 不是退休或迁移授权。
- 如需报告旧迁移进度，沿用 [原统计口径](https://github.com/henryxu1008/shuomi-ai-commerce/blob/45dd7c5d577557c6a8fc89cb8decb763925318e2/docs/document-organization.md#L117-L129)（354 条基线为分母，未合并候选不计入主线），不以迁移计数衡量文档质量。

### 待审项的处置依据（核对快照）

旧快照的四条保留路径与其他 33 条待审建议见 [原记录](https://github.com/henryxu1008/shuomi-ai-commerce/blob/45dd7c5d577557c6a8fc89cb8decb763925318e2/docs/document-organization.md#L130-L145)、[文档保留核对记录](document-retention-review.md)。不自动恢复这些待办或推断当前代码状态。

## 5. 执行时每份文件的决定

1. **KEEP**：保留当前有效合同或稳定深链接。
2. **UPDATE**：在原 owner 文档修正过期决定、错误引用和职责；优先收敛正文，不叠加重复摘要或日志。
3. **MOVE**：仅确有定位收益、核对 Markdown/源码/测试/脚本/CI/外部入口与锚点后移动，同 PR 同步引用。
4. **CONSOLIDATE**：确认重复规则及现行适用性，唯一权威位置保留规则和必要历史冻结语义；消费者改引用。不同层同名不是重复。
5. **RETIRE**：只在确认已退出且无现行职责后，归位有效合同、修复引用再删除；Git 保留历史。禁止按日期、文件名或未读内容批量退休。

`project-boundaries.md`、`project-target-architecture.md`、`repository-structure.md`、README、AGENTS.md 默认保留原路径。若涉及产品/领域/权限/资金/恢复合同变化，遵循原设计准入，不借文档整理批准业务变更。

## 6. 典型跨层同名文件的内容抽查

原五组抽查与 KEEP_SEPARATE / UPDATE_REVIEW 建议见 [历史表](https://github.com/henryxu1008/shuomi-ai-commerce/blob/45dd7c5d577557c6a8fc89cb8decb763925318e2/docs/document-organization.md#L157-L169)。当前仍按实际职责、引用与现行合同决定，不为减少文件数强制合并产品、架构、运维说明。

## 7. 推荐推进与验收

先处理 AI/Workbench 等频繁开发领域的明确冲突和冗长入口；现行合同由授权设计者收敛；原 Writer 提供实现证据和冲突建议，按批准的合同继续工程实施。之后随业务变更逐域处理实际重复和过时材料，不进行全仓重写。每批仅核对受影响权威、有效引用/锚点、历史精确链接、原安全合同及适用 CI；记录简化前后阅读路径和体积，不能用减少文件数代替语义验证。

纯文档收敛 Design Basis: N/A；原 [分批迁移与验收记录](https://github.com/henryxu1008/shuomi-ai-commerce/blob/45dd7c5d577557c6a8fc89cb8decb763925318e2/docs/document-organization.md#L171-L180) 保留为历史。无需新审批流程、扫描平台或通用门禁。
