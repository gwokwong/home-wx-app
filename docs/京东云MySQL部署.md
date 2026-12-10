# 京东云 MySQL 生产部署

本方案在一台 Linux 云服务器上运行 Go API 和网页工作台，连接你已有的京东云 MySQL。生产编排只包含 `api`，不会启动 MySQL 容器，也不会操作本机其他项目的数据库。上传图片保存在服务器的 Docker 持久化卷中。

服务器需要 Docker Engine、Docker Compose **v2.20+**、OpenSSL；HTTPS 使用同机 Nginx 和你已申请的证书。服务器不需要安装 Go、Node 或 Python。数据库按 **MySQL 8.0** 验证，其他兼容版本需先测试。当前后台调度只运行一个 API 实例。

## 1. 在京东云准备数据库

在你已有实例的控制台完成以下配置，控制台菜单名以当前版本为准：

1. 新建项目专用数据库，例如 `family_handover`，字符集选择 `utf8mb4`。
2. 新建专用数据库账号，授权到这个数据库。首次自动迁移需要 `CREATE`、`ALTER`、`INDEX`，运行需要 `SELECT`、`INSERT`、`UPDATE`、`DELETE`；如控制台提供“该库读写/DDL”授权，确保包含这些操作。无需实例管理权限或 root 账号。
3. 记录**连接地址、端口、数据库名、账号、密码**。同地域、同 VPC 的应用服务器优先使用实例的内网连接地址；不同 VPC/云平台须先配置网络互通，或使用实例支持的公网连接地址。
4. 将应用服务器实际访问数据库的来源 IP 加入实例白名单，同时检查 VPC、安全组和路由。公网连接通常需要放行服务器的固定公网出口 IP；内网连接按京东云控制台提示填写内网来源。Docker 容器的实际出口应以实例连接日志/网络配置核实，不要把 `127.0.0.1` 当成云数据库的白名单来源。
5. 若实例启用 SSL，记录其证书要求。使用实例提供的域名连接，以便校验证书主机名；需要专用 CA 时下载控制台提供的 CA PEM 文件。

应用会在**你指定的数据库**中自动建表并执行尚未应用的增量迁移，不会创建数据库本身。请使用专用数据库，升级前备份该库；回收站到期清理会删除本项目超过保留期的数据。

## 2. 上传源码并一键部署

解压源码到服务器，例如 `/opt/family-handover`，进入项目根目录：

```bash
cd /opt/family-handover
bash deploy.sh
```

首次在交互终端运行，会依次询问正式 HTTPS 地址、MySQL 主机、端口、数据库名、用户名、密码、SSL 开关和微信 AppID / AppSecret。端口默认 `3306`、数据库名默认 `family_handover`、SSL 默认 `false`；其余必填，密码输入不回显。脚本生成权限为 `600` 的 `.env.production` 和随机 JWT 密钥，然后直接构建、预检、启动和等待健康检查。输入中断会清理临时配置，可重新运行。

已存在 `.env.production` 时会保留原配置和密钥，直接部署。需要改配置时用编辑器打开该文件，按备注填写，保存后再执行同一条命令。不要 `source` 这个文件，它使用 Docker Compose 的 dotenv 格式。

若需要部署前配置专用 CA、订阅模板等，先执行 `bash deploy.sh setup`，只填写配置、不启动服务；或者执行 `bash deploy.sh init` 生成模板后手动编辑。配置项如下：

| 配置项 | 填写内容 |
| --- | --- |
| `FH_PUBLIC_BASE` | 正式访问地址，如 `https://care.你的域名.cn`，不带末尾 `/` |
| `FH_MYSQL_HOST` | 京东云数据库连接域名或 IP，只填主机，不填协议和端口 |
| `FH_MYSQL_PORT` | 控制台显示的端口，通常为 `3306` |
| `FH_MYSQL_NAME` | 刚创建的专用数据库名 |
| `FH_MYSQL_USER` | 专用数据库账号 |
| `FH_MYSQL_PASSWORD` | 实际数据库密码，用单引号包裹含 `$`、`#` 或空格的值 |
| `FH_MYSQL_TLS` | 实例开启 SSL 且证书受系统信任时填 `true`，未启用 SSL 时填 `false` |
| `FH_MYSQL_CA_FILE` | 需要专用 CA 时填 `/run/mysql/ca.pem`，否则留空；填写后自动启用证书校验 |
| `FH_JWT_SECRET` | `init` 已生成，保留它；换服务器或升级时沿用原值 |
| `FH_GO_PROXY` | 构建时的 Go 模块代理，默认 `https://goproxy.cn,direct`；可改为你信任且可访问的代理 |
| `WX_APPID` / `WX_SECRET` | 微信小程序的真实 AppID / AppSecret，与开发者工具中的小程序一致 |
| `WX_TMPL_*` / `*_FIELDS` | 对应一次性订阅模板 ID 与平台字段映射，见第 5 节 |

如果需要专用 CA，将文件放到项目的 `deploy/mysql-ca/ca.pem`。生产 Compose 将这个目录只读挂载到容器的 `/run/mysql`。这里只放 CA 证书，不放数据库密码或私钥。SSL 会校验证书链和主机名，不使用 `skip-verify`。

`FH_MYSQL_DSN` 通常留空。如果填写完整 Go MySQL DSN，它将覆盖分开的数据库配置，TLS 也必须在 DSN 中指定。默认分项配置已包含 `charset=utf8mb4`、`parseTime=true`、`loc=Asia/Shanghai`。

`FH_AUTO_MIGRATE=true`、`FH_ENV=prod`、`FH_DEMO_MODE=false`、`WX_SEC_CHECK=true`、`WX_SEC_STRICT=true` 保持模板值。生产 Compose 额外固定生产模式并关闭演示入口。流量主留空即可。

## 3. 一键启动

填写配置后执行：

```bash
bash deploy.sh
```

脚本会检查 Docker 与 Compose、构建应用镜像、在临时应用容器中检查配置，然后启动 API，等待最多 120 秒完成健康检查。配置检查不连接数据库；正式启动才连接京东云 MySQL、执行迁移并启动后台任务。

健康检查访问 `/healthz`，会实际检查数据库连接。成功表示应用与数据库已连通，**不代表域名、证书和微信平台配置已验收**。默认仅监听宿主机 `127.0.0.1:18080`，不把数据库或应用端口直接暴露到公网。

首次交互运行会完成配置向导后继续部署；在 CI 等非交互环境，须提前提供 `.env.production`，缺少时直接报错退出。脚本不安装宿主机系统软件；京东云数据库、白名单和 HTTPS 证书须提前准备。

可选命令：

```bash
bash deploy.sh setup    # 首次配置向导，只保存配置；已有配置不覆盖
bash deploy.sh init     # 只生成配置模板及随机 JWT 密钥，供手动编辑
bash deploy.sh check    # 构建镜像并检查配置，不启动常驻 API、不连接数据库
bash deploy.sh status   # 查看应用及健康状态
bash deploy.sh logs     # 跟踪最近的应用日志
bash deploy.sh stop     # 停止应用，保留外部数据库和上传卷
```

不要使用本地开发的 `scripts/dev.sh` 或默认 `compose.yaml` 来部署京东云数据库，它们用于本机 MySQL 演示。所有生产命令都通过 `compose.prod.yaml` 执行。

## 4. 域名与 HTTPS

1. 将已备案的业务域名解析到应用服务器公网 IP。在云服务器安全组开放业务所需的 `80` / `443`，应用的 `18080` 无需公网开放。
2. 在宿主机安装 Nginx，把项目的 `deploy/nginx.conf` 复制到 Nginx 对应的站点配置目录。替换其中的 `family.example.com`、证书链路径和私钥路径。示例假设 Nginx 与 API 在同一台宿主机上。
3. 示例代理到 `http://127.0.0.1:18080`。如修改 `FH_LOCAL_PORT`，同步修改代理端口。保留 `X-Real-IP` 设置；示例不适用于另一容器里的 Nginx，容器间代理需另配网络。
4. 检查并重载 Nginx，再访问健康接口：

```bash
sudo nginx -t
sudo systemctl reload nginx
curl -fsS https://你的正式域名/healthz
```

应返回 `{"status":"ok"}`。随后在浏览器打开同一域名，应显示正式网页登录码入口。网页登录码在已登录的小程序“我的”页面生成，5 分钟有效，只可使用一次。

证书申请和续期由你的服务器运维方式管理；脚本不会替你修改现有 Nginx 或占用公网端口。

## 5. 微信平台与通知填写

### 小程序配置

- 公众平台“开发管理/开发设置”中，配置 **request、uploadFile、downloadFile** 合法域名为你的正式 HTTPS 域名。小程序码使用 `downloadFile`，作品图使用上传/下载能力。
- 如账号接口要求服务器 IP 白名单，把服务器公网出口 IP 加入对应白名单。
- 将 `miniprogram/config.js` 的 `apiBase` 改成同一 HTTPS 域名。
- 将 `miniprogram/project.config.json` 的 `appid` 改为真实 `WX_APPID`；AppSecret 只保存在服务端 `.env.production`，不要写进小程序源码。
- 在微信开发者工具导入 `miniprogram`，上传体验版并设置体验成员。首次发布前，小程序码的 release 页面可用性以微信平台为准；当前生产环境二维码请求使用 release 版本。微信分享/小程序码须在微信客户端验收，浏览器无法替代。
- 补齐微信隐私保护指引、运营主体、联系方式、协议与内容安全能力的实际配置后再提交审核。

### 一次性订阅模板

先在公众平台按当前账号类目申请可用模板，再填写 `.env.production`。模板名称与字段以你的账号实际可选项为准，项目不能代为开通平台权限。

| 变量 | 用途与授权入口 | 可映射的项目字段 |
| --- | --- | --- |
| `WX_TMPL_PLAN` | 照护计划到点；完成计划或“我的 → 开启计划、课程与待办提醒” | `title`、`content`、`baby`、`time` |
| `WX_TMPL_CLASS` | 课程到点、费用日期；记录课时或“我的”主动开启 | `title`、`content`、`baby`、`time`；费用提醒不提供 baby |
| `WX_TMPL_TODO` | 待办逾期 30 分钟通知管理员；“我的”主动开启 | `content`、`time` |
| `WX_TMPL_HANDOVER` | 交班卡生成；生成交班卡或“我的”主动开启 | `title`、`content`、`time` |
| `WX_TMPL_JOIN_REQUEST` | 新加入申请通知管理员；邀请弹层“接收一次加入申请提醒”或“我的”主动开启 | `title`、`content`、`time` |
| `WX_TMPL_JOIN_RESULT` | 通过/拒绝结果通知申请者；确认申请时授权，等待页也可主动开启 | `title`、`content`、`time` |
| `WX_TMPL_RECORD` | 保留原记录操作授权入口；当前没有独立“记录保存后发送通知”的任务，可留空 | 当前无独立发送用途 |

例如，你申请的模板字段为“通知内容 thing3、通知时间 time4”，则对应配置应写为：

```dotenv
WX_TMPL_JOIN_RESULT=填写你的真实模板ID
WX_TMPL_JOIN_RESULT_FIELDS='{"content":"thing3","time":"time4"}'
```

模板里的必填字段必须都有合适映射，字段类型和长度须匹配微信要求。不要直接照搬示例 `thing1/time2`。不同消息类型若共用同一个模板 ID，会共享该模板的一次性额度；不建议给不同字段结构的消息复用模板。留空会关闭对应微信提醒，申请、审批及小程序内清单仍可使用。

每次授权只增加一次相应模板的发送机会，不是长期订阅。后台约每分钟扫描申请/审批通知；发送前会复核成员状态并扣减额度。已处理的申请不再发过时申请提醒，家庭解散或管理员权限撤销时也不会继续按旧状态发送。消息待发送记录最多保留 24 小时；没有额度、网络结果不确定或进程在发送前中断时可能少发，不做不确定消息的自动重发。用户应保留主动刷新审批状态的使用方式。

## 6. 首次验收

用两个不同微信账号 A、B 测试；演示身份不能代替真机验证：

1. A 微信登录，明确授权宝宝资料，创建家庭；“我的”开启所需提醒。
2. A 在“家庭 → 邀请家人”生成 6 位码，开启一次申请提醒，微信分享给 B。
3. B 点击邀请；未登录时先登录，确认看到正确的家庭名与角色，再填写称呼、授权结果提醒并提交。
4. A 查看申请并通过或拒绝；检查 A 的申请通知、B 的结果通知及通知跳转是否落到正确家庭。B 也应能主动刷新看到结果。
5. 分别验证复制宝宝码和邀请小程序码：有效码可预览，过期/被新码替换的旧码不可加入；二维码落地页为 `pages/setup/index`。
6. B 获批后检查记录者/只读权限，尝试记录、计划、接送和图片；确认越权写入被拒绝。
7. 创建稍后到期的计划和课程，给对应接收者攒授权，确认通知送达；拒绝订阅时核心保存与审批仍能继续。

本项目已完成本地真实 MySQL 流程与模拟微信接口验证，尚未连接你的京东云实例，也未替你配置微信平台或完成真实消息送达验收。

## 7. 升级、备份与故障排查

升级时保留 `.env.production`、`deploy/mysql-ca/ca.pem` 和 Docker 上传卷；备份京东云数据库与上传文件后，替换源码，再运行 `bash deploy.sh`。迁移执行记录在数据库的 `schema_migrations` 表，已执行的迁移不会重复执行。旧入口 `bash scripts/deploy.sh` 仍可使用，行为相同。

上传卷名固定为 `family-handover-prod-uploads`，须纳入服务器备份。京东云实例备份只覆盖数据库，不包含此卷。回滚应用前先确认数据库迁移的兼容性；不要用旧数据库覆盖仍在写入的新数据。停止应用用 `deploy.sh stop`，不要执行 `docker volume rm` 或 `down -v`。

| 现象 | 检查位置 |
| --- | --- |
| 启动提示占位值或缺少生产配置 | 编辑 `.env.production`，填写域名、数据库与微信凭证；保留自动生成的 JWT 密钥 |
| 数据库连接超时、`no such host` | 京东云内外网地址是否选对，VPC、DNS、路由、安全组和白名单是否允许应用服务器实际出口 |
| `Access denied` / `Unknown database` / 迁移权限错误 | 专用数据库是否已创建、账号密码是否正确、库级读写和 DDL 权限是否齐全 |
| `x509` / SSL 连接错误 | 实例是否开 SSL、连接域名是否匹配、CA_FILE 路径与 PEM 文件是否正确；不要关闭证书验证来掩盖错误 |
| 数据库健康正常但小程序请求失败 | HTTPS 证书、微信三个合法域名、小程序 apiBase 与真实 AppID |
| 通知不来 | 实际模板 ID/字段、用户是否接受一次性授权、接收者是否正确、是否仍有额度；查看 `deploy.sh logs` 的微信错误码 |
| 生成小程序码失败 | AppID/Secret、服务器 IP 白名单、有效邀请、管理员身份、已发布页面与账号接口权限 |
| 修改 .env.production 后未生效 | 再运行 `deploy.sh`，单纯 `docker restart` 不会重新读取容器环境变量 |

构建需要从官方镜像仓库、Go 模块代理及 Alpine 软件源下载依赖。网络受限时可先修改 `FH_GO_PROXY`；该值只传给镜像构建阶段，不修改宿主机 Go 配置。Docker 镜像仓库或 Alpine 源若不可达，需在服务器配置可访问的正规镜像源/代理后重试。脚本不会修改你现有的 Docker 源或系统代理。
