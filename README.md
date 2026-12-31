# 🐹 DockHamster · 容器仓鼠

<p align="center"><img src="docs/logo.png" width="112" alt="DockHamster"></p>

<p align="center">
  <a href="https://hub.docker.com/r/libremk66/dockhamster"><img src="https://img.shields.io/docker/v/libremk66/dockhamster?label=docker%20hub&logo=docker&logoColor=white" alt="Docker Hub"></a>
  <a href="https://hub.docker.com/r/libremk66/dockhamster"><img src="https://img.shields.io/docker/pulls/libremk66/dockhamster" alt="Docker Pulls"></a>
  <a href="./LICENSE"><img src="https://img.shields.io/badge/license-AGPL--3.0-blue" alt="License"></a>
</p>

> **Docker 容器管理面板 · 增强版**
> 基于 [onlyLTY/dockerCopilot](https://github.com/onlyLTY/dockerCopilot)（AGPL-3.0）二次开发，专注"省心的容器运维"：自动更新、旧镜像清理、整组更新、多渠道通知（飞书/企业微信/QQ 官方应用）、任务中心与历史记录、实时字节级进度、列表化界面、镜像加速源、更新健康校验与自动回滚、面板自更新、容器异常守护、Web 端口直达。

## 目录

- [一、它是什么](#一它是什么)
- [二、相对原项目新增了什么](#二相对原项目新增了什么)
- [三、界面预览](#三界面预览)
- [四、快速开始](#四快速开始)
- [五、Compose 项目支持](#五compose-项目支持)
- [六、自动更新怎么用](#六自动更新怎么用)
- [七、上游与致谢](#七上游与致谢)
- [八、许可](#八许可)
- [📖 功能详解 · FEATURES.md](./FEATURES.md)

## 一、它是什么

一个自托管的 Docker 容器管理面板：启动 / 停止 / 重启、镜像管理与清理、容器迁移、容器更新检测，以及本版重点增强的**自动更新**能力。

- 纯 Docker 部署，单容器运行（内置前端，无需额外服务）
- 所有增强功能都可以不用：**不配置白名单 = 纯手动模式**，行为与原项目一致
- 配置持久化在 `/data/config/`，UI 保存即生效

## 二、相对原项目新增了什么

**核心一句话**：会自己看、自己更新、出问题自己回滚；全程可见、可追溯、能通知。

- ⚡ **自动更新**：白名单 + cron 计划；「检查更新」独立可配，随点随查
- 🔁 **限流自动重试**：拉取遇到临时限流（429 / `toomanyrequests`）或连接瞬断时自动退避重试，不再失败一次就等下一轮
- 🗑️ **旧镜像清理**：引用计数保护，还有容器在用就绝不删
- 👥 **整组更新**：共用镜像只拉一次、依次重建
- 🔔 **通知 8 渠道**：飞书 / 企业微信 / QQ 官方机器人 / 钉钉 / Bark / Server酱 / Telegram / Webhook
- 🗂️ **任务中心**：所有任务一处看全；历史记录落盘留存、标明触发方式、可多选删除
- 📊 **真进度**：字节级 + 速度 + 分段聚合；切页、刷新都不丢
- 🏷️ **快照回滚**：旧镜像自动留档，一键回到任意历史版本（可逆）
- 📦 **容器迁移**：体检 → 打包 → 预检导入；目标机没装面板也能还原
- 🩺 **健康校验**：更新后自检，异常自动回滚，服务不会被更新搞挂
- 🚀 **加速源**：内置源一键测速；加速拉取、更新走加速（失败回退直连）
- 🔑 **私有仓库**：按 registry 配凭据（ghcr.io / Docker Hub / 自建），私有镜像也能检测更新与拉取
- 🔄 **面板自更新**：接力容器替换，失败自动回滚
- 🐕 **容器守护**：退出 / OOM / 反复重启告警，恢复也通知
- 🧭 **端口直达**：容器端口一键开 Web 界面；图标自动匹配
- 🔗 **镜像源直达**：容器 / 镜像行按实际拉取来源显示 Docker Hub / GHCR / LinuxServer 文档入口；第三方 registry 不伪造链接
- 📐 **响应式容器页**：宽屏五列表格，窄屏卡片布局；名称 / 镜像列不再被状态与操作挤压
- 🧩 **Compose 项目视图**：按项目分组看全貌（文件可达性 / 挂载引导 / 变量体检 / 原文日志）；更新走 compose 原生语义；配置可导出、可定时备份到 WebDAV
- 🩹 **上游修复**：多 RepoDigests 误报、缓存并发、更新保持原状态、无标签镜像不再误报"有更新"
- 🧹 **资源清理**：未使用卷 / 网络 / 构建中间层分类清理；停用项目的卷逐卷勾选确认后才删

> 详细说明（每条展开了讲）见 [FEATURES.md](./FEATURES.md)。

## 三、界面预览

**容器页**（列表行内即为自动更新开关与上次结果；镜像源列直达 Hub / GHCR / LinuxServer 文档；运行中容器的端口直接显示为可点按钮，图标自动匹配；更新中的容器在整行下方展开实时进度；无标签镜像标记「无法检测」而非误报有新版本；宽屏表格 / 窄屏卡片）：

![容器页](docs/screenshots/containers.png)

**镜像加速源**（一键测速按延迟排序，「加速拉取」把 Docker Hub 镜像走选定源拉取后自动打回原名）：

![加速源](docs/screenshots/accelerator.png)

![加速拉取](docs/screenshots/accelerator-pull.png)

**面板自更新**（侧栏提示有新版本时一键接力更新，失败自动回滚；也保留命令行方式）：

![自更新](docs/screenshots/self-update.png)

**镜像页**（总镜像 / 使用中 / 未使用 / 快照 / 无Tag 统计卡筛选，支持搜索）：

![镜像页](docs/screenshots/images.png)

**共用镜像整组更新**（点「更新」时自动识别共用同一镜像的其他容器）：

![共用镜像弹窗](docs/screenshots/group-update.png)

**快照与回滚**（更新前自动留快照；容器行点「回滚」即可回到任意历史版本）：

![回滚](docs/screenshots/rollback.png)

**容器迁移**（镜像体检找出"换机即丢"的镜像 → 打包 → 导入预检）：

![迁移体检](docs/screenshots/migrate-report.png)

![迁移导入预检](docs/screenshots/migrate-import.png)

**「Compose」页**（项目 → 服务分组视图，文件可达性标注；可读项目支持查看 compose 原文与容器日志）：

![Compose 页](docs/screenshots/compose.png)

![查看原文](docs/screenshots/compose-file.png)

**自动更新页**（执行计划 / 白名单 / 旧镜像策略）：

![自动更新页](docs/screenshots/auto-update.png)

**多渠道通知**（卡片式渠道管理：➕ 添加渠道、点卡片改配置、每渠道独立测试；飞书/企业微信/QQ 支持官方应用模式）：

![通知渠道](docs/screenshots/notify.png)

**「任务」页**（所有拉取/更新任务统一汇总：进行中实时进度 + 历史记录长期留存，按触发方式标记、支持多选删除）：

![任务页](docs/screenshots/tasks.png)

## 四、快速开始

```yaml
# docker-compose.yml
services:
  dockhamster:
    image: libremk66/dockhamster:latest
    container_name: dockhamster
    restart: always
    environment:
      - TZ=Asia/Shanghai
      - secretKey='改成你自己的密钥'   # 要求：大于8位且非纯数字；建议加引号（纯数字不加引号会被 YAML 解析成数字而报错）
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - ./data:/data
      # 可选：挂载 compose 配置文件所在目录 → 详情见面板「Compose」页
      # 具体挂载路径请根据 面板「Compose」页的自动检测结果，以下仅为示例
      # - /opt/stacks:/opt/stacks:ro # 自己写 compose 文件的统一目录
      # - /volume1/docker:/volume1/docker:ro # 群晖 Container Manager 的项目目录
      # - /portainer-data:/portainer-data:ro # Portainer 的数据目录（compose/<id>/ 所在处）
    ports:
      - "12712:12712"
```

```bash
docker compose up -d
# 浏览器打开 http://<你的主机>:12712 ，输入 secretKey 登录
```

> ⚠️ **secretKey 是必须项**：这是面板唯一的登录凭据，请务必替换为高强度的自定义密钥（≥8 位且非纯数字）。**未配置或不合格时面板会拒绝启动**（日志会给出明确提示）——这是有意的保护：面板挂着 Docker socket，空密钥等于把整台机器的容器管理暴露出去。

## 五、Compose 项目支持

从「容器视角」升级到「项目视角」：自动按 compose 项目分组，更新走 compose 原生语义，配置可导出、可自动备份。

### 5.1 「Compose」页（零配置即可用）

按容器 labels 自动聚合出**项目 → 服务**视图，每个项目标注**文件可达性**：

| 状态 | 含义 | 更新行为 |
|---|---|---|
| ✅ 可读 | 面板能读到 compose 文件 | 按文件语义重建：文件里改的端口 / 环境变量 / 版本都会生效，不产生配置漂移 |
| ⚠️ 需挂载 | 读不到文件 | 回退"按容器现状重建"：镜像照常更新，但文件里的改动不生效 |

- **挂载引导**：页面自动检测"需要挂载哪些目录"（Portainer 的 `/data/compose/<id>` 会换算成宿主真实路径），给出可直接复制的挂载写法（compose / docker run 两种）；左右路径保持一致、**只读 `:ro` 即可**，挂载后重建面板即升级为「可读」
- 项目行可展开查看服务明细（容器名 / 镜像 / 更新状态），并支持**查看原文 / 日志**（只读）
- **变量体检**：文件里的 `${X}` 在面板侧解析不了时会明确提示（这类栈的变量多半存在面板数据库里，更新前注意核对）
- 高级设置里可配置**路径修正（额外根目录）**：同一份数据在面板里挂到别的路径时用它兜底

### 5.2 配置导出与自动备份

- **导出配置**：一键打包可读项目的 compose 文件（含同目录 `.env`）下载，支持全部 / 单项目；可选 **AES-256 密码加密**（解压用 `7z x` / 7-Zip）
- **自动备份到 WebDAV**：按 cron 计划把配置包上传到你的 WebDAV（群晖 / 坚果云 / Nextcloud / Alist 等）；支持远端**保留份数**、可选加密、失败告警（通知开关在「自动更新」页的通知区）

### 5.3 更新通道与回退

compose 管理的容器的更新自动走 compose 通道：`docker compose up -d --force-recreate --no-deps <service>` —— 只重建目标服务、不触碰同项目其他容器、compose labels 与配置保持一致不产生漂移。文件不可读或面板内没有 compose 命令时，**自动回退 API 重建通道**并在更新进度里明确提示（功能不中断，但文件改动不生效），按「Compose」页的挂载引导补齐目录即可恢复；compose 命令真正执行失败则按错误返回、不回退。非 compose 容器不受影响，始终走原有通道。旧镜像清理 / 快照策略同样适用于 compose 通道：更新完成后按设置处理旧镜像，并在更新进度与统计里体现。

### 5.4 部署要求

1. 镜像已内置 compose plugin（自建镜像确保安装 `docker-cli-compose`）—— 官方镜像开箱可用
2. 让面板能读到 compose 文件：按「Compose」页的**自动检测结果**挂载（相同路径、只读即可）
3. （可选）同一数据卷在宿主上有多个挂载视角时，用「Compose」页高级设置的**额外根目录**做路径修正；也兼容环境变量 `COMPOSE_ALT_ROOTS`（逗号分隔前缀）

## 六、自动更新怎么用

1. 打开侧栏 **「自动更新」** 页：勾选要自动更新的容器（或勾"全部容器"）、设定 cron 计划（默认每天 04:07，刻意错开整点）、按需配置通知渠道
2. 或直接在**容器页**列表里点某个容器的**自动更新开关**快捷加入白名单
3. 想验证效果：点「立即运行」，在「任务」页 →「历史记录」里看结果（含成功清单、失败原因、清理统计）
4. 建议：白名单先从**不怕重启的服务**开始（面板类/工具类），数据库等敏感容器用「排除名单」排除

💡 **共用同一镜像的多个容器**（例如两个 syncthing）建议**都勾上**：同一镜像只拉取一次，然后依次更新；旧镜像在最后一个使用者更新完成后才清理，未勾选的容器会一直提示「有新版本」。

💡 拉取遇到临时限流（例如 GHCR 的 `toomanyrequests`）会自动退避重试；仍失败时可在「仓库凭据」配置 ghcr.io 的 GitHub Token（`read:packages`）。Docker Hub 加速源只对 Docker Hub 镜像生效，对 ghcr.io / lscr.io 无效。

⚠️ 自动更新会重建容器（等价于 `docker compose up -d` 的效果），请自行评估服务中断影响。

💡 通知卡片里还有一个默认开启的 **「容器异常告警」** 开关：容器意外退出 / 被 OOM / 反复重启会走同一套通知渠道推送（面板主动操作不误报）。

## 七、上游与致谢

DockHamster 的前身是原项目的一个增强分支，现已作为独立项目维护。

### 贡献者

- **[onlyLTY](https://github.com/onlyLTY) · [dongshull](https://github.com/dongshull)** —— 上游原作者（后端 / 前端），本项目的一切基础，**版权归原作者所有**
- **[ifsherlock](https://github.com/ifsherlock)** —— 设计参考：本项目的**面板自更新（接力容器方案）**、**镜像加速源管理**、**Web 端口直达 / favicon** 的思路来自这个[维护版分支](https://github.com/ifsherlock/dockerCopilot)（同为 AGPL-3.0）
- **[wthsama](https://github.com/wthsama)** —— 代码贡献：**compose 感知更新与单服务重建**、compose 原文 / 日志接口（[PR #2](https://github.com/libremk66/DockHamster/pull/2)，v1.4.1 合入）

> 还有每一位提交 Issue、给出建议的使用者——本项目的多项修复（如"更新完仍提示有更新"）都由你们的反馈推动。

- 本项目的多项通用修复已向上游提交 PR（[#166](https://github.com/onlyLTY/dockerCopilot/pull/166)），欢迎去官方 issue 下 +1
- 完整功能与 API 说明见 [FEATURES.md](./FEATURES.md)；版本变更记录见 [CHANGELOG.md](./CHANGELOG.md)；上游原始 README 备份见 [README.upstream.md](./README.upstream.md)

## 八、许可

- 本项目遵循 **AGPL-3.0**（与上游一致，见 [LICENSE](./LICENSE)）。
- **完整源码即本仓库**：使用本镜像通过网络提供服务时，由此即可获取对应源码（AGPL §13）。
- 本分支为社区增强版，非官方发布；使用风险自负。
