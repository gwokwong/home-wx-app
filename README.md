# 共育 · 家庭共育交接系统

根据 PRD v1.2 / TDD v1.3 实现的可运行 MVP：**微信原生小程序 + Go API + MySQL 8 + 网页家庭管理台**。小程序和网页使用同一套真实接口与数据，不需要 Node 前端构建工具。

## 项目介绍

「共育」面向父母、祖辈等共同照顾孩子的家庭，把日常照护记录、照护计划、课程接送和交班待办放到同一个家庭空间。家人可以随手记下喂养、睡眠、尿布、体温、辅食及其他事项，下一位接手时通过今日清单和交班卡了解情况，减少口头交接的遗漏。

典型流程：创建家庭和宝宝档案 → 邀请家人并审批 → 填写照护计划与课程 → 记录照护、认领接送 → 查看交班卡和待办 → 回看时间轴、导出档案。支持多个家庭和多个宝宝；管理员、记录者、只读成员分别拥有对应权限。

| 组成 | 技术 / 目录 | 用途与运行入口 |
| --- | --- | --- |
| 微信小程序 | 原生 WXML / WXSS / JavaScript，`miniprogram/` | 日常记录、今日清单、交班与家庭协作；用微信开发者工具导入该目录 |
| 网页家庭工作台 | 原生 HTML / CSS / JavaScript，`server/web/` | 桌面管理、移动浏览、档案导出与打印；启动后端后打开 `http://127.0.0.1:18080` |
| API 服务 | Go 1.22+，`server/` | 统一登录、权限、业务接口、文件访问和定时任务；入口 `server/cmd/server/main.go` |
| 数据库 | MySQL 8，迁移位于 `server/internal/store/migrations/` | 保存家庭、宝宝、照护记录、计划和课程；本地 Docker 或外部云数据库 |

网页静态资源通过 Go `embed` 嵌入服务，与 `/api/` 接口由同一进程提供。手机网页是同一个工作台的响应式布局。服务端没有单独的可视化后台，家庭管理界面就是网页工作台；本地数据库不直接向小程序暴露。

## 界面截图

以下为 **2026-12-08 本地运行的演示家庭**截图，图片保存在 [`docs/screenshots/`](docs/screenshots/)。

### 网页端 · 今日概览

展示宝宝摘要、今日照护计划、兴趣班接送、家庭日程与待办。

![网页端今日概览](docs/screenshots/web-home.jpg)

### 网页端 · 交班与待办

展示家庭待办和各班次的奶量、睡眠、尿布等交接汇总。

![网页端交班与待办](docs/screenshots/web-handover.jpg)

### 手机网页 · 今日概览

390 × 844 浏览器视口实截，展示手机访问工作台的布局。

![手机网页今日概览](docs/screenshots/web-mobile.jpg)

### 微信小程序 · 原生页面

已配置项目 AppID `wx2156558a74bbf375`，并在微信开发者工具中成功运行。以下为原生小程序模拟器实截，业务页使用本地演示家庭的「妈妈 · 管理员」身份。演示登录不使用真实微信登录；iOS / Android 真机表现仍需另行验收。

| 今日 | 照护时间轴 | 交班 |
| --- | --- | --- |
| ![小程序今日](docs/screenshots/miniprogram-home.png) | ![小程序时间轴](docs/screenshots/miniprogram-timeline.png) | ![小程序交班](docs/screenshots/miniprogram-handover.png) |

| 家庭 | 我的 · 档案与设置 | 登录 |
| --- | --- | --- |
| ![小程序家庭](docs/screenshots/miniprogram-family.png) | ![小程序我的](docs/screenshots/miniprogram-profile.png) | ![小程序登录](docs/screenshots/miniprogram-login.png) |

原图可点击查看；另有 [五个主页面总览图](docs/screenshots/miniprogram-overview.jpg)。

## 目录说明

```text
homeapp/
├── README.md                     # 项目介绍、界面截图与运行说明
├── deploy.sh                     # 后端一键部署入口
├── miniprogram/                  # 微信开发者工具导入这里
│   ├── project.config.json       # AppID 与小程序工程配置
│   ├── config.js                 # API 地址
│   ├── app.json                  # 页面和底部导航配置
│   ├── pages/                    # 今日、时间轴、交班、家庭、我的等页面
│   ├── components/               # 记录面板等组件
│   └── utils/                    # 请求、离线队列与数据工具
├── server/
│   ├── cmd/server/               # Go 服务入口
│   ├── internal/                 # 接口、业务、权限与数据库迁移
│   ├── web/                      # 网页工作台源码，由 Go 服务提供
│   └── Dockerfile                # 服务镜像构建
├── scripts/                      # 本地启动、检查与生产部署脚本
├── tests/                        # JavaScript 回归测试
├── docs/                         # 部署、验收和接入文档及截图
├── deploy/                       # Nginx 等部署配置
├── compose.yaml                  # API + 本地 MySQL
└── compose.prod.yaml             # API + 外部云 MySQL
```

## 京东云 MySQL 部署

生产使用你已有的京东云数据库，按 [京东云 MySQL 部署文档](docs/京东云MySQL部署.md) 操作。配置模板 [.env.production.example](.env.production.example) 已逐项备注：

将源码上传到 Linux 服务器，进入项目根目录执行：

```bash
bash deploy.sh
```

首次在终端运行会引导填写正式域名、MySQL 连接信息与 SSL 开关、微信 AppID / AppSecret，自动生成随机 JWT 密钥和权限为 `600` 的 `.env.production`，然后构建、检查配置、启动并等待数据库健康检查。密码输入不回显。后续升级或修改配置后仍执行同一条命令，已有配置与密钥会保留。

订阅模板、专用数据库 CA 等可在 `.env.production` 中按备注补充。需要先配置、暂不启动时运行 `bash deploy.sh setup`；偏好手动编辑可运行 `bash deploy.sh init` 生成模板。自动化环境须预先准备好配置，未提供配置时会直接退出。查看状态、日志、停止服务分别使用 `bash deploy.sh status`、`bash deploy.sh logs`、`bash deploy.sh stop`。

生产编排 `compose.prod.yaml` 只运行 API（含网页工作台），不启动本地 MySQL；支持外部数据库 SSL 和专用 CA。服务器需预先安装 Docker Engine、Compose v2.20+、OpenSSL，构建所需依赖在容器内安装；HTTPS 反向代理按文档单独配置。

## 本地启动

环境：Go 1.22+、Docker；验证脚本另需 Node 18+ 和 Python 3。

```bash
./scripts/dev.sh
```

打开 **http://127.0.0.1:18080**。选择「妈妈」进入本地演示家庭，再用「爸爸」「奶奶」验证记录者和只读权限。首次进入「妈妈」会初始化明确标识的演示数据。正式家庭不会填入推荐事项或默认课程。

启动脚本使用独立的 `homeapp-mysql` 容器、`homeapp_mysql_data` 数据卷，以及本地 `13306` 端口；不操作其他项目的数据库。`.env.local` 首次自动生成开发配置及随机 JWT 密钥 / 数据库密码，已加入忽略列表。若你已有此容器，请使 `.env.local` 中的数据库凭证与它一致。

若不用脚本：复制 `.env.example` 为 `server/.env`、填好数据库配置，然后在 `server` 中执行 `CGO_ENABLED=0 go run ./cmd/server`。`CGO_ENABLED=0` 同时避免本机 Go 与 Xcode 工具链架构不一致；项目不依赖 CGo。

## 小程序

**应运行的目录是项目根目录下的 `miniprogram/`，本机完整路径为 `/Users/xxwei/myspace/homeapp/miniprogram`。** 这里已包含 `project.config.json` 和 `app.json`，可直接作为原生小程序工程导入；无需执行 `npm install` 或 `npm run dev`，也没有另一个小程序编译输出目录。

1. 先在项目根目录执行 `./scripts/dev.sh`，启动 MySQL 和 Go API；浏览器打开 `http://127.0.0.1:18080/healthz`，应返回 `{"status":"ok"}`。如已有服务运行，可直接使用。
2. 打开微信开发者工具，选择「导入项目」，目录选择 **`miniprogram/`**，项目类型选择「小程序」。工程已配置 AppID `wx2156558a74bbf375`，登录开发者工具的微信账号需有该小程序的开发权限；使用其他账号时，可换成对应的有效 AppID 或工具申请的测试号。
3. `miniprogram/config.js` 的 `apiBase` 默认是 `http://127.0.0.1:18080`，适用于本机开发者工具模拟器。在「详情 → 本地设置」开启「不校验合法域名、web-view（业务域名）、TLS 版本以及 HTTPS 证书」，用于本地 HTTP 联调，然后点击「编译」。
4. 在小程序登录页选择「妈妈 · 管理员」，阅读并勾选协议后点「进入演示家庭」。首次进入会初始化演示数据；「爸爸」用于体验记录者，「奶奶」用于体验只读成员。通过「家庭」页邀请、审批和切换宝宝；记录、计划、交班、课程数据与网页互通。
5. 真机联调时，手机的 `127.0.0.1` 指向手机自身。优先使用已部署的 HTTPS API；使用电脑局域网 IP 时，需确保手机和电脑在同一网络，将 `apiBase` 改为 `http://电脑局域网IP:18080`，同时把 `.env.local` 的 `FH_HTTP_ADDR` 改为 `:18080` 后重启服务，并允许防火墙访问该端口。本地脚本默认仅监听 `127.0.0.1`，只改小程序地址仍无法从手机访问；真机调试以微信工具对 HTTP 和域名的实际限制为准。
6. 正式接入时，将小程序 `apiBase` 改为已备案的 HTTPS 域名，配置真实 AppID，以及服务端 `WX_APPID`、`WX_SECRET` 和微信平台合法域名。生产环境强制真实微信登录与内容安全，不能使用 `dev:` 登录。

网页正式登录：在已登录的小程序「我的 → 网页登录码」生成 8 位码，在网页兑换。5 分钟有效，仅能使用一次，角色与家庭权限沿用小程序。

## 已实现

- 多家庭 / 多宝宝、月龄、6 位宝宝码（24 小时）、微信分享邀请 / 扫码加入、确认家庭后申请审批、申请与结果的一次性订阅通知、三种角色、转让 / 退出 / 解散 / 恢复。
- 六类照护记录，本地持久化队列、1.5 秒推送、失败退避、5 秒撤销、2 分钟去重、编辑留痕、删除墓碑及增量同步。
- 用户自填照护计划：每天 / 每周多选 / 每隔 N 天、起止日期、责任人、暂停恢复、当日实例、完成 / 跳过、昨日补记。
- 用户自填课程：星期与时间、地点 / 老师 / 联系人、费用日期、接送认领、到课 / 请假 / 缺勤、课堂文字、家庭私有作品图、成长时间线。
- 早 / 中 / 晚 / 夜及自定义交班卡，实际睡眠窗口交集、奶量与尿布汇总、确定性提示、责任待办、操作留痕。
- 今日大字只读视图、夜间主题、近 7 天完成统计、7 天照护摘要、30 天档案 / 成长册、CSV 及网页打印 PDF。
- 微信一次性订阅授权、额度扣减、按需提醒、费用日期与逾期扫描；家庭 30 天回收站和删除回执。

## 验证

```bash
./scripts/check.sh
```

真实 MySQL 接口集成测试（只创建并清理带 `test_` 标识的测试家庭和用户）：

```bash
cd server
FH_TEST_MYSQL_DSN='family:你的密码@tcp(127.0.0.1:13306)/family_handover?charset=utf8mb4&parseTime=true&loc=Asia%2FShanghai' \
  CGO_ENABLED=0 go test ./internal/handler -run TestFamilyWorkflowMySQL -v
```

集成验证涉及家庭审批、越权拦截、计划 / 课时幂等生成、请求幂等、并发去重、接送冲突、离线时间戳、删除同步、导出、网页登录码一次性兑换、解散恢复。单元测试覆盖时区、星期日、跨月、规则边界、睡眠交集、风险阈值及 JWT。Node 测试覆盖断网后的持久化重试、请求 ID 复用、推送中的撤销和墓碑不复活。

完整验证记录见 `docs/交付验证.md`。原生页面接口契约检查可在本地服务运行时执行 `node scripts/mini-runtime-check.js`。

本机安装微信开发者工具时，检查脚本会调用它的 WXML / WXSS 编译器。**这不替代 iOS / Android 真机验收。**

## 部署与交付边界

详见 `docs/部署与验收.md`，容器配置为根目录 `compose.yaml`，Nginx 示例为 `deploy/nginx.conf`。

本版实现 P0 与 P1 主流程，商业化仅接入微信流量主 Banner 广告，暂不接支付或会员。广告位在时间轴和我的页底部；ID 留空不展示，失败自动收起，不影响记录和导出。配置方法见 `docs/流量主接入.md`。导出在当前版本免费开放给管理员。作品图使用服务端私有文件目录与短期签名链接，部署时须持久化上传卷并一并备份；尚未切换为第三方云对象存储。成长册覆盖最近 30 天，可在网页打印保存 PDF，不含服务端 PDF 排版引擎。

微信真实登录、消息送达、内容检查和真机表现仍需你的 AppID / Secret、模板、备案域名及微信平台配置验证。隐私政策 / 用户协议是开发版文本，上线前必须填入实际运营主体、联系方式和第三方处理清单。当前尚未发布到微信，也未部署到公网。


商业部署 / 源码定制 / 私有化交付，请联系：QQ / 微信同号 467643531
