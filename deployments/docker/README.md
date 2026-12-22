# Docker 启动入口

先选要做的事，再按对应说明操作。这里不新增启动脚本，也不把所有 Compose 文件合成一套默认启动方式。

| 要做什么 | 使用现有入口 |
| --- | --- |
| 手工新建一套本地硕米 | [Account Compose：从空业务库开始](account-compose/README.md#start)。需要更多模块时，按[模块说明](account-compose/modules.md)选择覆盖文件和顺序。 |
| 安装或管理已登记的本机安装包 | [本机安装与模块管理](../../docs/operations/runbooks/local-installation-management.md)。使用已核对来源的安装包和对应实例，不把另一套项目注册成现役。 |
| 重启、换版或回退已有 Docker 实例 | 使用原实例记录的完整配置、项目、身份和卷；换版时按[保留实例的启动与换版](retained/README.md)核对实例适配器与前后端配对。不对已有数据运行新安装命令。 |
| 只构建指定版本的应用镜像 | [按准确 Git 版本构建](../../docs/operations/application-image-build.md)，使用[原镜像构建脚本](../../scripts/build-listingkit-images.ps1)。镜像构建与部署是两件事。 |

## 各目录的用途

| 位置 | 保留原因和使用边界 |
| --- | --- |
| [`account-compose/`](account-compose/README.md) | 本地应用主装配。基础 Compose、引导和初始化脚本、Terraform、代理、存储策略以及各模块覆盖由这里使用；带后缀的 Compose 文件不是独立启动入口。 |
| [`tools/dev/acquisition-compose/`](../../tools/dev/acquisition-compose/README.md) | 独立商品采集试验；不等于向现有硕米开启采集模块。 |
| [`tools/dev/referrals-compose/`](../../tools/dev/referrals-compose/README.md) | 独立推荐流程试验；代理和 SQL 由正式部署的 `referrals-compose/` 提供；原挂载保持可用。 |
| [`chatwoot/`](chatwoot/README.md) | 独立部署的可选人工客服，按说明接回原实例，不替换原实例的其它覆盖文件。 |
| [`tools/dev/zitadel/`](../../tools/dev/zitadel/README.md) | 单独的身份开发环境；Yudao 数据库覆盖仅用于该说明中的专项配置，不是硕米默认依赖。 |
| [`retained/`](retained/README.md) | 已有实例的启动守卫、配对换版/回退及独立验证；没有第二份全量站点 Compose。 |

商品链路的[本地验收](../../docs/development/local-product-acceptance.md)使用独立的[测试 Compose](../../tests/acceptance/chain1/docker-compose.yml)，不作为部署入口。

Account Compose 的专项说明：[知识库](account-compose/knowledge.md)、[数据服务](account-compose/data-services.md)、[生态服务](account-compose/ecosystem-services.md)、[存储容量](account-compose/storage-capacity.md)、[店铺观察](account-compose/store-observations.md)、[供应链](../../docs/operations/my-supply-chain-shein.md#初始化与正常启动)、[短信](account-compose/sms.md)、[TLS 维护](account-compose/local-tls.md)、[域名试用](account-compose/public-trial.md)。这些入口的依赖及是否能在已有实例使用，仍以各自说明为准。

## 不要把构建、试验和现场文件混用

- 本目录顶层 Dockerfile 服务于不同消费者。标准应用镜像脚本用 [`Dockerfile.account-compose`](Dockerfile.account-compose) 和 [`Dockerfile.listingkit-ui`](Dockerfile.listingkit-ui)；[商业就绪检查](../../.github/workflows/commercial-readiness.yml)仍显式使用 [`Dockerfile.product-listing-api`](Dockerfile.product-listing-api) 构建它的 API 镜像。专项 Compose 有各自的镜像；采集与推荐的初始化镜像共同使用 [`compose-init-state.sh`](../../tools/dev/compose-init-state.sh)，不是重复入口。
- 老订阅数据和受控图像试验的历史结果不证明当前能力，也不是默认启动方式。仍被 Compose、测试或回退命令引用的试验文件不能仅按名字删除。
- `.env.example`、仓库里的策略和模板是源码，不是现场产物。实例的真实 `.env`、运行清单、证书私钥、Terraform 状态和备份留在其私有部署位置，不提交、不从旧实例复制来新建试验。
- 保留实例先核对原 Compose 文件顺序、项目名、镜像、卷和已有挂载。不要用精简示例重建，不删除仍被容器挂载的目录，也不要用新初始化或清卷来修启动。
