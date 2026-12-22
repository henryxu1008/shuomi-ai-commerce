# Docker 启动入口

**日常本地业务环境**：先按[新空项目启动手册](../../docs/operations/docker/modules.md#build-and-start)准备 `.env`、插件和固定版本镜像，再从仓库根目录运行：

```sh
cd deployments/docker/account-compose
sh ./compose-modules.sh start
```

`check` 只检查配置，`status` 查看状态，`stop` 停止但保留数据。业务服务由一份 [`docker-compose.full.yml`](account-compose/docker-compose.full.yml) 装配，不用手工排列模块文件。选项与各模块的授权边界见[账户与模块手册](../../docs/operations/docker/account-compose.md#daily-start)；有容器在运行不代表已授权调用模型、店铺或支付。

| 如果你要做的是 | 使用这个入口 |
| --- | --- |
| 重启、换版、回退已有实例 | [保留实例操作](retained/README.md)。使用原项目、镜像、配置与卷；不要直接切到新清单、重装或清卷。 |
| 管理已登记的本机安装包 | [本机安装与模块管理](../../docs/operations/runbooks/local-installation-management.md) |
| 只构建应用镜像，不部署 | [按准确 Git 版本构建](../../docs/operations/application-image-build.md) |
| 独立人工客服 | [Chatwoot 部署](chatwoot/README.md)。仅在已授权的实例接入。 |
| 做隔离开发试验 | [商品采集](../../tools/dev/acquisition-compose/README.md)、[推荐流程](../../tools/dev/referrals-compose/README.md)、[身份服务](../../tools/dev/zitadel/README.md)、[账户专项试验](../../tools/dev/account-trials/)、[商品链路验收](../../docs/development/local-product-acceptance.md)。这些不是业务启动入口。 |

## 部署目录按职责分组

| 目录 | 内容 |
| --- | --- |
| [`account-compose/`](account-compose/README.md) | 核心 Compose、日常入口、基础身份及数据库/业务模块初始化与运行资源。 |
| [`integrations/`](integrations/) | 短信、个人与企业身份核验的显式可选配置；默认不启用。 |
| [`chatwoot/`](chatwoot/README.md) | 独立人工客服及接入主应用的可选覆盖。 |
| [`ingress/`](ingress/) | 公网试用、证书维护、公开 CRL 与浏览器内核路由片段；按各自手册单独选用。 |
| [`knowledge/`](knowledge/) | 知识库维护时使用的独立原件删除策略，不属于日常初始化。 |

可选 Compose 仍按主配置所在目录解析相对路径；不把专项文件当成独立启动入口，也不需要手工拼接。原来部署过的实例应沿用其锁定版本和路径；本次仓库分组本身不迁移容器或数据。

[`docker-compose.yml`](account-compose/docker-compose.yml) 是共用的最小账户基础，供原部署和独立试验使用。`referrals-compose/` 只留仍被挂载的配置；顶层 Dockerfile 用于相应镜像的构建与 CI，不是启动命令。真实 `.env`、密钥、私有清单和数据卷不应提交或复制给新的试验。
