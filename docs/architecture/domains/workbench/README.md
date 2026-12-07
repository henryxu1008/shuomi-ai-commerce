# AI Workbench：会话、任务、计划与报告

> **阅读索引，不新增 Agent/Task/Report 或资源账本。** 权威是[项目事实边界](../../project-boundaries.md)、[目标架构](../../project-target-architecture.md)及以下原合同。Refs [#1351](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1351)。

## 当前优先适用的范围

2026-11-15 起，**新建定时计划只允许店铺经营日报**，日报可以复制新建。商品内容计划**新建、复制和 Chat「设为定时任务」已撤下**；已有商品内容计划仍可查看、编辑、控制并读取原任务、执行历史、审计及未决预留。早期 [定时主合同](ai-workbench-scheduled-tasks.md)中的商品内容新建场景是旧阶段产品范围，当前启用以 [#1297](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1297)、[编辑/复制增量](scheduled-plan-edit-copy.md)及实际实例配置为准。

- **BusinessTask 不是 AgentRun 或 Temporal Workflow。** 用户任务只关联准确的原运行，不能按名称或时间凭空合并；原执行 owner 负责状态、取消与 UNKNOWN。
- **Chat 不代表已有模型/工具的执行权限。** 保存会话、计划建议、执行批准、人工 Review/Apply、扣费、平台发布属于不同门禁，不能从 UI 可见性推断已经开放。
- **项目计划、执行轮次与业务任务是不同事实。** Chat 草案由 Workbench 保存；Project Center 持有已确认计划、私有关系与执行顺序；托管步骤仅在原确认回执存在时计为已创建的 BusinessTask，Agent/Review/Resource 持有实际结果。原关联任务比例、托管轮次步骤比例和任务中心五状态统计不可混用。
- **Project 和 Report 不是实时商品或店铺事实。** 私有项目资源链接不授予访问权；报告是某一时点的授权快照，不能替代当前来源、审批或提交事实。
- **计划保存≠已安排真实执行，任务完成≠已采用或发布。** 时区、修订、权限、额度/计量、原键恢复和准确运行结果都由原合同验证。

目标 UI/UX、菜单和交互以[现行在线原型权威及产品决定](../../../product/final-ui-ia-authority.md)为准，旧 Figma 仅作历史参考。真实能力与产品验收参见 [#298](https://github.com/henryxu1008/shuomi-ai-commerce/issues/298)、[路线图 #137](https://github.com/henryxu1008/shuomi-ai-commerce/issues/137)及具体执行 Issue。原冻结合同保留。

## 根据用户目标查阅（仅选当前任务所需合同）

| 业务入口 | 当前合同/说明 | 事实 Owner |
| --- | --- | --- |
| 硕米 Chat 保存会话、规划和确认单次业务任务 | [Chat + BusinessTask](ai-workbench-chat-business-task.md)、[会话单独运行](ai-workbench-conversation-runtime.md)、[完整商品智能体与内容 Chat 共存](chat-content-full-runtime-coexistence-candidate.md) | `internal/aiworkbench`；执行结果归原 Agent/Tool owner |
| 项目中心管理私有项目、资料及个人模板 | [Project Center](ai-workbench-project-center.md)、[只读概览](project-center-overview-read.md)、[固定工作范围](ai-workbench-work-scope.md) | `internal/aiworkbench/projectcenter`，私有项目链接不扩权 |
| 从 Chat 生成并确认项目计划 | [Chat 项目计划设计](chat-project-planning.md)，[#1743](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1743) | AI Workbench 持有生成草案，Project Center 持有已确认计划 |
| 从我的项目确认执行方案、按顺序处理任务、暂停或停止项目 | [已准入项目执行合同](project-execution-flow.md)，[#1761](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1761) | Project Center 持有执行轮次和顺序，Workbench 与原业务 owner 持有任务和实际结果 |
| 项目卖点会话超长后按用户选择继续规划 | [项目卖点超长会话继续规划](project-step-recent-history.md)，[#1761](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1761) | Workbench 复用原会话、规划命令与报价范围 |
| 在 Chat 创建个人标题技能、选择已启用的标题技能或执行项目操作 | [硕米 Chat 选择 Agent 技能与项目操作](../../chat-project-actions.md) | Skill 持有技能版本，AI Workbench 持有创作命令、会话与任务，标题运行与计量归原服务，Project Center 持有项目与关系 |
| 在 Chat 创建并选用个人文字技能 | [硕米 Chat 创建并使用个人文字技能](../../chat-general-text-skills.md)，#1429 设计已进入实施准入 | Skill 持有私有技能和准确版本，AI Workbench 持有创作与消息命令 |
| 在 Chat 一次发送多张图片并查看文字回答 | [硕米 Chat 多图提问](chat-image-questions.md)，#1485 | AI Workbench 持有消息和附件关系，原对象存储和模型/商业 owner 持有文件、容量及用量 |
| 任务中心查看已有 BusinessTask / AgentRun、提案和审核 | [原生运行投影](task-center-native-run-projection.md)、[五状态统计](task-center-summary.md)、[任务中心接线](../../../engineering/unified-task-center.md) | Workbench 只作授权投影；原运行、Review/Apply 与 Temporal 保持各自 Owner |
| 回到原会话或任务查看商品方案、卖点失败及点数 | [失败反馈设计候选](../ai/workbench-text-failure-feedback.md)，[#1782](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1782) | AI Invocation 与 Resource 持有原事实，Workbench 只做授权投影 |
| 确认商品方案前核对资料是否可执行 | [商品内容执行前检查设计候选](product-content-execution-preflight.md)，[#1783](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1783) | Workbench 展示约束，商品和 Agent owner 保留原资料与执行输入，AI Capability 保留报价 |
| 在普通商品会话保留描述及 SKU 规格 | [普通商品事实规划设计候选](ordinary-product-facts-planning.md)，[#1783](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1783) | Catalog 持有商品及规格，Workbench 冻结选择及历史，AI Capability 持有报价和派发 |
| 普通商品描述确认前核对 AI 点数 | [确认前点数检查设计](ordinary-content-confirmation-points.md)，[#1783](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1783) | Workbench 确认方案，AI Capability 提供首笔报价，Resource 持有额度与预留 |
| 新建店铺经营日报定时任务，控制已有计划 | [定时计划合同](ai-workbench-scheduled-tasks.md)、[店铺日报](scheduled-store-daily-report.md)、[编辑/复制增量](scheduled-plan-edit-copy.md)、[用户操作](../../../operations/user-guides/ai-workbench-scheduled-tasks.md) | `internal/aiworkbench` 的计划/occurrence，Temporal 原触发，`internal/reportcenter` 保存日报 |
| 保存、收藏和下载个人报告 | [个人报告合同](ai-workbench-reports.md)、[报告交接](../../../engineering/integration/report-center-runtime-handoff.md) | `internal/reportcenter` 的不可变报告/收藏，不是来源事实或审核 |
| Agent 能否调用 Tool、选择模型与预算 | [Commerce Tool Foundation](../../commerce-tool-foundation.md)、[AI Capability](../ai/ai-capability-platform.md)、[模型价格路由](../ai/model-route-pricing-management.md) | `internal/commercetool`、`internal/aicapability`、原 Model/Resource/Review owners |

## 安装、保留实例与历史证据（仅相关运维任务查阅）

- 内容 Chat 的空结构安装与文本用途准备见[定向准备合同](chat-local-open-preparation.md)；冻结空 scope 成功不代表完整 serving schema 或真实模型就绪。

- 原 35444 保留数据接线见[正式入口设计](chat-35444-retained-wiring-design.md)，局部后续准入见[开发试用最小准入](chat-retained-minimal-admission-proposal.md)；仅替代无关 owner 重复全量备份要求，不放宽目标、冻结、原调用与预留检查。

- 保留试用数据的[隔离原型与分阶段验证](chat-retained-1260-trial.md)保留历史证据；后续原实例接线与授权以各自正式合同为准，不将临时原型升级为部署入口。

- 原实例更新前的[历史检查草案](../../../operations/runbooks/chat-35444-preflight-draft.md)仅保留阶段证据，仍不可执行；后续有界准入优先按正式合同核验。

- 保留库的[隔离接线验证记录](../../../operations/runbooks/chat-retained-wiring-isolated.md)面向维护者，仅适用于登记隔离副本；历史原实例入口状态不替代当前正式准入。
