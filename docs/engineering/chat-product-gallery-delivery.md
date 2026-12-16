# 硕米 Chat 商品套图：隔离验收

这是一条在原商品消息内交付独立图片的功能，不是新的出图页面，也不是把现有图拼成一张长图。

- 五个固定用途：主图、使用场景、卖点说明、材质特写、规格。每张成片是独立 PNG。
- 主图保持无文字。其他用途可改英文标题；卖点可有两条说明和箭头。规格仅使用当前原始录入里已确认的字段，不从图片推测。
- 只复用同条消息、同商品版本里已有的已通过审核来源。缺图或规格时不构造假成片。
- 预览不保存新文件。确认后生成私有版本；刷新按准确回执恢复，改一张不改其余字节，单张和选中 ZIP 从已确认版本提取。不采用为商品主图、不刊登、不触发模型。
- 保存不明可用原消息的同一回执核对，不依赖当时的浏览器。已写成片核验后补齐原回执；只有共享容量账证明没开始写，才结束这一次。已尝试写但结果不明，不重复写。如果浏览器手里只有原请求且权威记录明确未形成，只能人工按原键原内容继续。
- 首版只保证排版英文及免远程字体获取；素材沿用既有 PNG/JPEG 颜色、方向与大小限制。不证明供应商生成效果或真实商家付费。

## 验收

```sh
go test ./internal/product/asset ./internal/app/imageagent ./internal/app/httpapi -run 'Gallery|Delivery'
go test -tags integration ./internal/integration/persistence/product/asset -run '^TestChatGalleryRuntime' -count=1
# 下方命令仅使用任务自己新建的隔离 PostgreSQL 的 ISSUE398_TEST_DSN：
go test ./internal/app/httpapi -run '^TestUnifiedSavedProductContentHTTPTitleToShopify$/^own-proposal$/^gallery-proof$/^0
```

浏览器规格为 `web/listingkit-ui/e2e/chat-gallery-delivery-isolated.spec.ts` 和 `chat-gallery-isolated.spec.ts`，要求项目已有 `CHAT_COMPOSE_UI_FIXTURE=1` 的隔离工作台配置。两规格只打开本地工作台。直接浏览器套件用内置合成响应；另外可打开真实 BFF→Go 排版→一次性 PostgreSQL 的隔离桥：

1. 在本地 Docker 可用时，设置 `SHUOMI_CHAT_GALLERY_HTTP_FIXTURE=1` 并运行 `go test -tags integration ./internal/app/httpapi -run '^TestChatGalleryBrowserBridge$' -count=1 -v`。默认只监听 `127.0.0.1:32762`；没有配置样例目录时用内置合成图片。
2. 可选 `CHAT_GALLERY_FIXTURE_IMAGES` 指向本地授权、已有标准 sRGB 的样例文件 `final-01-hero.jpg`、`final-02-home.jpg`、`final-03-features.jpg`、`final-04-texture.jpg`；测试不会修改它们。若使用离线转换，只转换测试样例，不带入或自动改写真商品原图。
3. Next 隔离配置的服务 URL 指到 `http://127.0.0.1:32762/api/v1`，设置 `SHUOMI_CHAT_GALLERY_BRIDGE=1` 后运行套图交付浏览器规格。此模式的商品身份、素材查找和私有对象传输是测试替身，Go 的 HTTP、排版、ZIP 校验、交付状态与 PostgreSQL 均真实。桥有最长四分钟且回收容器，不连接外部服务。
4. 桌面 1440 与移动 390 都验：失去保存应答后核对原回执、清除浏览器本地状态后用原回执恢复或在确认无记录时明确按原键继续、只修改卖点版、四个其他文件 SHA 不变、单文件下载、按顺序打包勾选两张、身份错配/撤权不返回成片。旧 Chat 的源图仍有独立复核用例。

`imageAgent.chatGalleryDeliveryEnabled` 默认关闭。数据库安装复用 Product Asset owner 的窄权限边界，只能显式通过 `supply-asset-init --install-chat-gallery-schema` 预先安装，应用启动只读核查。这里没有开启任何在用实例。排版所用 Go fonts 的版权和再分发文本见仓库根目录 `THIRD_PARTY_NOTICES`。
 -count=1
```

浏览器规格为 `web/listingkit-ui/e2e/chat-gallery-delivery-isolated.spec.ts` 和 `chat-gallery-isolated.spec.ts`，要求项目已有 `CHAT_COMPOSE_UI_FIXTURE=1` 的隔离工作台配置。两规格只打开本地工作台。直接浏览器套件用内置合成响应；另外可打开真实 BFF→Go 排版→一次性 PostgreSQL 的隔离桥：

1. 在本地 Docker 可用时，设置 `SHUOMI_CHAT_GALLERY_HTTP_FIXTURE=1` 并运行 `go test -tags integration ./internal/app/httpapi -run '^TestChatGalleryBrowserBridge$' -count=1 -v`。默认只监听 `127.0.0.1:32762`；没有配置样例目录时用内置合成图片。
2. 可选 `CHAT_GALLERY_FIXTURE_IMAGES` 指向本地授权、已有标准 sRGB 的样例文件 `final-01-hero.jpg`、`final-02-home.jpg`、`final-03-features.jpg`、`final-04-texture.jpg`；测试不会修改它们。若使用离线转换，只转换测试样例，不带入或自动改写真商品原图。
3. Next 隔离配置的服务 URL 指到 `http://127.0.0.1:32762/api/v1`，设置 `SHUOMI_CHAT_GALLERY_BRIDGE=1` 后运行套图交付浏览器规格。此模式的商品身份、素材查找和私有对象传输是测试替身，Go 的 HTTP、排版、ZIP 校验、交付状态与 PostgreSQL 均真实。桥有最长四分钟且回收容器，不连接外部服务。
4. 桌面 1440 与移动 390 都验：失去保存应答后只读找回原回执、只修改卖点版、四个其他文件 SHA 不变、单文件下载、按顺序打包勾选两张、身份错配/撤权不返回成片。旧 Chat 的源图仍有独立复核用例。

`imageAgent.chatGalleryDeliveryEnabled` 默认关闭。数据库安装复用 Product Asset owner 的窄权限边界，只能显式通过 `supply-asset-init --install-chat-gallery-schema` 预先安装，应用启动只读核查。这里没有开启任何在用实例。排版所用 Go fonts 的版权和再分发文本见仓库根目录 `THIRD_PARTY_NOTICES`。
