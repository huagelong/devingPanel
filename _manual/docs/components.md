# 项目配置文件字段参考

项目根目录按发布方式使用固定配置文件，也可以在主机分组设置了环境代号时放到 `.devingpanel/<代号>/` 下。所有文件均使用 UTF-8 编码，最大 64 KiB，文件内只写一份 YAML 文档。目标主机分组、环境变量值和 SSH 凭据保存在面板本机，详见[配置保存位置](guide/projects.md)。

| 发布方式 | 配置文件名 |
| --- | --- |
| Docker Compose | `devingpanel.docker.yaml`（兼容读取旧版 `devingpanel.yaml`） |
| 直接编译发布 | `devingpanel.direct.yaml` |
| 混合发布 | `devingpanel.mixed.yaml` |

## 配置示例

| 本次要发布什么 | 需要的顶层字段 | 可复制的完整示例 |
| --- | --- | --- |
| 一个或多个应用 | `components` | [Java](guide/java.md)、[Go](guide/golang.md)、[Node.js](guide/nodejs.md)、[静态网站](guide/static.md) |
| 只有容器 | `builds` 和 `deploy.compose.files` | [Dockerfile、Compose 和项目配置](guide/docker.md) |
| 应用和容器 | 上述两组字段，按需加 `docker_index` | [四个组件发到两台机器](guide/mixed.md) |

所有项目都要写以下三个字段。格式版本与每次发布的版本标签各有用途。

| 字段 | 怎么填 | 示例 |
| --- | --- | --- |
| `version` | 配置格式版本，固定为整数 1，不加引号 | `version: 1` |
| `name` | 方便在项目列表中识别的名称 | `name: shop` |
| `tag` | 每次发布时生成标签的规则。时间戳用 UTC 时间，Git 规则读取当前仓库的完整提交哈希 | `tag: "{git-sha}-{timestamp}"`。没有 Git 提交时用 `tag: "{timestamp}"` |

### 如何在现有配置中加入容器

先用[快速入门](guide/quick-start.md)里的 `build.cjs` 和下面这份配置发布静态网站。

```yaml
version: 1
name: panel-demo
tag: "{timestamp}"
components:
  - name: web
    kind: static
    workdir: .
    command: node build.cjs
    output: dist
    directory: /opt/panel-demo/web
```

要在同一台机器上再启动一个容器，按[Docker 指南](guide/docker.md)准备 `public/index.html`、`Dockerfile` 和 `compose.yaml`。切换为混合发布后将下面这段写入 `devingpanel.mixed.yaml`（兼容旧版 `devingpanel.yaml`）末尾。`docker_index: 1` 表示先切换网站，再启动容器组。

```yaml
docker_index: 1
builds:
  - service: gateway
    dockerfile: Dockerfile
    image: shop-gateway
    platform: auto
deploy:
  compose:
    files: [compose.yaml]
```

## 先分清路径从哪里开始算

在「项目 → 构建配置」展开组件，可以按下面的对应关系检查配置。

| 面板输入项 | YAML 字段 | 填什么 |
| --- | --- | --- |
| 项目内工作目录 | `workdir` | 从项目根目录找到要执行命令的子目录。在根目录执行就填 `.` |
| 本机构建命令 | `command` | 只填命令，不要复制 `command:` 前缀 |
| 产物路径（相对于工作目录） | `output` | 在工作目录中生成的文件或目录，不要再加一遍工作目录名 |
| 远端部署目录 | `directory` | 服务器上该组件独占的绝对路径，例如 `/opt/apps/shop/api` |
| 运行账号（须已存在） | `user` | 常驻程序在服务器上使用的普通账号。静态网站省略此项 |

假设项目在 `D:\work\shop`，要发布后端 JAR。下面四项分别描述构建时和启动时用到的路径。

| 位置 | 配置 | 最终路径或用途 |
| --- | --- | --- |
| 开发电脑 | `workdir: backend` | 在 `D:\work\shop\backend` 运行 Maven |
| 开发电脑 | `output: target/shop.jar` | 打包 `D:\work\shop\backend\target\shop.jar` |
| Linux 服务器 | `directory: /opt/apps/shop/api` | 发布后从 `/opt/apps/shop/api/current/app/app.jar` 启动 |
| Linux 服务器 | `runtime: /usr/bin/java` | 在服务器上执行的 Java。要换本机编译器，见[本机环境](guide/local-environment.md) |

## 应用组件 components

先填 `name`、`kind`、`workdir`、`command`、`output` 和 `directory`，再按类型补齐下表中的字段。

| 类型 | 还要填哪些字段 |
| --- | --- |
| 静态网站 `static` | 无 |
| Go 程序 `go` | `unit`、`user` |
| Java 服务 `java` | `unit`、`user`、`runtime` |
| Node.js 服务 `node` | `unit`、`user`、`runtime`、`entry` |
| 自定义常驻服务 `custom` | `unit`、`user`、`entry`（可选 `runtime`、`options`） |
| 自定义一次性任务 `custom` | `entry`（`unit` 与 `user` 留空，可选 `runtime`、`options`） |

最多 30 个组件。每个组件单独填写以下字段。面板按列表顺序切换和检查，所有选中的组件共用本次选择的主机。

| 字段 | 何时需要 | 填写规则 |
| --- | --- | --- |
| `name` | 必填 | 项目内唯一，忽略大小写。字母开头，后续可含字母、数字、点、下划线、短横线，最多 120 个字符。保留名 `compose` 不可用 |
| `kind` | 必填 | 见下表，按最终产物选择 |
| `workdir` | 必填 | 执行构建命令的目录，相对项目根目录。`.` 表示根目录 |
| `command` | 必填 | 本机执行的一行命令。Windows 用 cmd，其他系统用 `/bin/sh` |
| `output` | 必填 | 相对 `workdir` 的产物路径，填写具体文件或目录 |
| `directory` | 必填 | Linux 绝对路径，例如 `/opt/shop/api`。至少两级。各组件独占目录，不能相同或互相包含 |
| `unit` | 常驻服务必填 | systemd 服务名，项目内唯一，不加 `.service`，例如 `shop-api`。静态网站与无 systemd 的一次性 `custom` 任务留空 |
| `user` | 常驻服务必填 | 服务器已存在的非 root 账号。默认模板使用 `nobody`，建议改用业务专用账号。静态网站与一次性 `custom` 任务不能填写 |
| `runtime` | Java、Node.js 必填，自定义程序可选 | 服务器上解释器或虚拟机的绝对路径，例如 `/usr/bin/java`、`/usr/bin/python3` 或 `/bin/sh` |
| `entry` | Node.js、自定义程序必填 | 相对产物目录的入口，例如 `server.js`、`bin/worker` 或 `deploy.sh` |
| `options` | Java、Node.js 可选，自定义程序填写 `runtime` 时可选 | 传给运行时的选项，例如 `-Xmx512m` 或 `-u` |
| `args` | 非静态组件可选 | 传给业务程序的参数。`args` 和 `options` 都按空白分隔，单个参数不能包含空格 |
| `environment` | 非静态组件可选 | 多个映射用空格分隔。`SERVER_PORT=API_PORT APP_MODE` 从当前主机分组读取两个值，详见[映射示例](guide/environment.md) |
| `persist` | 可选（全部组件） | 空格分隔的相对路径，最多 20 个，不能含 `.git`、`.env`、`.npmrc`，也不能重复、互相嵌套或与启动文件冲突。部署时软链到 `<directory>/shared/`，发版与回滚不丢失。常驻服务归属运行账号并设置 `HOME`，静态网站和一次性任务不改属主（一次性任务存在 `shared/` 时同样设置 `HOME`） |
| `pre_start` | 可选（全部组件） | 字符串数组，最多 10 条。须以 `./` 或绝对路径开头，行首加 `-` 可忽略失败；相对 `./` 脚本打包时自动赋予 `0755` 权限。常驻服务按顺序写入 systemd `ExecStartPre=`，静态网站和一次性自定义任务在切换 `current` 软链前按顺序执行 |
| `post_start` | 可选（全部组件） | 字符串数组，最多 10 条。规则同 `pre_start`。常驻服务写入 systemd `ExecStartPost=`；静态网站在切换 `current` 后执行，一次性自定义任务在启动文件执行成功后执行 |
| `health` | 可选 | 从目标机访问的本地 HTTP、HTTPS 或 TCP 地址。省略时按组件类型执行默认检查 |
| `timeout` | 可选 | 等待检查通过或一次性任务执行的秒数，默认 60。填写 1 到 600 的字符串，例如 `"90"` |

### 产物与启动方式

| kind | output 指向 | 服务器上的启动方式 |
| --- | --- | --- |
| `java` | 主清单段有非空 `Main-Class` 的可执行 JAR | Java 加载 `current/app/app.jar` |
| `go` | 目标架构的 Linux ELF 可执行文件 | 直接运行 `current/app/app`，不填 `runtime`、`options` 或 `entry` |
| `node` | 带入口和生产依赖的目录 | Node.js 运行目录内的 `entry` |
| `static` | 网站构建目录 | 由现有 Web 服务器读取 `current/app`。不填服务、运行时、入口、参数或变量字段；可配置 `persist`、`pre_start`、`post_start` |
| `custom`（常驻服务） | 包含 Linux ELF 可执行文件（或配合 `runtime` 的脚本）及资源的目录 | 填写 `unit` 和 `user` 时作为 systemd 服务运行目录里的 `entry`；留空 `runtime` 时会校验 ELF 格式 |
| `custom`（一次性任务） | 包含脚本或 Linux 可执行文件及资源的目录 | `unit` 与 `user` 留空时不创建 systemd 服务，免 ELF 校验且入口（含目录内符号链接目标）自动打包为 `0755`。切换 `current` 后按 `timeout`（可用时）安全注入环境变量并执行一次 `entry`（留空 `runtime` 直接运行，否则由 `runtime` 运行），退出码为 0 即视为成功 |

ELF 是 Linux 常用的程序文件格式。上传 Windows 的 exe 或仅把文件改名，无法通过 Linux 程序检查。

## Docker 与 Compose

| 字段 | 何时需要 | 填写规则 |
| --- | --- | --- |
| `builds[].service` | 每个镜像必填 | 对应 Compose 服务名。以字母开头，可含字母、数字、下划线、短横线。服务名和转换后的镜像变量都不能重复 |
| `builds[].dockerfile` | 必填 | 项目内相对路径，例如 `Dockerfile` |
| `builds[].image` | 必填 | 每项使用不同的镜像名，与 Compose 中的镜像引用匹配 |
| `builds[].platform` | 必填 | `auto`、`linux/amd64` 或 `linux/arm64` |
| `builds[].args` | 可选 | 非敏感构建参数组成的键值表，值用字符串 |
| `deploy.compose.files` | 有镜像时必填 | 按顺序合并 1 到 30 个项目内的 YAML 文件。第一个必须在项目根目录 |
| `docker_index` | 混合项目可选 | 先执行多少个应用组件，再执行整组 Compose。默认 0，最大为组件总数。只选部分组件时保留相对顺序 |

镜像构建项最多 30 个。没有镜像时省略 `deploy` 和 `docker_index`。混合发布使用 SSH 直传，镜像必须带有效健康检查。只发布 Compose 时沿用镜像传输设置。详见[Docker 示例及限制](guide/docker.md)。

## 本机构建

在「构建配置」中，「本机构建命令」使用多行文本域显示（长命令自动折行，多步命令仍用 `&&` 写在同一行）。先点「测试构建」，弹窗会实时流式展示完整脱敏日志（支持运行中「终止」、结束后「复制日志」和「清空」）。确认新产物的位置和类型，再决定是否发往目标主机。

- 只运行可信命令。命令以桌面用户的权限执行。构建失败时让脚本返回非零退出码，避免误用上次残留的产物。
- 相同工作目录、命令和目标平台的构建可以复用。面板在执行下一条命令前打包同组产物，服务仍按配置顺序启动。Maven 多模块可共用根目录和 `mvn clean package`，分别填各模块的 JAR 路径。
- Java 和静态网站通常能共用一份产物，面板把这类构建标为 `portable`。Go、Node.js 和自定义程序按目标平台构建。测试构建默认检查 `linux/amd64`。
- 脚本可读取 `DEVINGPANEL_PLATFORM`。Go 构建会额外设置 `GOOS=linux` 和 `GOARCH`。普通模式下 AMD64 和 ARM64 主机需分两次发布，即便只发布网站也一样。
- Node.js 的原生依赖须匹配 Linux 架构、系统库和 Node.js 版本。面板检查 `.node` 文件架构，服务器不执行 `npm install`。包括 Next.js 在内的项目要把所需静态资源、`public` 和依赖一并打包。
- 打包目录时会检查所有子目录。发现 `.env`、`.env.*`、`.npmrc`、`.git`（不区分大小写）或指向目录外的链接时停止。不要把密码或令牌写入命令、启动参数或产物。

## 目标机与恢复

[主机准备](guide/hosts.md)列出了 Linux 工具、账号和目录权限。纯应用、静态网站和无 systemd 一次性任务无需 Docker（静态网站和一次性任务也不需要 `root` 或 systemd）。安装服务时，面板预览并写入 `/etc/systemd/system/<unit>.service`，后续切换时重启服务。Java 模板设置 `SuccessExitStatus=143`，将 JVM 收到停止信号后返回的 143 视为正常退出。

```text
/opt/apps/shop/api/
  current -> releases/<当前版本>
  shared/   持久化目录（配置了 persist 时创建）
  releases/<版本>/
    app/    程序或网站文件
    env     本次服务变量，权限 0600
    unit    本次服务配置（非服务为空文件）
    run     一次性任务执行指令（仅无 systemd 的 custom）
    pre_start / post_start  切换前后钩子（仅非服务的相应配置）
```

面板先上传、校验，再切换 `current`。把业务日志、缓存和可变数据放入 `persist`（或写到部署目录之外），以免改写版本目录后无法核对原版本（触发 `component files changed`）。回滚会恢复该版本的变量、服务配置或钩子并保留 `shared/` 数据。

| 检查方式 | 实际检查内容 |
| --- | --- |
| 未填 `health` | 核对当前版本。常驻服务还检查运行状态、服务文件及主进程工作目录；一次性自定义任务以退出码 0 视为通过。静态网站不会自动检查公网访问 |
| `http://127.0.0.1:8080/health` | 目标机用 curl 请求该路径。也支持 HTTPS |
| `tcp://127.0.0.1:9000` | 目标机用 Bash 和 timeout 尝试连接端口，不验证业务响应 |

协议名用小写。HTTP 和 HTTPS 地址使用 `localhost`、`127.0.0.1` 或 `[::1]`，不带账号密码、查询参数或片段。TCP 使用 `localhost` 或 `127.0.0.1` 加端口，不带路径。

检查失败时按[核实、回滚和清理](guide/rollback.md)逐台处理。服务启停、重启和最近 100 条系统日志见[系统服务](guide/hosts.md)。
