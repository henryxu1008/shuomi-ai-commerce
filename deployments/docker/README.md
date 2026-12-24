# Docker 启动入口

**日常本地业务环境**：先按[新空项目启动手册](../../docs/operations/docker/modules.md#build-and-start)准备本目录的私有 `.env`、插件和固定版本镜像清单 `docker-compose.images.yml`，再从仓库根目录运行：

```sh
sh deployments/docker/start.sh start
```

新空项目的原生模块安装会同时准备市场研究、项目中心、商品资料和原有模型配置 owner。
本地平台模型配置使用已初始化的本地 IAM 组织、项目和原 `platform_admin` 当前成员授权；
不会新增或授予 IAM 业务角色，也不会创建示例渠道、模型、价格、店铺或用途资格。没有配置模型时，研究和资料管理仍可使用，模型调用不启用。
新空项目 v3 仅准备企业自有模型的有界经营动作测试及原调用账本，管理凭据和专用只读密钥读取凭据由原生安装器写入同一独立私有卷，应用只读；后续清单合成与资格存储不能访问该卷。测试需要当前企业成员权限和原测试确认；模型未配置时不会调用供应商，普通经营执行仍未开放。
`--chat` 仍保留原会话和历史合同；已登记的 v1/v2 保留安装不会在启动时自动迁移。
模型账号的登记与严格 Responses 经营用途资格、当前项目资料和目标渠道授权、任务级费用范围是不同的事实。
在这些真实事实尚未接入原运行 owner 时，经营任务和 Shopify 草稿不得被当作已开放；详见[模型配置运行手册](../../docs/operations/runbooks/model-route-pricing.md)。

这是全项目唯一日常业务启动入口。可将 `start` 换成 `check`（只离线检查配置，不验证镜像是否已下载）、`status` 或 `stop`（停止但保留数据）。四个短命令都会先核对私有发布镜像清单；缺失、未选全或误改服务配置时，不启动、停止或查询容器。宿主需有 Node.js 18+ 和支持 `config --no-env-resolution` 的 Docker Compose，无需 npm 安装。

业务服务由一份 [`compose.yaml`](compose.yaml) 装配，不用手工排列模块文件。短信、个人/企业核验、Chatwoot、公开 CRL 和公网入口默认都不开；通过同一命令加[相应选项](../../docs/operations/docker/modules.md#optional-integrations)，例如 `sh deployments/docker/start.sh --sms-volume check`。其他模块的准备和授权边界见[账户与模块手册](../../docs/operations/docker/account-compose.md#daily-start)。有容器在运行不代表已授权调用模型、店铺或支付。

| 如果你要做的是 | 使用这个入口 |
| --- | --- |
| 重启、换版、回退已有实例 | [保留实例操作](retained/README.md)。使用已登记的原 checkout、项目、发行版、配置和卷；不要直接切到新清单、重装或清卷。 |
| 管理已登记的本机安装包 | [本机安装与模块管理](../../docs/operations/runbooks/local-installation-management.md) |
| 只构建应用镜像，不部署 | [按准确 Git 版本构建](../../docs/operations/application-image-build.md) |
| 独立人工客服 | [Chatwoot 部署](chatwoot/README.md)。仅在已授权的实例接入。 |
| 做隔离开发试验 | [商品采集](../../tools/dev/acquisition-compose/README.md)、[推荐流程](../../tools/dev/referrals-compose/README.md)、[身份服务](../../tools/dev/zitadel/README.md)、[账户专项试验](../../tools/dev/account-trials/)、[商品链路验收](../../docs/development/local-product-acceptance.md)。这些不是业务启动入口。 |

## 部署目录按职责分组

| 路径 | 内容 |
| --- | --- |
| [`compose.yaml`](compose.yaml)、[`start.sh`](start.sh)、[`.env.example`](.env.example) | 全项目日常装配、入口和环境模板；私有镜像清单及离线校验程序同样位于本目录。 |
| [`account/`](account/) | 基础身份服务、账户卷、身份初始化与 OpenTofu；`base.yaml` 仅供内部组合及隔离专项试验，不是日常入口。 |
| [`database/`](database/) | 业务数据库初始化、数据库名校验、原推荐业务 schema/grants。 |
| [`knowledge/`](knowledge/) | 知识库对象存储构建、策略、解析器与独立原件删除策略。 |
| [`modules/`](modules/) | 业务模块组合、安装与容量、私有对象存储和相关策略、浏览器采集启动资源。 |
| [`ingress/`](ingress/) | 路由、公网试用、证书维护、公开 CRL 与浏览器内核路由片段；按各自手册单独选用。 |
| [`integrations/`](integrations/) | 短信、个人与企业身份核验的显式可选配置；默认不启用。 |
| [`chatwoot/`](chatwoot/README.md) | 独立人工客服及接入主应用的可选覆盖。 |
| [`retained/`](retained/README.md) | 保留实例启动、换版和回退的事务及说明。 |

内部最小基础 [`account/base.yaml`](account/base.yaml) 用于组合和独立试验；可选覆盖以第一份 Compose 文件的目录为基准解析相对路径，不把专项文件当成独立启动入口。顶层 Dockerfile 用于镜像构建与 CI，不是启动命令。

本次目录分组不迁移容器、数据、私有配置或运行实例。已部署实例沿用其锁定版本与原文件路径；真实 `.env`、密钥、私有清单和数据卷不应提交或复制给新的试验。

`cmd/supply-asset-init` 是供应链 Asset 数据库的独立维护程序，不随日常启动自动运行；见[供应链初始化与正常启动](../../docs/operations/my-supply-chain-shein.md#初始化与正常启动)。
