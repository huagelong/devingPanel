# devingPanel

devingPanel 是一个桌面发布工具。你在自己的电脑上构建项目，通过 SSH 把构建好的文件或镜像发到 Linux 服务器。服务器不用安装面板客户端。

**第一次使用**，先[发布一个测试页面](docs/guide/quick-start.md)。用本机 Node.js 生成一个文件，上传到测试机后直接读取内容。这个练习无需域名、Docker 或 Web 服务器。

还没准备好环境时，先按项目检查[本机工具](docs/guide/local-environment.md)和[服务器环境](docs/guide/server-setup.md)。分不清构建、绑定主机和发布时，看[一次发布会做什么](docs/guide/concepts.md)。

## 我要发布什么？

| 项目产物 | 配置示例 | 服务器怎样运行 |
| --- | --- | --- |
| 可执行 JAR | [Java](docs/guide/java.md) | systemd 调用 Java |
| Linux 二进制文件 | [Go](docs/guide/golang.md) | systemd 直接启动程序 |
| 带入口和依赖的目录 | [Node.js 服务](docs/guide/nodejs.md) | systemd 调用 Node.js |
| HTML、CSS 和 JavaScript 文件 | [静态网站](docs/guide/static.md) | 由已有的 Web 服务器提供访问 |
| Docker 镜像 | [Docker Compose](docs/guide/docker.md) | Docker 按 Compose 文件启动容器 |
| 同时发布多种产物 | [混合发布](docs/guide/mixed.md) | 所选组件在每台目标主机上按同一顺序更新 |

systemd 是 Linux 管理后台服务的工具。只有发布容器时才需要 Docker。自定义 Linux 程序的配置见[组件字段参考](docs/components.md)。

## 对照已有业务项目配置

下列案例都以已有业务代码为起点，包含项目结构、完整配置、需要替换的值、发布步骤和验收方法。

| 场景 | 跟着做 |
| --- | --- |
| 一个 JAR 连接测试数据库 | [Spring Boot 接口](docs/examples/spring-boot.md)，配置 Java 版本和数据库变量 |
| 网站和后端用同一个访问入口 | [Vue、Java 和 Nginx](docs/examples/vue-java.md)，分别验证首页、前端路由和代理接口 |
| 同一套服务发到两台主机 | [Java、Go、Node.js 和 Docker](docs/examples/multi-service.md)，安排启动顺序、区分主机变量、处理部分失败 |

## 从配置到发布

1. [添加主机](docs/guide/hosts.md)，核对服务器身份和登录权限。
2. [新建或导入项目](docs/guide/projects.md)，在本机保存目标主机和[环境变量](docs/guide/environment.md)。
3. [预检并发布](docs/guide/release.md)，先在一台测试机上核对结果，再决定是否批量更新。
4. 遇到异常先看[故障排查](docs/guide/troubleshooting.md)。需要恢复旧版本时，查看[核实、回滚和清理](docs/guide/rollback.md)。

项目根目录的 `devingpanel.yaml` 记录构建和部署方式。把项目复制到另一台电脑时，主机绑定、变量值和发布历史不会随这个文件迁移。

## 从源码启动桌面端

开发面板需要 Go 1.27.3 或更新版本。在仓库根目录运行以下命令启动开发客户端。发布业务项目所需的构建工具见上表中的各类示例。

```sh
go tool mygo dev
```

修改代码后运行 `go test ./...` 和 `go vet ./...`。需要测试 SSH 发布、组件恢复或清理时，按[隔离环境验收步骤](docs/testing/components.md)操作。

开发资料包括[产品需求](docs/requirements.md)、[技术架构](docs/technical-architecture.md)、[页面设计索引](docs/design/00-overview.md)和[开发任务计划](docs/plans/desktop-development-tasks.md)。
