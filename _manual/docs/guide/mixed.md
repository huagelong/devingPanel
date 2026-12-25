# 在同一项目里发布多个组件

假设 `shop` 包含 Java 接口、Go 后台任务、前端静态网站和一个 Docker 服务。发布时可以只勾选其中几项。**所有勾选的组件都会发到所有勾选的主机。** 如果只想更新测试机 A 的前端，本次只勾选 `web` 和测试机 A。

需要同时启动 Node.js 服务时，参见[四个服务部署到两台主机](../examples/multi-service.md)。下面的 `web` 只发布网站文件，无需在服务器安装 Node.js。

## 先决定启动顺序

`components` 按列表顺序执行。`docker_index` 表示执行整组 Compose 之前，有几个应用组件排在前面。

| docker_index | 全选时的切换和检查顺序 |
| --- | --- |
| `0` 或省略 | Compose → api → worker → web |
| `1` | api → Compose → worker → web |
| `2` | api → worker → Compose → web |
| `3` | api → worker → web → Compose |

每项通过检查后再进行下一项。如果 Java 依赖 Compose 中的服务，选 `0`，并确保镜像的健康检查能反映依赖是否就绪。只选部分组件会保留相对顺序。例如下方配置只选 Compose 和 web 时，先更新 Compose。

### 先更新一台，还是让两台自动接着更新？

以 `docker_index: 1` 为例。Java 接口不依赖容器时才适合这个顺序。

```text
只选 A，勾选全部组件
A   api → gateway（Compose）→ worker → web
B   不更新。人工检查 A 后，再单独选择 B 发起下一次发布。

同时选 A 和 B，并行度为 1
A   api → gateway（Compose）→ worker → web
    A 全部通过后自动开始 B
B   api → gateway（Compose）→ worker → web
```

如果 A 的 `worker` 检查失败，`web` 不会开始，B 暂停等待。先看 A 的组件结果，确认哪些已经切回旧版，再决定重发范围。首次发布可能没有旧版本可以恢复。

## 准备文件

在项目根目录按[Docker 示例](docker.md)准备 `Dockerfile`、`public/index.html` 和 `compose.yaml`。另有以下三个子目录。

| 子目录 | 构建前提 | 预期产物 |
| --- | --- | --- |
| `backend` | 有 Maven 工程，应用监听 8080 | `target/shop.jar` |
| `worker` | 有可构建的 Go 主程序 | `dist/app` |
| `frontend` | 有 npm 锁文件和 build 脚本 | `dist/index.html` |

在根目录放一份完整的 `devingpanel.mixed.yaml`（兼容旧版 `devingpanel.yaml`）。只需要应用时，在「构建配置」切换到「直接编译发布」（使用 `devingpanel.direct.yaml`）。混合发布中，Docker Compose（镜像构建与 Compose 文件）会合并为一张卡片，与编译组件排在同一有序列表中并支持「编辑 / 收起」。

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
    health: tcp://127.0.0.1:8080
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

## 第一次发到两台主机

1. 确认两台机器架构相同，都具备[应用和容器所需的环境](hosts.md)。示例要求 `shop` 已存在、Java 位于 `/usr/bin/java`，8080 和 18080 端口可用。
2. 导入 `shop`，逐个测试应用构建。确认两台主机都在同一个命名分组（如 `测试`）中，在「基本信息 → 部署主机分组」点「+ 添加主机分组」勾选该分组，再点分组行「编辑」打开「部署环境」弹框，分别保存 `API_PORT`（`8080`）和 `APP_MODE`（`prod`）。
3. 打开「发布 → 执行」，选中四项。按上面的方式选主机和并行度，再点「完成调整」。
4. 混合发布使用 SSH 直传。镜像必须有有效健康检查，Compose 中不能使用 `healthcheck.disable: true` 或 `test: ["NONE"]` 关闭检查。单独勾选 Compose 时沿用镜像传输设置。
5. 预检通过后，按顺序检查构建命令、部署目录和服务文件。确认命令可信，勾选「我信任构建命令并确认远端配置」，点「开始发布」。
6. 核对发布结果中的每台主机和组件。到「系统服务」检查 api、worker，到「容器」查看 gateway，最后按[静态网站](static.md)核对首页。

某项失败时，先看[哪些组件会自动恢复](rollback.md)。其他主机已经完成的更新会保留。
