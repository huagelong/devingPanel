# devingPanel

devingPanel 是一个桌面发布工具。你在自己的电脑上构建项目，通过 SSH 把构建好的文件或镜像发到 Linux 服务器。服务器不用安装面板客户端。

支持 Java JAR、Go 二进制程序、Node.js 服务、静态网站和 Docker Compose。一个项目可以混合发布多种组件，按配置顺序更新同一批主机。

[官网](https://devingpanel.devinghub.com/) · [下载最新版](https://github.com/huagelong/devingPanel/releases/latest) · [使用手册](https://devingpanel.devinghub.com/docs/intro/)

## 第一次发布

跟着[快速入门](https://devingpanel.devinghub.com/docs/guide/quick-start/)用本机 Node.js 生成一个测试页面，上传到 Linux 测试机后读取文件内容。这个练习无需域名、Docker 或 Web 服务器。

已有项目可以参考 [YAML 字段说明](https://devingpanel.devinghub.com/docs/components/)和[多服务部署案例](https://devingpanel.devinghub.com/docs/examples/multi-service/)。发布失败时，先看[故障排查](https://devingpanel.devinghub.com/docs/guide/troubleshooting/)。

## 连接本机 AI 工具

在「设置 → MCP」启用连接，复制 Codex 或 Claude Code 配置，按项目和已绑定主机分别授权。建议先只开放查询。允许发布、回滚或服务控制后，面板会直接执行已授权的操作。构建命令会运行项目脚本，请只授权可信项目。详见[连接与授权步骤](https://devingpanel.devinghub.com/docs/guide/mcp/)。

## 从源码启动桌面端

开发桌面客户端需要 Go 1.27.3 或更新版本。在仓库根目录运行以下命令。

```sh
go tool mygo dev
```

修改代码后运行 `go test ./...` 和 `go vet ./...`。需要测试 SSH 发布、组件恢复或清理时，按[隔离环境验收步骤](docs/testing/components.md)操作。

开发资料包括[产品需求](docs/requirements.md)、[技术架构](docs/technical-architecture.md)、[页面设计索引](docs/design/00-overview.md)和[开发任务计划](docs/plans/desktop-development-tasks.md)。

## 许可证

本项目采用 [Apache License 2.0](LICENSE)。

Copyright (c) 2026, kaihui.wang
