# 将 Java、Go、Node.js 和容器发到两台服务器

假设测试机 A、B 各自运行一套服务。先启动容器里的资源服务，再启动 Java 接口、Node.js 服务和 Go 后台任务。Go 任务必须能在两台机器上同时运行。如果定时任务只能运行一份，请把它单独发布到一台主机。

## 1. 准备本机目录

使用已有业务工程。在项目根目录按[容器示例](../guide/docker.md)创建 `Dockerfile`、`compose.yaml` 和 `public/index.html`，本例只复用这三个文件。根目录的 `devingpanel.yaml` 用第 2 步给出的完整配置。

```text
suite/
  devingpanel.yaml
  Dockerfile
  compose.yaml
  public/index.html               → gateway 容器中的测试页
  backend/pom.xml                 → target/suite.jar
  node-api/package.json
  node-api/package-lock.json      → dist/server.js 和生产依赖
  worker/go.mod
  worker/main.go                  → dist/worker
```

假设 Java 服务读取 `SERVER_PORT`，Node.js 服务读取 `PORT`，两者提供 `/health`。可按项目实际情况修改路径和端口。Node.js 的 `dist` 目录要能独立运行。Go 后台任务必须持续运行。三个程序读取 `SITE_ID` 区分当前机器。

## 2. 在 suite 根目录写入配置

```yaml
version: 1
name: suite
tag: "{timestamp}"
docker_index: 0
builds:
  - service: gateway
    dockerfile: Dockerfile
    image: shop-gateway
    platform: auto
deploy:
  compose:
    files: [compose.yaml]
components:
  - name: api
    kind: java
    workdir: backend
    command: mvn -B clean package
    output: target/suite.jar
    directory: /opt/apps/shop/suite-api
    unit: suite-api
    user: shop
    runtime: /usr/bin/java
    environment: "SERVER_PORT=API_PORT SITE_ID"
    health: http://127.0.0.1:8080/health
    timeout: "90"
  - name: node-api
    kind: node
    workdir: node-api
    command: npm ci && npm run build
    output: dist
    entry: server.js
    directory: /opt/apps/shop/suite-node
    unit: suite-node
    user: shop
    runtime: /usr/bin/node
    environment: "PORT=NODE_PORT SITE_ID"
    health: http://127.0.0.1:3000/health
  - name: worker
    kind: go
    workdir: worker
    command: go build -o dist/worker .
    output: dist/worker
    directory: /opt/apps/shop/suite-worker
    unit: suite-worker
    user: shop
    environment: SITE_ID
```

`docker_index: 0` 把整个 Compose 容器组放在最前。改成 `1` 则先启动 Java。每个 `unit` 和 `directory` 都要独立。调整启动顺序前，先确认前面的服务不依赖后面的服务。

## 3. 准备两台机器和四项变量

1. 参照[本机环境](../guide/local-environment.md)准备工具。在两台[目标服务器](../guide/server-setup.md)上检查架构相同、账号 `shop` 已存在，Java、Node.js、Docker、Compose 和 curl 可用。确认 18080、8080、3000 端口可用。此例与容器示例共用 18080，请勿同时部署到同一台主机。
2. 导入 `suite`，测试三个应用的构建。确认测试机 A、B 已加入命名分组（共用端口和不同 `SITE_ID` 时建议分别放进 `分组 A`、`分组 B`），在「基本信息 → 部署主机分组」勾选对应分组。
3. 点击分组行「编辑」打开「部署环境」弹框，逐项保存变量。检查两台机器的端口一致，健康检查才能共用上面的地址。

| 主机分组 | 变量名 | 示例值 |
| --- | --- | --- |
| `分组 A` | `API_PORT` | `8080` |
| `分组 A` | `NODE_PORT` | `3000` |
| `分组 A` | `SITE_ID` | `A` |
| `分组 B` | `API_PORT` | `8080` |
| `分组 B` | `NODE_PORT` | `3000` |
| `分组 B` | `SITE_ID` | `B` |

## 4. 发布并逐台验收

选择全部组件和两台主机，点「完成调整」。并行度选 1 时，A 全部通过后自动更新 B。需要人工批准再发 B 时，首次只选 A，验收后再单独发布 B。两次发布会分别构建，请保持本机代码一致。

核对三份服务文件、镜像和命令。保留失败自动恢复，确认命令可信并开始发布。混合发布通过 SSH 传输，镜像需要有效的健康检查。

在 A、B 上分别执行以下命令。

```sh
curl -fsS http://127.0.0.1:18080/
curl -fsS http://127.0.0.1:8080/health
curl -fsS http://127.0.0.1:3000/health
systemctl is-active suite-api suite-node suite-worker
```

第一条应返回 `shop-gateway v1`，其余接口返回各自的健康结果。最后一条应输出三行 `active`。再用应用自己的状态页或任务记录核对 `SITE_ID`，确认后台任务没有重复消费同一份业务数据。

## 5. B 更新失败怎么办

假设 B 的 Node.js 服务启动失败。先查 B 的 `suite-node` 日志和各组件实际版本。开启自动恢复时，面板只会在 B 上逆序尝试恢复已切换且留有可用旧版本的组件。A 会保留新版本。首次发布可能没有旧版本可用。

若 B 的 Java 和容器也已恢复旧版，修复后应在 B 上重新选择需要一起升级的组件。只重发 `node-api` 可能让它连接旧接口。若 B 显示「待核实」，先[核对远端结果](../guide/rollback.md)。
