# 企业自有百炼（北京）目录试点
企业管理员从「自有账号可用模型」里的「添加渠道」选择「阿里云百炼（北京）」。保存当前北京业务空间和一个 Key，默认不会访问服务商。主动点击「从百炼加载型号」才用该 Key 读取本空间的文本型号目录。只能选择该账号目录里的型号。如权限不足，请核对业务空间与密钥权限后重试。保存后仅形成草稿，可刷新回读，不会启用聊天、修改模型默认、向企业开放平台能力或发起计费调用。

- 默认不开放新账号、目录读取与草稿写入。加入试点须在既有运行清单的 modelRoutePricing 下显式登记一个 enterpriseBailianCatalogOrganization；不得使用平台合成组织，仍由原有企业角色、专用加密读取角色和管理写入角色限制。
- 管理员正式启用前，先保留同一版本、无试点组织的兼容运行版本；确认原渠道和已有凭据收据可读。再由 PostgreSQL owner 使用原 product-agent-runtime-prepare 的 enterprise-bailian-catalog-registration 目标启用新增模板。不自动安装、覆盖或删除数据；本目标不会读取 Key。
- 出现问题时去掉试点组织并继续运行同一新版本：新写入及目录调用关闭，旧账号和已存草稿仍可读取。本版本新增约束或账号已存在后，不得直接回退到不认识本模板的旧应用。原有百炼平台线路不改变。
- 仅支持[北京业务空间专属域名](https://help.aliyun.com/zh/model-studio/regions/)，请从百炼控制台复制[以 `llm-` 开头的业务空间 ID](https://help.aliyun.com/zh/model-studio/rich-code-app-develop-guide)。本试点仅接受该前缀加小写字母和数字组成的单个主机标签，不接受试用域名或通用域名；格式校验不代表已获该空间授权。不接收任意服务 URL、不跨区、不使用平台 Key、不中转给旧推理线路，不返回官方目录中的费率或推断可计费能力。

目录地址、TG 文本能力筛选及分页参数见[阿里云百炼：查询模型列表](https://help.aliyun.com/zh/model-studio/list-models)。
