# 多组件发布验收

本文用于开发和回归测试。只想配置项目时，请看[组件字段参考](https://devingpanel.devinghub.com/docs/components/)或[混合发布](https://devingpanel.devinghub.com/docs/guide/mixed/)。

## 本机测试

先确认终端能运行 Go、Node.js、JDK 的 `javac` 和 `jar`，并准备好 Bash 和 GNU 文件工具。Windows 使用 Git for Windows 的 Bash，需允许创建符号链接。

在 PowerShell 中运行 `Get-Command go,node,javac,jar` 核对工具路径。如果能找到 `javac` 却找不到 `jar`，请把完整 JDK 的 `bin` 目录放到当前终端的 PATH 开头。已将 `JAVA_HOME` 指向目标 JDK 时，可执行以下命令。它只影响当前终端及其子进程。

```powershell
$env:Path = "$env:JAVA_HOME\bin;$env:Path"
Get-Command javac,jar
```

在仓库根目录运行以下命令。集成测试只使用临时目录和本机回环 SSH。系统服务用例把服务文件写入临时目录，由模拟的 `systemctl` 记录调用。断线恢复用例使用模拟的 Docker 查询结果，清理预览用例只检查临时目录。

```sh
go test -count=1 ./...
go vet ./...
go test -tags integration ./internal/desktop -run 'TestApplicationToolchains|TestStaticSSHDeploymentAndRollback|TestServiceActivationOverSSH|TestInterruptedComposeRecovery|TestInterruptedComponentRollback|TestCleanupRequiresValidActive' -count=1 -timeout 150s
```

## 两台 Linux 主机实测

同一批包含 amd64 和 arm64 时，仅在隔离的验收环境使用 `DEVINGPANEL_BATCH_ACCEPTANCE=1`。下面先验证同架构主机。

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
