# Fixed Mini text diagnostic

## 37544 内部试用增量 · 2026-12-19

用户授权的一次手动试验沿用下方 #2135 的固定 Responses 样例。仅在此次明确授权的部署中替代原来的隔离装配限制。正常应用默认关闭。设计已独立复核为 IMPLEMENTATION_READY，应用、价格锁和恢复演练需另行复核后才可更新 37544。真实请求仅由用户本人点击。

- 在平台设置的 OpenAI 官方账号选择 `gpt-5.4-mini-2026-03-17`，按钮旁先说明固定消息、次数、费用承担与上限。点击「测试模型」后同源读取短时报价，立即按原号提交。使用 `Reply only with OK.` 和 `Reply with plain text. Do not use tools.`。页面打开、保存、登记、重新查看均不调用模型或目录。不同账号、成员、密钥版本和价格版本不得借用授权。
- 运维环境 `SHUOMI_PLATFORM_FIXED_MINI` 只接受 [FixedMiniActivation](../../../internal/integration/aicapability/routeconfig/platform_mini_activation.go) 的准确字段。限定应用组织、项目、用户、成员、连接、凭据修订、资费引用与版本、至多 24 小时时段以及本次事务返回的对象标识。实际计费使用账号所有者确认的已保存密钥默认项目，平台承担 Global Standard 费用。密钥只在现有受限 reader 中读取，不进入该环境值。应用项目与供应商计费项目必须分开核对。
- [固定快照和单价](https://developers.openai.com/api/docs/models/gpt-5.4-mini)按每百万输入 0.75 美元、输出 4.50 美元复核，以全价输入计上限。签名报价只允许先核量。原平台账本占用同一账号唯一一次后才允许一次[同参输入核定](https://developers.openai.com/api/docs/guides/token-counting)。该操作[不收费](https://help.openai.com/en/articles/4936856-understanding-and-counting-tokens)。准确结果为 1 至 128 时在相同记录中原子保存并再次验证身份、价格与有效期，然后才可生成一次，输出限 32，平台预算为 240 微美元。核定失败、超限或写入不确定均不生成。总时限 20 秒，用量核定和生成分别至多 6 秒、8 秒。未收到明确结果时只按原号查询，绝不另起请求。只有返回 OK 且用量合格才报成功。拒绝原因和费用待核实分开说明。
- 备份并验证恢复后在原库同一事务依次运行三个原账本准备入口 `PrepareInvocationDirectSettlement`、`PrepareInvocationSharedDispatch`、`PrepareInvocationPlatformVerification`。恢复安装身份和安全搜索路径后执行 `PrepareFixedMiniPriceFenceV2`。不改原价格表权限，不给运行角色增加私有 schema 权限。提交确认后按原角色复核账本、恢复预检和受限价格函数。应用启动不执行数据库变更。应用回退保留账本和原号，不删除可能已发生的外发记录。不改变企业开放、企业点数或业务准入。

## Isolated contract

- The test fixture mounts GET and POST `/platform-channels/:id/openai-fixed-mini-diagnostic` within the existing maintainer scope; no UI or BFF route is added. GET quotes only the fixed wire; an explicit POST carries the signed expiring quote, current member/model/credential versions, and an original UUID key. Funding is the platform payer, separate from any enterprise budget.
- New quotes default to Responses using the pinned OpenAI SDK serializer and a fixed synthetic prompt. The old Chat Completions wire is preserved for an explicit legacy approval only. Receipts identify the actual wire version; changing it does not restore a consumed slot.
- A valid target is locked to the current official account and published USD default-tier price plus independently reviewed evidence of a full input ceiling of 128 and output cap of 32. The configured grant alone cannot prove either. The payer and current price row are checked within the send claim. The quote, role and price are checked again before handoff; expiry or missing proof refuses the request.
- Read the original key after uncertainty. A possibly sent request stays pending, cannot be resent with a new key, grant or protocol, and cannot certify the model. The current eligible maintainer cannot read another operator's receipt. Successful fixed sample proves only that this exact text request got the expected response, not enterprise or other model capabilities.
- The wire sends no tools, images, user data, provider state, search, server-side storage (request `store:false`) or background job. No WebSocket or streaming mode is used; no ZDR or residency claim is made. Unknown pricing is never filled by estimates or the configured currency conversion rate.

## Reproduction

Run the integration test against the project's disposable PostgreSQL fixture; it replaces the upstream transport and uses a synthetic credential, synthetic tariff and deliberately injected exact replay authority. It does not use a live API key, the application database, or network transport to OpenAI.

```text
go test -tags=integration ./internal/app/httpapi -run '^(TestFixedMiniFormalDiagnostic|TestOpenAIPlatformTextSelfVerificationSignedHTTP)$' -count=1
go test ./internal/integration/aicapability/einomodel ./internal/integration/aicapability/routeconfig -run 'TestFixedMini|TestOpenAITextProbe'
```
