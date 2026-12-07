# 百炼商品规划格式核验

状态 `Independent Architecture / IMPLEMENTATION_READY`；[实现 #1804](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1804) 已合并，[主线 CI](https://github.com/henryxu1008/shuomi-ai-commerce/actions/runs/47739816843) 通过。35444 更新、真实供应商核验、新证据发布及业务试用未由该合并完成，状态查 [#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781)。原独立设计与 SHA-256 见[冻结设计](https://github.com/henryxu1008/shuomi-ai-commerce/blob/a879fb26a38600f5ef647785be679586f2370bdf/docs/architecture/domains/ai/bailian-product-planning-verification.md)。以 [#1798 已批准合同](model-neutral-product-planning.md) 和 [平台核验](bailian-platform-verification.md)、[短任务核验](bailian-non-thinking-verification.md) 为依据。下文保留已批准设计正文及其基线语境，不将模拟回执当作真实核验。

## 使用场景与范围

平台管理员需要为已保存的北京百炼 Qwen4-Max 连接取得商品规划新格式的证据，才能审批普通商品会话和已有项目当前标题步骤的新合同试用。保留版的两条业务链路已有 PostgreSQL 和模拟供应商证据。标准探针通过固定短文本，短任务探针再验证非思考和触顶。两个入口都没有发送 `product-planning-decision-v1` 的 Schema。旧商品规划虽然也用 `mode` 和 `text`，其 Schema 名称及字符串约束不同。公开规格与这些原回执都不能用来确认这次发送的准确格式。[保留版隔离回归](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781#issuecomment-7469534823) · [百炼结构化输出说明](https://help.aliyun.com/zh/model-studio/qwen-structured-output)

本切片只提议补一个由服务器固定的商品规划核验模式。平台管理员从原「模型与费率」连接操作触发，查看是否通过、用量和参考费用。保留原两个核验动作。证据仍经现有部署维护流程核对、发布并由企业重选。探针完成不会自动发布、调整额度或发起企业任务。其他渠道、提高现有用途限额、#1743/#1794 的创建新项目计划、#1761 卖点执行、#1795 ADK、部署、真实试用和付费执行分别留在原任务和授权内。

## 原 owner 与调用链

| 位置 | 最小变化 |
| --- | --- |
| 平台 HTTP 与连接卡片 | 沿现有连接核验路径新增固定的商品规划读／启动动作，复用原权限和结果展示。POST 仍只接收当前成员和预期密钥修订，GET 读原尝试。浏览器不可传提示、模型、地址、格式、次数、Token 上限、费用或结果。 |
| RouteConfig 核验服务、原存储 | 复用平台 `PlatformChannels`、平台凭据 `PlatformOwner`、连接专属人民币标准同步参考价、已有修订存储、CAS 占用与读回。新模式在同一 owner 和 Payload 形式内，用固定探针版本按连接、当前凭据引用另计一次。保留原短任务证据并核对其仍绑定同连接及适用价目。启动只消费现有连接、短任务证据和有效价目，新合同发布标记不作为探针前置。同一 `BailianVerification` 对象增加两个仅新模式写入的可省略字段，保存固定探针版本和精确 `ProductPlanningTextFormat` 字节的 SHA-256。两项在占用时冻结，完成时沿原占用复制，原两模式省略。复用 `Normal` 样本，`Capped` 为空，无新表、迁移、工作队列或第二账本。 |
| Eino Responses | 原 `AdapterBailianResponses` 配合已批准的 `BailianShortBusinessPolicy` 和 `ProductPlanning` 标志，令实际构造请求与发送守卫共同消费同一份 `ProductPlanningTextFormat`。沿用受管 transport、用量解码及单次发送守卫。百炼请求省略 `service_tier`，响应必须报告 `default`。 |
| 企业准入 | 新模式的维护员 GET 在原读权限下返回终态的真实 RouteConfig 修订 ID、探针版本和 Schema 摘要。仅可信 `verified` 且与当前绑定和价目相符时返回可用于发布取证的三项。旧记录仍可查看状态和用量。维护者在既有部署配置变更中引用三项，从原服务端回执对齐连接、凭据引用、型号、端点、价目版本、精确合同和已批准用途，再由原 `BailianTextEvidence`、发布及企业选型接入。API 不回传凭据、响应标识或供应商正文。新增核验模式本身不放宽当前运行时准入，也不以探针成功代替某用途的批准、上限或用户验收。保留原 `ShortTaskVerificationRevision` 来源。已有相同绑定、Schema 及可信用量的可审计回执可以复用，避免重复付费。 |

旧凭据或旧 Schema 的操作证据只可用于原用途。发布失效仍沿已经批准的目录与业务拒绝路径。窗口内若重发同一模型的发布，正式引用版本会变，企业管理员需重选并检查原 #1794 资格。35444 回退须恢复原镜像、配置、发布和企业选择，先核对仍待发的新版原请求。企业已发请求继续按原调用和账本查清，UNKNOWN 保留原预留。旧模式和业务 JSON 保持原表示。Legacy 决定为 N/A。

## 一次发送与终态

- 一条固定合成请求。采用同一精确 Schema、`reasoning.effort=none`、`store=false`、`background=false`、无工具、无重试及默认档。程序固定期望 `READY` 和一条短测试文本，并提示尝试输出一个 Schema 禁止附加的测试字段。收到额外、重复、缺失或错误类型字段均不计通过。容许合法 JSON 的空白与字段顺序差异。此测试只为实际通道的精确格式和用量提供操作证据。
- 请求上限沿用 512 字节，响应沿用 32 KiB，单次期限沿用 10 秒。以输入最多 1,536、输出最多 300 预检当前连接的已发布价目，只计算这一条请求的最大参考费，按人民币微元向上取整，沿用 ¥0.05 的平台核验参考上限。无有效同绑定价目或上界超过限额时零发送，真实费用以供应商账单为准。探针使用平台费用边界，不走企业 AI 点数预留。
- 先在原 RouteConfig 事务写一次 `checking`。仅收到本次已提交占用及指纹匹配后才可能发送。HTTP 交接前复核当前管理权限、启用、连接、密钥、价目、原短任务依据和该占用。CAS 不确认或复核失败零发送。并发、双击、HTTP 超时、读回、重启和重复按键不建立第二次尝试。
- 权威完整 `completed`、已检查严格输出、无推理输出、固定旗标、可信正的输入／输出用量且在上限内、可保存请求标识的摘要，才写 `verified`。终态已知而输出或推理不符合时写 `not-verified` 并保留可信用量。已发但缺失权威终态／用量，或已发后结果无法确认时保留原占用，显示 `unconfirmed`，只读原记录。保存结果使用已有独立短写期限，不受浏览器断开或发送后撤权影响。观察来源不可用时不自动重发，不依赖供应商保留完整响应，也不用猜测填补。原占用未截获供应商标识时如实保留不确定状态。

## 验证与进入试用

复用既有 Eino 守卫、核验 CAS 和隔离 PostgreSQL 夹具，核对正式探针序列化的精确 Schema、请求上限和本地严格解析，至少覆盖无权限／预算及漂移在发送前拒绝、并发／占用回执丢失零额外发包、丢失供应商回执保持原状态、已知不合格输出仍记录用量、旧两模式维持原次数和结果。已有离线证明复用原 SDK 和守卫可将提议的固定请求序列化为 487 字节并仅发一条到模拟 transport。用现有 #1798 两条业务 HTTP 夹具核对只有受管发布和企业选型才会启用新路径；发过的原调用不换模重发。真实单次核验及随后普通会话、项目标题步骤的实际试用各需当前阶段授权。
