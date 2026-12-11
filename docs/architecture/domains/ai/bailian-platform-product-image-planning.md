# 百炼作为图片智能体的平台默认多图判断

关联 [#1908](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1908) 与[图片自主规划合同](autonomous-product-image-planning.md)。基线 `594417ff1fe64d85dd58c7675391e4403bfc7868`。**Design Basis: Independent Architecture。Admission Status: IMPLEMENTATION_READY。** 独立架构复核确认复用已有固定分配与结算，明确保留 Flare 与原未知结果诊断边界。

## 产品结果与范围

按用户最新决定，先选择北京百炼 `qwen3.8-flash` 做多图判断。管理员在现有平台配置中发布一份默认路线，已获商品图片功能权限的企业共用，各企业按各自实际用量扣点。复用商品详情和现有任务审核界面。已有证据足够时无模型请求。需要判断时，按准备好的原图实际张数与顺序送出，按照原业务合同只补能确定的缺图。缺项不确定时继续提示用户，原图和补图沿原入口合并审核一次。整套重做仍由用户明确选择。

本批增加候选渠道和离线验证。正式发布仍需同区域、可用于平台用途的 Workspace API Key、当前有效价目及更新实例的适用授权。没有对 GRSai 自动回退，现有 GRSai Flare 生图及企业自有渠道权限、其他试用、边几及鞋架原账本与回执不变。此设计不执行原任务、账务恢复、真实生图或部署。

## 现有事实与复用

[隔离回执](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1908#issuecomment-7624864513)记录同组六张合成图、完整 `product-image-plan-v2` 严格模式。百炼北京 Chat Completions 返回 HTTP 200，10.602 秒，3,513 输入、1,260 输出、缓存 0，正常结束且通过现有字段、图位和来源校验。对应公开价目估算 ¥0.0062124，供应商实付未核。现有百炼文本登记用同一个官方 Workspace 地址，但正式文本走另一个协议入口。现有平台多图判断只准入 OpenAI 官方和 GRSai 原生，当前配置不能直接切到百炼。

复用 RouteConfig 原平台默认 publication、ChannelCredential 原百炼 Workspace 注册与密钥版本、PriceCatalog、当前 Workbench 任务与 ImageAgent 校验、Invocation 与 Resource 原账本。Wire 层使用固定 `cloudwego/eino` v0.9.21、`eino-ext/components/model/openai` v0.1.13（Apache-2.0）和 Eino 当前受控 HTTP 客户端。该组件已支持 Chat Completions 多图、输出 Schema、`MaxTokens` 与 ExtraFields，无需额外 SDK、供应商子智能体、第二份通用提示词或新任务/账表。依据：[模型、北京价目](https://help.aliyun.com/zh/model-studio/qwen3-8-flash) · [多图处理](https://help.aliyun.com/zh/model-studio/vision) · [结构化输出](https://help.aliyun.com/zh/model-studio/qwen-structured-output) · [兼容 API](https://help.aliyun.com/zh/model-studio/qwen-api-via-openai-chat-completions)。

## 调用、计费与恢复

- 配置资格按用途绑定已启用的平台百炼登记、官方北京 Workspace HTTPS 地址（现有验证器）、精确模型、发布版本、有效价目及凭据版本。相同登记的文本路由仍走 Responses；视觉资格只用于正式商品多图，使用固定 `/compatible-mode/v1/chat/completions`。价目独立按视觉用途匹配其注册渠道、精确模型、北京、CNY 和同步服务。企业无权借用平台 Key 配置自有视觉渠道。
- 复用已有 v2 冻结的输入、提示、图位与业务解码器。原生 GRSai 和百炼共用一个根据当前图位与允许证据构造的 v2 Schema。百炼协议层传现有图序、`json_schema` strict、`enable_thinking:false` 和最多 2,048 输出 tokens。禁止 tools、stream、自动重发、跨路由和外部图片 URL。响应模型、唯一正常完成结果、来源与图位由现有受控执行链与业务验证约束。保留现有最多 8 张、原图分析副本总字节和请求线长限制，按实际张数处理。超过业务输入限制走现有反馈。
- 复用已有固定多图分配和 Resource 预留、按量结算，无需 GRSai 估算共享风险池。仅允许供应商默认普通图像分辨率（每图书面上限 2,560 视觉 tokens，现有 3,001 每图保守余量可复用），禁止 `detail:high`、高分辨率与放大像素参数。预计输入包括文本和实际 Schema 序列化字节、既有 framing 与每图余量。报价与 wire guard 拒绝超过该预算的实际载荷，重新验证用量上限后结算。价目按正式当前来源冻结，普通/缓存输入同口径的 CNY 费率优惠按已观测缓存数量结算，预留按非缓存价格。使用现有 InputText/CachedInputText/OutputText 分区算术，百炼回包适配须验证明确总量、输入图文拆分、缓存子集、输出和未知计费维度。仅当文档证明某个省略的子项确为零时才可按零；否则用量未知。对照的 3,513 为输入总量，不把 2,178 图像计数再加一遍。价格事实与实付账单是两个证据。
- 可用性检查和任务创建均沿已发布的 Flare 生图配置。测试需验证另一个生图选项在前时仍选择 Flare。调用前复核授权、现行发布和来源，与任务、已冻结路线和正式预留绑定。未发送走现有释放。发送后错回执、缺量、超额或超时沿原 Invocation 未知状态保留预留并留已有诊断证据，已知终态按原机制持久化可核对的请求号与用量。禁止把未知当作零。现有 GRSai 继续原任务只认该渠道的拒单零费证明，不能借新渠道发边几或清掉其预留。成功返回经业务验证和原任务收据归档，不能再触发第二次判断。授权撤销、来源变化、重复点击和不同企业不得借默认渠道绕过。

## 验收

测试中使用已保存回包作为 wire/usage 样例，再从原入口离线检查图够用零调用、六张合成图严格 v2 与一张缺图、其他图数、证据不充分、一次授权一次审核和同一任务实扣与回读。用模拟供应商复核北京端点、固定请求及全部相关计量字段，检查企业隔离、失效价目、余额不足、缺失/越界用量、重复、撤权情况。验证百炼的登记仍可按原文本准入使用，现有 GRSai 回执保留原行为。可复用既有业务验收，增量集中在新协议、价目、路由和结合处。
