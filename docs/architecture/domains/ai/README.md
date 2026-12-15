# AI 领域架构合同导航

按当前任务选合同；不授权实施或真实调用。业务事实归[项目事实边界](../../project-boundaries.md)。

## 当前合同：按实际任务选择

| 要解决的问题 | 权威合同 |
| --- | --- |
| AI 治理与事实归属 | [AI Capability](ai-capability-platform.md)；[领域边界](../../project-boundaries.md) |
| 企业模型配置、用途资格、渠道发布、凭据归属 | [模型与服务](model-and-services.md)、[企业统一配置](../../enterprise-shared-model-configuration.md)、[平台渠道](platform-model-channels.md)；多型号注册见[多型号发布](configurable-text-models-design.md) |
| #2095 2026-12-15 独立评审 `IMPLEMENTATION_READY`（限右列合同范围） | [业务用途选模与组合文案](platform-model-channels.md#业务用途选模) · [提供方目录、型号、能力及测试](model-connectivity-test.md#提供方操作) |
| 协议、容量、用途准入及适配 | [Eino 准入](eino-model-admission.md)；具体协议按准确冻结增量。[Provider-neutral 迁移](ai-provider-contracts.md)为历史依据 |
| 业务合同与模型解耦 | [模型无关商品规划](model-neutral-product-planning.md)、[#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781)；业务参数不派生供应商分支 |
| 通用 Agent 运行 | [Product Agent Runtime](../../product-agent-runtime-contract.md)、[#1795](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795)；ADK 为统一目标，现行准入及退役见原合同 |
| 发起任务、费用交互与原请求切换 | [授权内执行](agent-authorized-budget-execution.md)；原业务确认仍有效 |
| 单次文本容量、报价及严格/估算结算 | [单次模型预算](dynamic-text-budget.md)；仅适用其已准入范围 |
| 跨规划、生成的同一任务余量 | [跨阶段任务预算](workbench-task-model-budget.md)；原任务归属及用量事实，不是第二账本 |
| 各消费者动态分配与实际替代范围 | [动态分配](dynamic-agent-model-allocation.md)；仅相应增量，不外推全部入口已开放 |
| 渠道计量、预留及结算 | [企业自有渠道用量](enterprise-owned-model-usage.md)；平台点数归[原 Resource](../../unified-base-prepaid-resources.md)，估算风险按已批准合同 |
| 用户界面 | [现行在线原型权威](../../../product/final-ui-ia-authority.md)；不由页面反推权限或事实 |

以下专项只在实际消费者、协议或恢复涉及它时读取。业务语义归原领域，模型治理归 AI Capability，通用推理归 ADK，固定工作流归 Temporal。原冻结合同继续有效；交付、真实核验、部署分别查 Issue/PR。[旧索引与阶段说明](https://github.com/henryxu1008/shuomi-ai-commerce/blob/038175fec470b69b316ed5aa601f034d17f640fe/docs/architecture/domains/ai/README.md)。

## Provider 与应用执行生命周期合同

- [搜索服务首版](search-services-v1.md) — 公开搜索、原请求回读
- [模型与服务连通性设计](model-connectivity-test.md) — 只读连接信息
- [关闭新 AI 执行并保留配置和历史读取](ai-disabled-application-lifecycle.md) — 关闭新执行、历史读取
- [Qwen4-Max 普通商品规划与项目步骤的执行策略](bailian-product-planning-policy.md) — 普通商品/项目步骤原冻结策略
- [百炼商品规划格式核验](bailian-product-planning-verification.md) — 规划专项核验（#1804）
- [项目卖点的跨模型业务合同](model-neutral-project-selling-points.md) — 项目卖点合同（#1810）
- [百炼项目卖点两段格式核验](bailian-project-selling-points-verification.md) — 规划/生成两段核验
- [百炼卖点生成核验等待边界](bailian-selling-points-generation-timeout.md) — 生成核验等待与原单
- [原项目商品的单次百炼关闭推理核验](bailian-bounded-content-verification.md) — 项目限域试跑
- [正常商品内容的已确认卖点校验](direct-selling-point-evidence.md) — 普通 Chat 卖点证据与预检
- [工作台商品方案与卖点失败反馈](workbench-text-failure-feedback.md) — 失败及点数反馈（#1782 候选）

## 官方技能的受控准备与商品入口

- [官方模板自动准备](official-skill-automatic-preparation.md) — 固定发布包
- [官方技能直接处理已有商品](official-skill-product-entry.md) — 准确版本商品入口

## 图片方案与执行职责

- [通用图片模板与技能入口](generic-image-template-entry.md) — 模板与方法
- [Image Agent Workflow](image-agent-workflow.md) — Run/Plan/Slot、Temporal 与派发

## 图片语言与 API 最小权限合同

- [目标语言、已确认文案与不可变计划](image-text-language-confirmation.md) — 文案确认、冻结计划
- [图片事件表最小读取权限](image-api-event-read-permissions.md) — 事件表读取权限

## Image Agent 外部效果终结协议

- [效果终态与取消保护](image-agent-effect-terminalization.md) — 取消保护
- [外部效果收尾与预算结算](image-agent-effect-finalization.md) — 效果收尾与结算

## Image Agent 效果恢复及兼容协议

- [外部效果独立恢复工作流](image-agent-effect-recovery.md) — v3 原 UNKNOWN 回查
- [Image Agent Recovery and Compatibility](image-agent-recovery.md) — v2/v3、S3、lease/fence

## 图片预算准入与候选发布保护

- [Image Agent Budget Authorization](image-agent-budget-authorization.md) — 预算执行许可
- [Image Agent Candidate Release Gate](image-agent-candidate-release-gate.md) — 候选 worker 提升

## AI 供应商准入与受控绑定

- [DeepSeek 共享文字参考价准入](bailian-deepseek-shared-text-admission.md) — DeepSeek 参考价
- [GRSAI VIP 图片绑定](grsai-vip-image-binding.md) — VIP 绑定
- [企业自有 GRSai 商品图片渠道](enterprise-grsai-product-image.md) — 企业自有 GRSai（#1628）
- [企业 ToAPIs Flare 商品图组](enterprise-toapis-product-image.md) — 企业 ToAPIs（#1630）

## 人工智能体定制与原图恢复

- [智能体定制人工进度](agent-customization.md) — 人工定制
- [VIP 已付费原图恢复](vip-original-output-recovery.md) — 原付费结果恢复，不重发

## 百炼图片接线与 Google 标题传输

- [百炼商品图片接线 V1](bailian-product-image-wiring.md) — 百炼图片
- [Google Interactions 标题路由增量](product-agent-google-interactions.md) — Google 原生协议

## Image Agent V3 效果状态策略

- [Image Agent V3 Effect Policy](image-agent-effect-policy.md) — v3 效果 CAS、UNKNOWN

## 单商品图片可选模型路线

- [Single-product image plan optional route V1](image-plan-optional-route.md) — 单商品选路

## Product Agent 标题文本供应商治理

- [Product Agent 标题文本供应商可替换合同](product-agent-text-provider-neutral.md) — 标题文本 provider-neutral

## Eino 多厂商模型按需准入

参见上表 [Eino 准入](eino-model-admission.md)，按原协议、用途和版本核验。

## 指定企业私有交付与离线草稿质检

- [私有智能体交付合同](private-agent-delivery.md) — 私有交付
- [隔离离线草稿质检](private-draft-offline-trial.md) — 隔离只读试用

## 当前迁入的两份候选

- [标题对照的模型准入、固定组与批次预算](issue132-title-evaluation-admission.md) — 候选未准入，正式评测 NOT_RUN
- [标题先导的本机操作入口](issue132-title-pilot-local-entry.md) — 候选未准入，原键恢复

评测专项不是 AI 全域开发前置；迁移记录见 [#1357](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1357)。
