# 商品业务本体与决策模型：最小接入候选

> Design Basis: **Independent Architecture / DESIGN_CANDIDATE / NOT_IMPLEMENTATION_READY**。2026-12-11 用户决定引入两种能力；[执行候选 #1987](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1987) 持范围、证据及评审。基线 `594417ff1fe64d85dd58c7675391e4403bfc7868`。此文不是生产实现或付费授权。现有 [路线图 #1859](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1859)、#1842、#1946/#1947、#1781/#1795 的 Writer 和批准范围不变。

## 用户结果与选择

在正常硕米 Chat 中针对已保存商品发起内容或 Shopify 刊登操作，准确理解商品及已有成果，提示真实缺项或下一步，沿原审核、草稿和回查入口继续。采用 Palantir 的对象/关系/动作语义思想，但不部署 Foundry、不建设图数据库。采用 OpenAI Decisions 的有限选项判别能力，但不是新 Agent 或业务规则引擎。两项独立可用；确定操作不调用决策模型。首片范围是普通会话、已授权自有商品及现有 Shopify 刊登能力；不是第二平台上线。普通内容与项目共享原业务能力不变。

## 业务本体：原领域事实的轻量语义投影

| 对象/关系 | 原权威与动作 |
| --- | --- |
| 商品、版本、来源、SKU 与规格 | Catalog/Collection/SRC 的准确 ProductKey/版本/来源；读取、核对必要事实 |
| 商品 → 素材 | 原 Asset 与商品版本的引用；现有图片能力 |
| 商品版本 → 提案、审核、采用版本 | Review/Catalog 的准确关系与人工采用 |
| 店铺 → 平台绑定 | Store/Marketplace 的当前授权、店铺身份与版本；规则查询 |
| 商品版本 → 刊登目标、草稿与提交回执 → 店铺 | Listing/Submission 原准确关联、确认、结果及 UNKNOWN 回查 |

依赖 [事实边界](../../project-boundaries.md)、[Tool 合同](../../commerce-tool-foundation.md)、[Workbench](../workbench/README.md)、[统一商品内容](../workbench/unified-saved-product-content.md) 和原 Listing/Marketplace 合同。Application 通过现有窄读取端口构成必要的业务对象、关系及可用操作视图。优先复用准确类型和原 schema；只有实际消费缺口才补代码拥有的薄描述。未知/不适用/撤权/不可读按原 owner 表达，不从名称或模型猜关联，不把整库复制到模型上下文。操作候选从当前已开放能力及服务端可信 scope 形成；当前可见不代表授权发送或写入。原 owner 重验版本、关系、实时授权及业务确认，任何写入、发布、审核、点数和回查仍走原入口。无新存储、图索引、通用 DSL、动态 Registry、跨租户查询或本体管理页面。

## 决策能力：替换已有有限分类

实际 [einorouter/router.go](https://github.com/henryxu1008/shuomi-ai-commerce/blob/594417ff1fe64d85dd58c7675391e4403bfc7868/internal/integration/aiworkbench/einorouter/router.go) 的 PrepareChat / Router.Decide 通过 GovernedText 生成 JSON kind/status；[Chat Turn](https://github.com/henryxu1008/shuomi-ai-commerce/blob/594417ff1fe64d85dd58c7675391e4403bfc7868/internal/app/httpapi/ai_workbench_chat_turn.go) Admit/Decide 冻结 envelope、profile、quote、InputHash、Invocation 和实际预算，且部分技能创作共享同一计价/任务余量。不能把新 API 当作同一种 ChatModel 或直接改型号。现有 `go.mod` 为 Eino v0.9.21、openai-go/v3 v3.42.0；正式支持 Decisions 的最小 Go SDK 固定版本、许可、编译与依赖风险待核实。先复用官方 SDK；不为此全仓升 v4、手写传输 SDK 或另建发送器。

- 首个协议能力是 **choice**；将已有 PRODUCT_TASK / CLARIFY / STORE_OVERVIEW 的 ACTIVE、ALL_NON_DELETED 映射为固定允许项，经原 typed StoreRoute/ParseDecision 等等价业务校验。CREATE_TITLE_SKILL 仍须准确 creator、CreatorOnly 和现有下游共享预算条件。首片仅选能证明不涉及技能创作及混合计价的正常独立意图入口；不得因试点禁用原技能功能。若无法从现有入口可靠区分范围，暂停该接缝，不扩大功能。已明确操作直接沿原能力，不能增加分类调用；不强制本体和模型同时执行。
- 服务端冻结准确用途、渠道/凭据/协议/模型、完整输入与 question/候选、阈值版本及原调用身份。模型只提供选择与不确定性，不能选商品/店铺身份、模型、预算或调用参数。无效、歧义或低置信度经原安全澄清路径；阈值需要标注样例校准，概率不是实际准确率或权限。验证答案名、类型、合法选项、分布/范围及原 scope。后续实际需要才接 predicate/score，不能用模型替代利润、权限、平台确定规则。
- AI Capability 持原资格、发送、预算及可信用量，Resource 持原预留/结算。Decisions 是不同协议与收费形状；核对原类型能否准确表达输入、缓存读写、无输出收费、未知及风险。若不足仅补必要接缝并独立复核，不套 Responses 价目，不新增账本。原同键冲突、最后权限、原子预留、一发、超时/UNKNOWN、已发回查保持；关闭 SDK 隐式重试，不自动调用生成模型兜底。新协议经明确配置发布资格，原冻结请求按原记录处理，不增加兼容重派。
- 参考 [AI Capability](ai-capability-platform.md)、[Eino 准入](eino-model-admission.md)、[授权内执行](agent-authorized-budget-execution.md)、[跨阶段预算](workbench-task-model-budget.md)、[企业自有用量](enterprise-owned-model-usage.md)。当前仅设计；真实容量、费用、资格与质量未核验。

## 最小验证与停止点

A. 使用原 HTTP/隔离 PG 和真实领域读取验证两件合成商品：准确版本、SKU、素材、采用结果、店铺与既有草稿；缺项、权限撤回、版本变化、跨租户、关联缺失和原草稿续接按原合同；明确业务零额外模型调用。若原读取已满足则不引入额外公共本体结构。

B. 以原正常分类入口和既有测试，对照现有生成路由及官方 SDK 隔离传输；验证固定选择、歧义、多意图、注入、越权候选、非法答案、权限撤回、并发同键一次派发、超时未知/用量错误、原结算与恢复。用标注样例分别报告正确、错误路由、澄清比例和延迟/费用指标；替身仅证明工程合同，不证明真实质量或实际节省。资格、价目、可信用量或任务共享预算不足即不开放。禁止新验收平台、真实调用、数据库迁移、实例/密钥/额度或店铺操作。独立评审确认最小接缝及准入后再派实现，现行交付继续，不以本候选为全局前置。

## 上游依据

- [OpenAI Decisions](https://developers.openai.com/api/docs/guides/decisions)：当前 gpt-6-luna，POST /v1/decisions，三类问题及概率/置信信息；官方价目仅参考，不是本系统发布价。
- [OpenAI Go SDK](https://github.com/openai/openai-go)：正式组件版本待锁定验证。
- [Foundry Ontologies](https://www.palantir.com/docs/foundry/ontologies)、[Object types](https://www.palantir.com/docs/foundry/object-link-types/object-types-overview)、[Action types](https://www.palantir.com/docs/foundry/action-types/overview)：业务对象、关系与受控动作的设计参考，不是本项目运行依赖。
