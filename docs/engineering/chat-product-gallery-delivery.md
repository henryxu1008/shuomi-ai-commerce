# 硕米 Chat 商品套图：隔离验收

在原商品消息内交付五张独立 PNG：主图、使用场景、卖点说明、材质特写、规格。不是另开页面，也不拼成长图。

- 主图保持无文字。其余用途可改英文标题；卖点可有两条说明和箭头。规格仅使用原始录入中已确认的数据，不从图片猜测。
- 使用同条消息、同商品版本的授权来源。未确认的图片、规格显示缺项，不造假成片。
- 预览不保存新文件。确认生成私有版本；刷新按准确回执恢复。改一张保留其余原有字节，单张与勾选 ZIP 均从已确认版本提取。不自动采用为商品主图、不刊登、不调用模型。
- 保存不明时，用原消息的同一回执核对，不依赖当时的浏览器。只有容量记录证明未开始写，才会结束那次保存。已经尝试写但结果不明时，不重复写。浏览器只有原请求且权威记录明确未形成时，才可人工用原键、原内容继续。
- 能读旧版不等于能修改或结算：恢复写入仍要求当前 Chat 使用、商品管理、图片写入权限。已有成片的历史读取不要求拥有写权限，也不会把新商品版本当旧版。
- 首版只保证英文排版，不需要远程字体；继续使用既有 PNG/JPEG 的颜色、方向、大小规则。不证明正式供应商出图或真实商家付费。

## 验收

```sh
go test ./internal/product/asset ./internal/app/imageagent ./internal/app/httpapi -run 'Gallery|Delivery'
go test -tags integration ./internal/integration/persistence/product/asset -run '^TestChatGalleryRuntime' -count=1
# 仅使用任务自己新建的隔离 PostgreSQL 的 ISSUE398_TEST_DSN：
go test ./internal/app/httpapi -run '^TestUnifiedSavedProductContentHTTPTitleToShopify$/^own-proposal$/^gallery-proof$/^0$' -count=1
```

浏览器规格：`web/listingkit-ui/e2e/chat-gallery-delivery-isolated.spec.ts`、`chat-gallery-isolated.spec.ts`。它们使用 `CHAT_COMPOSE_UI_FIXTURE=1` 的本地隔离工作台，可跑内置合成响应，也可连真实 BFF、Go 和一次性 PostgreSQL：

1. 在本地 Docker 可用时，设置 `SHUOMI_CHAT_GALLERY_HTTP_FIXTURE=1` 并运行 `go test -tags integration ./internal/app/httpapi -run '^TestChatGalleryBrowserBridge$' -count=1 -v`。桥只监听 `127.0.0.1:32762`，最多四分钟，到期回收容器，未访问外部服务。
2. 可选本地样例目录 `CHAT_GALLERY_FIXTURE_IMAGES`，文件 `final-01-hero.jpg`、`final-02-home.jpg`、`final-04-texture.jpg`。样例须为授权的无文案标准 sRGB 素材。不配置时用内置合成图片。桥不会修改任何样例或正式商品原图。
3. Next 的隔离服务地址使用 `http://127.0.0.1:32762/api/v1`，设置 `SHUOMI_CHAT_GALLERY_BRIDGE=1` 后运行。商品、素材查找和私有对象传输为替身，Go 的 HTTP、排版、ZIP 校验、交付状态及 PostgreSQL 均真实。原会话与原商品的授权证据另外由 owner 集成测试及跨首图/余图的定点测试覆盖。
4. 桌面 1440 和移动 390 验证：缺回执只可人工按原键继续；清空本地状态可用服务器 pending 核对已写入结果；编辑只改卖点一张；单个文件及任意勾选的 ZIP 按原顺序下载，逐条核查；错成员、权限撤回或权威响应不可用时不显示旧图。

`imageAgent.chatGalleryDeliveryEnabled` 默认关闭。数据库由 Product Asset owner 显式运行 `supply-asset-init --install-chat-gallery-schema` 安装；应用启动只读验证。没有开启在用实例。Go fonts 的版权与再分发文本见仓库根目录 `THIRD_PARTY_NOTICES`。

### 旧箭头预览的额外启用前置

启用双层箭头版本之前，由 Asset owner 在**已确认的专用 Asset 数据库**显式运行现有 `supply-asset-init`，另带 `--install-chat-gallery-retirement`、`--dsn-file` 和 `--confirm-database`。该步骤不在应用启动执行；先确认共享这些表的旧写者都是原有受限运行角色、写事务使用 PostgreSQL READ COMMITTED，且保留当前备份和原配置；其他隔离级别的写入将明确拒绝。数据库触发器须处于 ENABLE ALWAYS 状态，覆盖尚在运行的旧客户端进程，不能仅靠新版后端判断旧请求不再可写。遇到旧试装或保护配置漂移，安装器与退役写入会拒绝继续。

原 Chat 只在用户核对时尝试结束准确同企业、同成员、同原消息的未送达旧操作。按当前授权商品依据重新复核旧 v1 的每张预览摘要和原前任；旧浏览器的 UUID 由浏览器生成，服务器从未为未送达 UUID 签名，所以不把这个 UUID 自身当作旧动作证明。见不到原记录、鉴权异常、触发器未安装、真正变更或响应不明均不会清空本地记录。已经找到的原操作不参与退休，也不再次上传。退休不占用套图版本或容量，不变动旧档案。

应用可回滚，但**不回滚删除退休表或触发器，不按时间清理退休记录**。否则已明确退休的原键可被晚到旧写者重新接受。额外安装在本开发任务没有对真实场地执行。
