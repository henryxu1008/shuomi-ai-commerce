# 商品业务本体与决策模型：现行架构

> 新业务派发适用[平台业务预留合同](../../unified-base-prepaid-resources.md)及[费用上限规则](../../domains/ai/platform-model-channels.md)（#2552）。涉及原直扣及独立用途点限必填的条款仅用于追溯，其他权限和历史结算约束继续有效。

本文记录硕米已采用的职责分工和 Choice 首片的边界。不授予新的执行权限，也不替代 [#1987](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1987) 的交付、上线和真实试用验收。

## 1. 从用户目标到业务动作

用户在 Chat 中选定商品和店铺后，应能在原消息核对商品版本、当前刊登阶段和原回执，并从已有结果继续。参数明确、权限具备的动作直接交给原业务服务；不为了分类而额外调用模型、生成计划或创建项目。确有歧义时，先判别意图；不能确定时，请用户澄清，而不是猜测业务对象或执行副作用。

| 职责 | 现行边界 |
| --- | --- |
| 业务本体 | 将现有领域事实投影为与当前任务相关的对象、关系、阶段和可解释的下一步。只读，不授权、不执行。 |
| 决策模型 | AI Capability 内受管的有限选项判别。只返回服务端允许的意图，不能生成任意业务命令、权限结论或工具参数。 |
| Agent 与工具 | 需要跨步骤执行时用 [Eino ADK](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1990) 编排，复用现有 Commerce Tool 和领域服务。单次 Choice 分类不需要启动 Agent Runner。 |
| 发送、结算与恢复 | 复用 [#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781) 的共享发送治理及原 Invocation / Resource；不建独立账本、派发器或恢复队列。 |

## 2. 业务本体：原领域对象是唯一事实源

| 对象与关系 | 权威来源 |
| --- | --- |
| 商品与版本、SKU、规格、素材 | Collection 提供已选商品关联；Catalog 提供有效版本和商品事实，素材沿原 Catalog / Asset 引用与权限读取。 |
| 内容提案与采用结果 | Task、Proposal、Review 和 Catalog 的准确版本及引用。图片存在不等于已采用；原刊登关联已有的标题采用事实，不推断其他字段已采用。 |
| Chat 消息 → 选定商品和店铺 | 原 MessageListingBinding 及当前会话、组织成员和店铺授权。按 ID 和版本关联，不按名称猜测。 |
| 刊登阶段、草稿和原回执 | 原 Listing / Submission。历史回执证明历史动作，不代表平台上的当前状态。 |

[首个消费者已合入：原 Chat 刊登卡片 #1999](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1999)。它能在原消息核对绑定商品和版本，即使尚未创建刊登资料，也不另找商品。不知道准确版本时如实显示待核实；授权撤回不显示新增事实，原操作权限和后端复查不变。本次新增的是本地只读投影，不新增模型、远端查询或业务写入；原显式远端核验保持原合同。

后续场景复用这些领域对象和关系；出现第二个真实消费者时再决定共享接缝。不引入本体数据库、通用注册中心或第二份商品事实。

## 3. Choice：在普通 Chat 内做有限判别

[受管协议 #2000](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2000)、[正常入口直扣 #2006](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2006)及[普通 Chat 入口与百炼适配 #2012](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2012)已合入。完整 Choice 模式下，已选用 Choice 的普通 Chat 从原 `/intent` 发起；等价的纯内容 `/turns` 提交关联同一原命令、请求键、输入指纹和 Invocation。显式店铺读取、已明确的技能、修订和已有任务不强制经过 Choice。[#2026 的独立试用装配](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2026)只允许从 `/intent` 发起新 Choice；`/turns` 与 `/messages` 不发送新请求，只保留原键回读与恢复。

- 服务端持有固定候选并映射回原 StoreRoute 结果：仅营业店铺概览、全部未删除店铺概览、商品任务或澄清。用户文本是判别输入，不改变候选、身份、权限或用途。不为分类发送全量商品或工具历史。拒答、非法结果和缺失答案不冒充澄清或成功。
- 业务层只看类型化 Choice 和归一后的业务结果；供应商协议和用量解析留在适配器。当前试用选择[北京百炼 System One 正式 `decision-model`](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1987#issuecomment-7646829180)，按其明确返回的 `usage.input_tokens` 计量；其计量规则不覆盖其他供应商。Predicate 和 Score 等出现真实消费者才建设。
- 走原共享发送门和受管传输，[#2024](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2024) 已合入，默认不启用真实发送。沿 [#1997](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1997) 按可信实际用量结算，不恢复旧报价、预留或强制任务费用预算。用量可信时，拒答或非法 Choice 按失败结算；合法零扣费也要有原回执。发送事实、用量或结算结果无法确认时，按 UNKNOWN 处理，沿原键回查，不重发；已选用 Choice 的新请求不因准入缺失、撤回或失败回退旧分类。历史调用按原合同回读，不重建。

## 4. 价目、用途批准与真实发送分开

1. **发布价目**只确定适用的计价规则，不是用途批准。
2. **发布或撤回用途批准**限定当前企业、普通 Chat 的 Choice 用途及准确的端点、凭据版本和有效价目，不等于开启执行。仅会话模式下独立发布与撤回这项批准的代码已通过隔离验证并由 [#2031](https://github.com/henryxu1008/shuomi-ai-commerce/pull/2031) 合入；这不等于现场已更新、已发布批准或已开启发送。现场验收仍归 [#1987](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1987)。
3. **开启真实发送**是独立决定。运行侧须配置执行入口，并经现有权限、用途、付款和共享发送门复查；当前资格失效应停止新发，不能抹除已发账务或授予原结果读取权限。

工程验证与现场验收分开：隔离 HTTP、PostgreSQL、供应商替身证明原入口、同键单发、正实扣、零实扣和 UNKNOWN 恢复，不证明真实模型质量、真实费用或现场已启用。35444 的运行状态、已发布价目和实际授权见 [#1987](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1987)，不在本文重复维护。

## 历史证据

[原始提案与评审 #1988](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1988)保留 A、B1、B2 的独立设计决策。早期 OpenAI Decisions 验证和 [#1992 SDK Spike](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1992)是历史技术证据，Spike 不得合并，也不代表当前选型或真实发送验收。
