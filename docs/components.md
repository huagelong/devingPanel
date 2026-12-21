# 同一项目发布多种组件

在「项目 → 构建配置」添加组件。先点「测试构建」检查产物，再保存项目并绑定目标主机。在「发布」中勾选组件和目标主机，点击「完成调整」进行预检。所有选中的组件共用这批主机。核对启动顺序、命令和 systemd 文件后再确认发布。

```text
项目  shop
  ☑ api  →  ☑ Docker Compose  →  ☑ worker  →  ☑ web
  主机  ☑ 测试机 A    ☑ 测试机 B    并行度 1
  完成调整 → 预检 → 预览并确认 → 本机构建 → SSH 上传 → 按顺序切换和检查
```

## 配置示例

项目根目录的 `devingpanel.yaml` 必须包含顶层字段 `version: 1`。三种发布方式共用这个格式版本，数字 1 不加引号。`tag` 用于生成每次发布的标签。

- 只发布 Docker 时，填写 `builds` 和 `deploy.compose.files`。
- 只发布应用或静态网站时，填写 `components`。
- 混合发布时，两组配置写在同一个文件里，用 `docker_index` 指定 Compose 的执行位置。

下面的 `devingpanel.yaml` 适用于已有 Java、Go 和前端子目录的项目。按实际文件名修改 `output`。示例要求每台目标机都有 `shop` 用户，并在面板的「环境变量」中配置 `API_PORT` 和 `APP_MODE`。

```yaml
version: 1
name: shop
tag: "{timestamp}"
components:
  - name: api
    kind: java
    workdir: backend
    command: mvn clean package
    output: target/shop.jar
    directory: /opt/apps/shop/api
    unit: shop-api
    user: shop
    runtime: /usr/bin/java
    options: -Xmx512m
    environment: "SERVER_PORT=API_PORT APP_MODE"
    health: http://127.0.0.1:8080/health
    timeout: "90"
  - name: worker
    kind: go
    workdir: worker
    command: go build -o dist/app .
    output: dist/app
    directory: /opt/apps/shop/worker
    unit: shop-worker
    user: shop
  - name: web
    kind: static
    workdir: frontend
    command: npm ci && npm run build
    output: dist
    directory: /opt/apps/shop/web
```

要加入 Docker，在同一文件末尾追加以下顶层字段，并准备 Dockerfile 和 Compose 文件。示例中 `docker_index: 1` 表示第一个应用启动后执行整组 Compose，默认值 0 表示先启动 Compose。只选部分组件时保留相对顺序。混合发布走 SSH 直传，要求镜像带健康检查。预检会拒绝在 Compose 中使用 `healthcheck.disable: true` 或 `test: ["NONE"]` 关闭检查的配置。只选 Compose 时沿用原来的镜像传输设置。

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

每个项目最多配置 30 个应用组件。名称以字母开头，`compose` 为保留名。每个组件使用独立目录，各目录不能互相包含。

## 本机构建

`workdir` 相对项目根目录，`.` 代表根目录。`output` 相对工作目录。Windows 使用 cmd，其他系统使用 /bin/sh。命令会以当前桌面用户的权限执行，只运行可信项目。不要把令牌、密码写入构建命令、启动参数或产物。构建脚本应在失败时返回非零退出码，并避免沿用残留文件。

| 类型 | 产物 | 目标机要求 |
| --- | --- | --- |
| java | 主清单段含非空 Main-Class 的可执行 JAR | 指定兼容的 Java 绝对路径 |
| go | Linux amd64 或 arm64 可执行文件 | 满足程序的动态库要求 |
| node | 包含入口和生产依赖的完整目录 | 指定 Node.js 绝对路径和目录内的 `entry`，如 `server.js` |
| static | 前端构建目录 | 将现有 Web 服务器的站点根目录设为 `<部署目录>/current/app` |
| custom | 包含 Linux 可执行文件和配套资源的目录 | `entry` 指向目录内的 ELF 程序 |

相同工作目录、命令和目标平台的构建可复用。面板在执行下一条构建命令前打包同组产物，服务仍按配置顺序启动。Maven 多模块可以共用根目录和 `mvn clean package`，分别填写各模块的 JAR 路径。Java 和静态站点按 `portable` 构建。其他组件按目标平台构建，可读取 `DEVINGPANEL_PLATFORM`。Go 还会设置 `GOOS=linux` 和 `GOARCH`。测试构建默认按 linux/amd64 检查。单批混合 amd64 和 arm64 沿用验收开关 `DEVINGPANEL_BATCH_ACCEPTANCE=1`。

Node.js 服务可使用打包后的独立目录。Next.js 等项目需在本机将运行所需的静态资源、public 和依赖一并放进产物目录。原生依赖须匹配目标 Linux 架构、系统库和 Node.js 版本。面板检查 .node 文件的 ELF 架构，服务器不执行 npm install。打包目录时，面板会检查各层子目录。发现 `.env`、`.env.*`、`.npmrc`、`.git`（不区分大小写）或指向目录外部的链接时会停止打包。

## 目标机与恢复

- Linux 需要 SSH、SFTP、Bash、GNU tar、sha256sum、realpath、readlink 和常用 GNU 文件工具。纯应用发布无需 Docker。静态站点需要部署目录写权限，面板不改 Web 服务器配置。
- 安装系统服务需要 root SSH 和运行中的 systemd。使用 root 拥有、组和其他用户不可写的部署路径及上级目录。进程以已有普通用户运行。默认模板使用 nobody，建议换成业务专用用户。面板预览并安装 `/etc/systemd/system/<unit>.service`，后续发布自动重启。主机详情的「系统服务」可查看状态、最近 100 条日志、启停和重启。Java 模板通过 `SuccessExitStatus=143` 将 JVM 收到停止信号后返回的 143 视为正常退出。
- `options` 是 Java 或 Node.js 的运行时参数，`args` 是程序参数，均按空白分隔，不支持带空格的单个参数。`environment` 只写映射，主机专属变量优先。示例将 API_PORT 的值传给 SERVER_PORT，APP_MODE 保持原名。变量值保存在远端各版本权限为 0600 的 env 文件中。回滚会恢复该版本的变量和服务配置。
- 先上传和校验，再切换 `current` 到 `releases/<版本号>`。应用目录为 `current/app`。把持久化数据和日志放在版本目录外，避免改变部署摘要。服务默认检查运行状态及主进程工作目录。可追加本机 HTTP、HTTPS 或 TCP 检查，如 `tcp://127.0.0.1:9000`。HTTP 需要 curl，TCP 需要 timeout。超时默认 60 秒，可填 1 到 600 的字符串。静态站点无地址时只核对版本切换。
- 启动或检查明确失败时，默认在这台主机上逆序恢复已切换且有可用旧版本的组件，可在确认页关闭。首次发布、旧版本不健康、材料丢失等情况可能无法恢复。其他主机已完成的更新会保留。下一批暂停，可跳过失败主机继续或终止。结果不明时先核实。混合发布的 Compose 尚未核实时，同一项目不能向这台主机单独重发 Compose。客户端重启后，未开始的应用任务需要重新发起。终止混合批次后，面板会删除本次导出且没有任务引用的本机镜像包。
- 发布历史详情中可按组件重发失败项或回滚到已验证且仍保留的应用版本。Compose 单独回滚。清理策略按项目、主机和组件分别计数，跳过当前版本和已修改的目录。即使后续组件失败或跳过该主机，已通过检查且未回滚的组件仍计入保留数量，对应的镜像也受保留策略保护。当前链接失效或指向其他组件时，暂停清理该组件的历史版本。保留本机历史以便核对远端版本。

## 验收用例

在仓库根目录运行以下命令。集成测试使用临时目录和本机回环 SSH，需要 Go、JDK、Node.js、Bash 和 GNU 文件工具。服务安装用例将 unit 写入临时目录，用模拟的 systemctl 记录调用。断线恢复用例使用模拟的 Docker 查询结果，清理预览用例只检查临时目录。Windows 使用 Git for Windows 的 Bash，需允许创建符号链接。

```sh
go test -count=1 ./...
go vet ./...
go test -tags integration ./internal/desktop -run 'TestApplicationToolchains|TestStaticSSHDeploymentAndRollback|TestServiceActivationOverSSH|TestInterruptedComposeRecovery|TestInterruptedComponentRollback|TestCleanupRequiresValidActive' -count=1 -timeout 150s
```

### 两台 Linux 主机实测

使用独立测试项目，绑定两台同架构主机 A、B，并行度设为 1。记录两台机器原有的服务、容器、镜像和监听端口。测试服务只监听回环地址，接口返回构建版本和主机专属变量，网站首页显示构建版本。每次发布后，从目标机请求这些地址，同时核对容器健康状态和发布历史。

| 操作 | 预期结果 |
| --- | --- |
| 只发布 JAR、Go、Node.js 服务和静态网站 | 两台均可访问。预览的 unit 与安装文件一致，进程以指定普通用户运行，env 文件权限为 0600。另在未安装 Docker 的主机上验证一次。 |
| 记录三个服务的 MainPID，只更新网站 | 两台的首页版本都更新，六个进程号均未改变。 |
| 按 Java → Go → Compose → Node.js → 网站的顺序发布 v1，再升级到 v2 | 五项均为 v2，容器健康。分别在主机详情查看 Node.js 日志，停止、启动并重启，核对运行状态。停止 Java 后应显示已停止，systemd 的 Result 应为 success，再启动并检查接口。 |
| 发布 v3，将网站健康检查指向未监听的本地端口 | A 报告检查失败，依次恢复网站、Node.js、Compose、Go 和 Java。核对五项均回到 v2。B 仍在等待，终止批次后确认 B 的版本和进程号不变。 |
| 关闭自动恢复，保留同一错误检查地址，发布 v4 | A 的网站检查失败，已切换的组件保留 v4。终止批次后，B 仍为 v2。 |
| 只把 A 的网站回滚到 v2，再修改 A 上未使用的 v1 网站文件 | 其他组件保持原版本。面板拒绝回滚到已修改的 v1，清理时也跳过该目录。 |
| 单独发布 Node.js，在切换版本后、健康检查前断开本次 SSH 连接 | 任务显示待核实。重连后核对当前版本、文件摘要、进程和接口，再确认任务结果。 |

另用独立测试项目核对版本保留。先在 Compose 中禁用健康检查，确认混合发布在上传前停止。恢复健康检查，向两台主机发布 Go、Compose 和网站 v1。关闭自动恢复，让 A 的网站在 v2 检查失败，终止后续批次。仅在隔离的测试客户端中将保留数改为 1，预览应只列出 A 的 Go 和 Compose v1。清理后核对 A 的 v2 服务、B 的 v1 服务和两台共用的本机 v1 镜像包仍可用。

测试结束后仅移除本次创建的服务、容器、镜像和版本目录，按测试前的清单复查两台机器。
