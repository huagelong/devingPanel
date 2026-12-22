# 发布 Go 程序

在[本机](local-environment.md)运行 `go version`，确认版本满足项目 `go.mod` 的要求。目标机直接运行编译好的 Linux 程序，无需安装 Go。以下项目的 `go.mod` 在根目录，入口在 `cmd/worker`。示例适合一直运行的后台任务，运行一次就退出的命令无法通过常驻服务检查。

## devingpanel.yaml

```yaml
version: 1
name: shop-worker
tag: "{timestamp}"
components:
  - name: worker
    kind: go
    workdir: .
    command: go build -o dist/worker ./cmd/worker
    output: dist/worker
    directory: /opt/apps/shop/worker
    unit: shop-worker
    user: shop
```

## 怎么改成自己的项目

| 入口文件 | `command` | `output` |
| --- | --- | --- |
| `cmd/worker/main.go` | `go build -o dist/worker ./cmd/worker` | `dist/worker` |
| 项目根目录的 `main.go` | `go build -o dist/worker .` | `dist/worker` |

命令末尾的路径告诉 Go 去哪里找源码。`-o` 后面是输出文件，必须与 `output` 一致。部署后面板会把程序命名为 `app`。

## 发布与验证

1. 按[主机准备](hosts.md)检查普通账号 `shop` 和部署目录。SSH 登录用 root，程序用 `shop` 运行。
2. 在「构建配置」点「测试构建」。面板为 Go 命令设置 `GOOS=linux` 和目标 `GOARCH`，检查文件格式和 CPU 架构。测试通过后，还要在目标机确认程序能持续运行。手动在 Windows 上运行普通的 `go build` 可能生成 Windows 程序。
3. [发布](release.md)前核对目标架构。依赖 C 库的程序还需要兼容的交叉编译工具和目标机动态库。默认测试构建检查 linux/amd64，ARM 服务器需要另行验证。
4. 发布后在「系统服务」确认 `shop-worker.service` 正在运行。程序在服务器上的路径是 `/opt/apps/shop/worker/current/app/app`。

示例没有监听端口。面板会检查服务和主进程工作目录。后台任务还要检查日志或任务执行记录。对于提供 HTTP 接口的 Go 程序，可以添加 `health: http://127.0.0.1:9000/health`，前提是应用确实提供这个地址。
