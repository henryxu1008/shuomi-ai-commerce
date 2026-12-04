# 阿里云百炼 Qwen4-Max 平台文本渠道

2026-12-04 · [#1735](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1735) · Independent Architecture

## 用户结果

用户决定 35444 首批平台文本试用先用千问。平台管理员可登记「阿里云百炼文本」、保存该渠道报价，在真实核验后向指定试用企业开放 `qwen4-max`。企业从「企业模型与服务」选择型号并完成已开放的普通文本操作，按现有企业 AI 点数规则结算。

首轮只覆盖北京地域业务空间、一个型号、同步普通文本和标准处理档。生图、视觉、工具、流式、跨请求会话、自动切换、其他地域和全企业默认开启在范围外。数据基线沿用全新系统，Legacy decision 为 N/A。

依据为 [用户选择与执行范围](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1735)、[平台渠道合同](platform-model-channels.md)、[多型号架构](configurable-text-models-design.md)、[官方 Responses 既有实现](openai-direct-responses-text.md)及[企业共享模型与参考价](../../enterprise-shared-model-configuration.md#当前阶段决定参考价与估算2026-11-04)。

## 厂商合同和已验证范围

- 北京业务空间使用 `https://{WorkspaceId}.cn-beijing.maas.aliyuncs.com/compatible-mode/v1/responses`。请求固定 `qwen4-max`、`reasoning.effort=medium`、`store=false`、`background=false`，同步文本，无工具、历史响应或缓存写入参数。百炼将 `medium` 映射为 `high`。按官方合同，思考与正文共享 `max_output_tokens`，最小值为 16。[百炼 Responses API](https://help.aliyun.com/zh/model-studio/qwen-api-via-openai-responses)
- 2026-12-04 供应商直连：32 Token 请求返回 `incomplete / max_output_tokens`，88 输入、32 输出和 120 总量，输出全部为推理。512 Token 请求返回 `completed`，103 输入、22 输出和 125 总量，14 个推理 Token 已包含在输出内，合成商品字段正确，回包含 `service_tier=default`、`background=false` 和 `store=false`。32 Token 试探未显式传 `store=false`。隔离实现按明确发送该参数的合同覆盖两条路径，真实部署凭据仍需独立核验正常、截断以及实际启用用途。
- 北京标准价的当日参考为每百万输入 Token 人民币 10 元、输出 30 元，输入以模型返回的基础计量为准，输出推理只计一次。此值是参考价来源，实际免费额、优惠和账单按供应商记录认定。[Qwen4-Max 模型与价格](https://help.aliyun.com/zh/model-studio/qwen4-max)

## 归属与调用路径

| 事项 | 归属与实现 |
| --- | --- |
| 渠道和密钥 | `channelcredential` 新增平台专用登记类型 `bailian-responses-v1`，供应商 `bailian`、渠道 `bailian-responses`、地域 `cn-beijing`。新增表单取管理员填写的北京业务空间地址和平台专用 API Key，复用同一加密存储、命令回执和密钥版本。表单可填写标准业务空间 HTTPS 地址，后端规范化为唯一的 `/compatible-mode/v1` URL。只接受符合规则的单一北京 workspace 主机标签和官方域名；拒绝图像端点、公共 DashScope 域名、非北京地域、非标准端口、用户信息、查询、片段及编码路径。业务空间地址不可通过改名或授权变更；另一个地址需另一条渠道。 |
| 价格、发布和资格 | `routeconfig` 沿用平台渠道按型号发布、价格表、企业选择和 `SharedTextReader`。取仅匹配连接、厂商 `qwen`、北京、`standard-sync`、`qwen4-max`、同币种 CNY 身份汇率与 `reference-text-totals-v1` 的有效连接专属价目。人民币费率取现有冻结价目，直接作为成本检查和点数参考，无需新增汇率事实。部署证据记录准确端点摘要、连接、Key 版本、型号、标准档、已核验用途、输入输出界限和证据版本；证据不存价格和凭据原文。 |
| 外发 | `aicapability` 的原资格与预算 → `einomodel` 的独立百炼策略 → 现有 Responses SDK 和 `GuardedClient` → 限制公网地址的注册渠道运输 → 百炼 → 原普通文本调用方。复用现有连接版本复验、有效期限和字节界限、一次受控发送、SDK 零重试和禁止跳转。线路检查要求 URL、TLS Host 和实际请求路径与当前登记和准入证据一致。仅允许纯文本系统与用户输入及经验证的同步请求字段。 |
| 存储与结算 | 复用原 Invocation、企业点数预留和一次结算。增加渠道登记约束由现有 schema owner 在新装和显式准备入口处理；已有登记、价格、选用、点数历史和恢复责任沿用当前合同。 |

## 权限、计量和失败处理

- 仅平台管理员登记和显式发布。目标企业必须通过现有文本资格的全部普通用途，企业用户仅能选本企业与本人获准的渠道。平台通用配置、旧渠道或其他企业的 API Key 不得充当百炼准入证据。密钥轮换与撤权使旧证据失效，发送前再次校验。
- 每个用途以现有输入、输出、费用和点数预算与已核验的供应商上界取交集。初版仅准入现有产品可接受的数值，输出至少 16、最多 4096，输入不得超过已核验的上界和既有适用限制。对不足预算或费用上限的用途显式保持不可用，由实际请求和预算测试确定可用数值。
- 仅接受确切响应 ID、型号、同步终态、标准处理档及显式非负一致的输入、输出、总用量。已回报的推理计数应在输出范围内。终态完成且业务校验通过才交付正文。触顶返回 `incomplete` 且有可信用量时走原已观测失败，业务保持未完成，按原规则结算一次；不交付截断文字。缺失、矛盾或超预留计量、终态不明、403、重定向及网络失败继续保留原预留并待核对，沿用现有负责人和原请求身份。
- 同一个请求键继续沿用原调用摘要、原回执和同键异载荷拒绝规则。保存、核价、撤权和发布不调用模型。已发请求继续使用冻结价目和当次密钥身份，重启、取消或重复请求不自动发送。供应商错误轮廓留在现有诊断中，结果待核对继续沿用现有用户提示。

## 验证

先用合成接口验收捕获尚未支持的百炼路径，再补实现。覆盖固定端点、保存与发布零调用、正常／截断和超限计量、错误地址／凭据／用途、连接价和预算、撤权及无重复发送。保留旧 OpenAI、GRSai 和生图的测试预期。必要时复用隔离 PostgreSQL 检查登记、价格、发布、选择和原点数账本。

代码及隔离验证通过后，35444 的实例更新、专用密钥录入和指定企业试用按实际授权执行。先通过真实运营路径验证用户选用、正文和点数回执，再决定扩大企业范围。供应商直连证据和内部点数结算分别记录。
