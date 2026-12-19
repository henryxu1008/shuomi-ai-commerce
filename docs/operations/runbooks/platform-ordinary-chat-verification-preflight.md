# 平台普通聊天：付费验证前的只读检查

从现有平台设置中选定两家各一个已登记账号和确切型号。以下命令只用于获准的隔离环境，沿用当前应用的私有清单和原数据库所有者。不要把供应商密钥写进参数，也不要用线上 37544 清单代替。

```sh
current-application inspect-platform-chat-verification \
  -config /absolute/private/isolated-manifest.json \
  -openai 'OPENAI_CONNECTION_ID/EXACT_MODEL' \
  -bailian 'BAILIAN_CONNECTION_ID/EXACT_MODEL'
```

命令退出，不启动 HTTP 服务、工作线程或验证发送器。数据库只读；只检查受限运行角色和原密钥读取角色权限，不读取密钥表内容、不解密、不调供应商。现有原价目状态与所选型号匹配时为 `published`，它不是平台实际费用、某次批准或当前可用性。终端输出不含密钥、工作空间地址、付费账户别名、数据库地址、原始运行错误或价格数值。参数错误/无法加载清单也只输出状态；不要仅以进程退出码作为批准。此阶段 `dispatchEnabled` 总为 false。

检查结果：

- 两款型号独立核对已登记型号、账号凭据版本、地区和参考价。OpenAI 为官方 USD 普通文本价，百炼为北京工作空间、CNY 普通聊天测试专价；旧 Responses 价格不是替代品。
- 检查现有调用账本的权威主库、共享结构、专用计费项、受限运行角色和固定价目锁是否已准备。预检本身不会锁行或发出实测请求。运行角色仍不能直接 `FOR SHARE`、改价或改架构。只有独立验收环境按原数据库所有者执行下列显式准备后，试单才可在同一原账本事务锁定精确平台价格头；不在普通启动时迁移。
- OpenAI `locally_clear` 仅指硕米已有统一核验分组里没有见到待处理/超限，不是供应商账号账已结清；`pending_or_overrun` 需先按原请求核查。百炼没有已确认实付方映射，明确为 `payer_mapping_required`；账号名称、工作空间或另一把 Key 不是实付证明。
- 同库受限角色、密钥读取接线和有效参考价是必要条件，不是运行许可。默认没有普通聊天验证的非测试装配，不能靠启用旧 Responses 探测代替。

## 独立安装边界

按现有 `PRODUCT_AGENT_SCHEMA_DSN` 私密环境只指向获准的隔离 Run 主库。先由负责人核对库及原对象所有者。共享账本、角色、价格表已准备后，两项才允许单独执行，重跑只验证，不修复漂移：

```sh
product-agent-runtime-prepare --target invocation-platform-verification
product-agent-runtime-prepare --target platform-verification-price-fence
```

前者用原账本所有者只扩展原约束允许项，不写记录、不改赋权；旧值 `platform_points` 和 `usage_only` 保留。后者须匹配 `ai_route_config_current` 的既有无登录非超级所有者并有合法安装权，识别不了则停，不能换成超级账户添加常驻权。安装和撤除 PUBLIC 默认执行权在同一事务，只给原运行角色调用固定无参函数。函数只锁住 `platform-ai-models / ai.models.official-prices` 的当前版本；无已发布价格不允许验证。人工发布、旧价格重新发布（新版本，不复活旧批次）、自动汇率到期前发布和旧应用写同一行都必须等这把行锁。调用事务按原付款方、账号版本、当前价目顺序核读，在原键记录成功提交时才算交接；交接后不承诺取消已发请求，读回和不明回执均沿原键处理，不重发。锁不跨供应商网络。对象所有者维护或回滚需先停发并处理未明回执，不得绕过锁排序。

实际付费前还要从受控配置绑定两家各一准确账号/项目或工作空间、已登记型号与凭据版本、精确适用档位和有效官方价、实际付费账号与共享账本归属、清账状态、一次费用上限及失效时间。优先复用既有密钥管理，不能跨设备复制凭据或新开企业权限。

两家仍按 **OpenAI → 百炼** 顺序，每家经明确确认只发一次普通聊天 `Chat Completions`。OpenAI 用官方 `/v1/chat/completions`；百炼用所选北京工作空间的 `/compatible-mode/v1/chat/completions`，只对证据表明支持的型号使用 `enable_thinking:false` 和有界输出，适用的额外输出容差计入费用上限。不要套用 Responses 的思考参数、档位或价格。缺正文、达到上限、型号不符或缺可靠用量均不判通过，不重试、不换供应商。回执记录时间、脱敏请求 ID、确切型号、用量和账号/项目引用。收到回复但尚无账单，标记为「有回复，待对账」；百炼以对应 Chat Completions 用量核账。验证不会自动给企业开放普通聊天。

隔离回归：

```sh
ISSUE1089_OWNED_POSTGRES=1 go test -tags=integration -count=1 -v \
  -run '^TestPlatformChatPreflightRecognizesActualRuntimeRole$' ./internal/app/schema/productagentruntime
RUN_PLATFORM_PLAIN_CHAT_VERIFY_BROWSER=1 go test -tags=integration -count=1 -v \
  -run '^TestOpenAIPlatformTextSelfVerificationSignedHTTP$' ./internal/app/httpapi
RUN_PLATFORM_BAILIAN_PLAIN_CHAT_VERIFY_BROWSER=1 go test -tags=integration -count=1 -v \
  -run '^TestOpenAIPlatformTextSelfVerificationSignedHTTP$' ./internal/app/httpapi
```

后两个测试分开跑，从原提供方页面走真实浏览器、应用和独立 PostgreSQL，外部响应由隔离 HTTPS 替身提供。没有启用批准时，读取及提交测试均拒绝，并断言密钥解析和请求数为零；只有通过严格的合成批准后才进入验证交互。
