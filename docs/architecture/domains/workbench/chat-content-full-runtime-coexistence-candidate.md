# 内容 Chat 与完整商品智能体共存：设计候选

> 2026-11-18 文档归类说明：保留 candidate 文件名及下文原冻结设计/Spike 阶段记录，归入 Workbench。实际 [PR #1243](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1243) 已实现并按最终 `f77b0e16` 合入；完整运行时两个来源的 Chat→Task→Review→Apply 使用专用 PostgreSQL 与合成模型，进程内顶层 HTTP 冒烟和直接装配业务链是不同测试，不能合称真实容器/实例验收。下文“拟议”“尚未实现”和 Spike 的不足保留原阶段语境，不是重新判定当前代码未交付。
>
> 当前 `internal/app/httpapi/ai_workbench_application.go` 与顶层 composition 沿原内容 application 和 aiworkbench owner 接线；Conversation/Task、Run、Review/Catalog、共享模型与账本各自事实责任不变。完整、content-only、conversation-only 的准确组合与权限不能互相替代；缺内容 application/集合、企业准入或模型用途仍拒绝。阅读入口：[工作范围](ai-workbench-work-scope.md)、[任务对象与目标](chat-task-object-goal-design-brief.md)、[共享连接](../ai/shared-channel-credentials.md)。
>
> #1243 的 NOT_RUN 仅属于该交付阶段；现场前置继续参照后续[定向结构与文本用途准备](chat-local-open-preparation.md)及[35444 后续有界试用合同](chat-retained-1260-trial.md)，不能把原“空表/缺列/汇率过期”观察当作今天的实例状态，也不能以设计准入代替当次授权。原 UNKNOWN/预留、只允许显式受限安装及不自动迁移的边界保留；后续有界例外只按其准确批准范围，不泛化。本次仅文档归类，未核查或改变实例、配置、价格、凭据、预留，未真实调用或作产品验收。

状态：IMPLEMENTATION_READY，适用于 #1242 所述隔离实现。基线 `6873bb5846154f667d530452947a9d6cdbb0d177`。不授权变更保留实例、价目或凭据。执行 Issue #1242，关联产品目标 #298。

## 结果与范围

获准企业成员在 Chat 选择现有商品、提出内容目标、查看方案并确认后，沿当前内容 Agent、任务、人工审核和采用路径工作；原完整 Product Agent 与其其他已装配能力继续可用。会话管理可用不等于模型消息可用。明确不做一般聊天、真实模型调用、发布、账务变更、权限提升、数据迁移、视觉改版或修改任何其他能力；隔离测试使用合成模型。部署、真实配置及任何付费调用需另行明确决定。

依据：用户 2026-11-11 指定保留 35444 原能力、原预留和数据，选择已有企业 OpenAI 连接，仅授权先处理共存与隔离验证；`ai-workbench-work-scope.md`、`domains/workbench/chat-task-object-goal-design-brief.md`、`domains/ai/shared-channel-credentials.md`、当前权限和资源合同。Figma 非 UI 权威。

## 根因和拟议最小变更

原 manifest、HTTP composition 与 Workbench 三层共存接线调查及候选过程见[固定原文](https://github.com/henryxu1008/shuomi-ai-commerce/blob/038175fec470b69b316ed5aa601f034d17f640fe/docs/architecture/domains/workbench/chat-content-full-runtime-coexistence-candidate.md#根因和拟议最小变更)；#1243 已合入，不再派工。当前完整模式仅消费实际注入的内容 application、准确商品集合及企业准入；原 content-only、conversation-only 限制、其他 application 和 fail-closed 保留，不自动降级、借其他 Agent 或扩大权限。变更装配时核实原三层组合、装配顺序、`workbenchScopes` 及共享依赖；不另建状态或事实 owner。

## Owner、权限和效果

Chat 会话/消息/命令/方案/任务由原 `ai_workbench` owner 保存；内容调用和 Run、Review、商品、企业连接、模型选择、价目与 AI 点仍分别由当前 owner 唯一负责。用户、企业、成员、Chat allowlist、商品权限、范围权限、配置和内容执行权限按原路径 fresh 检查；不得从完整 Agent 或另一企业借权限、凭据或 readiness。完整 ProductAgent 的其他 application 和授权不被替换。

规划使用单独 `aiworkbench_chat_plan` 精确用途，执行使用 `product.content.decision`；二者独立合格后才可发送或确认。原企业共享连接可在明确用途 binding 中引用，但连接本身不代表型号、价格或调用授权。选择、模型、连接版本、价目/汇率、限额和适用策略经原路径冻结、发送前重核；不得伪造版本、复用另一企业或用占位价发布。Chat 无能力时真实展示不可用，不将单纯建会话等同消息成功。

## 状态、事务、失败和恢复

不新建状态机、调用 ledger、预算或事实 owner；沿现有 Conversation/Command/Proposal/Task、幂等键及原单次 claim/发送 gate。相同键不同载荷冲突；缺授权、凭据、价目、预算或范围输入失败关闭。凭据轮换与已冻结引用不一致时拒绝新发送。调用结果 UNKNOWN 与原预留保留，绝不换键重发、推定零费用或释放既有预留；已提交事务的回执和本地恢复沿原责任方。验证必须覆盖两个 Agent 的各自能力、共享依赖、失败时不创建意外副作用以及范围授权。

## schema 与目标实例

当前原实例的旧空 Chat schema 缺少 `business_scope`、`frozen_scope`、`scope_digest` 等当前 schema 所需字段；serving 校验拒绝且不会自动 DDL。现有安装器是新安装入口，不得假设 `CREATE TABLE IF NOT EXISTS` 能升级已有表。零记录只读检查不授权删除、迁移或修改原 schema；本候选不提出自动迁移、兼容或第二事实源。隔离测试使用独立新空库。目标环境的可行安装与回滚方式、已有依赖和备份，以及是否改变原数据库，必须有具体方案并在用户决定后单独处理；当前不声明现场可开通。

## 验证与准入

本候选需独立 Architecture Review、执行 Issue 的 Design Basis / scope 及 `IMPLEMENTATION_READY` 后，才可修改正式生产路径。准入前允许明确标为非正式、不得合入的隔离 Spike。必要验证应在任务专用 PostgreSQL、合成凭据及本地模型中运行：完整 Agent 与内容 Chat 同时装配；内容路径按范围完成到 Review/Apply；原标题及其他已装配入口的装配/行为不回归；不同企业和缺组件拒绝；轮换、预算、权限及同键恢复沿原合同；不接原实例或真实 provider。验证仅证明被测组合，不证明真实价格、真实凭据权限或用户验收。

独立架构评审核对设计提交 `6c69c9c9c2c911491ddaeb4b218893187f67f548`，结论：零设计 BLOCKER，适用有界隔离实现可进入 IMPLEMENTATION_READY，待 #1242 同步。实施须验证完整三层接线、各模式负向拒绝、同企业唯一文本选择及一致连接/参考价、共享 Review 的作用域和撤权；均为 IMPLEMENTATION_TEST。现场 schema 与有效汇率为独立现场前置，不包含在代码 Ready 内。原实例五类 Chat 记录为零不代表所有 Chat 表为空；方案前还须核对 metadata_audit 和 task_action_receipts。

开通方案需列出准确企业、模型、用途 binding、当前官网参考价/有效汇率、每次请求上界和建议预算、schema 方案、回滚方式及待用户决定的实际变更/真实调用；既有 15.445282 AI 点预留不动。

## 非正式隔离 Spike（2026-11-11）

历史非正式 overlay 实验及完整验证限制见[固定记录](https://github.com/henryxu1008/shuomi-ai-commerce/blob/10f475bf5f3c170b1f6442dfe48da9dc10a63f05/docs/architecture/domains/workbench/chat-content-full-runtime-coexistence-candidate.md#非正式隔离-spike2026-11-11)。实验不构成正式实现或部署入口；后续 [#1243](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1243) 已合并，使用专用 PostgreSQL 与合成模型的业务链验证、进程内 composition 冒烟和真实运行仍分别记录。不得据旧 Spike 重开已交付的接线任务、放宽模式/授权或修改保留实例。
