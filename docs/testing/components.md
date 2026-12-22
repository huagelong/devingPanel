# 多组件发布验收

本文用于开发和回归测试。只想配置项目时，请看[组件字段参考](https://devingpanel.devinghub.com/docs/components/)或[混合发布](https://devingpanel.devinghub.com/docs/guide/mixed/)。

## 本机测试

先确认终端能运行 Go、Node.js、JDK 的 `javac` 和 `jar`，并准备好 Bash 和 GNU 文件工具。Windows 需要允许创建符号链接。回环 SSH 用例会从 `%ProgramFiles%\Git\usr\bin\bash.exe` 启动 Git for Windows 的 Bash。

在 PowerShell 中运行 `Get-Command go,node,javac,jar` 核对工具路径。如果能找到 `javac` 却找不到 `jar`，请把完整 JDK 的 `bin` 目录放到当前终端的 PATH 开头。已将 `JAVA_HOME` 指向目标 JDK 时，可执行以下命令。它只影响当前终端及其子进程。

```powershell
$env:Path = "$env:JAVA_HOME\bin;$env:Path"
Get-Command javac,jar
```

在仓库根目录运行以下命令。前两条运行常规测试和静态检查，第三条执行 6 组集成测试。集成测试只使用临时目录和本机回环 SSH。系统服务用例把服务文件写入临时目录，由模拟的 `systemctl` 记录调用。断线恢复用例使用模拟的 Docker 查询结果，清理预览用例只检查临时目录。

```sh
go test -count=1 ./...
go vet ./...
go test -tags integration ./internal/desktop -run 'TestApplicationToolchains|TestStaticSSHDeploymentAndRollback|TestServiceActivationOverSSH|TestInterruptedComposeRecovery|TestInterruptedComponentRollback|TestCleanupRequiresValidActive' -count=1 -timeout 150s
```

## MCP 桌面端与回环 SSH

先确认本机 19746 端口空闲，系统凭据管理器可用。测试在独立的桌面进程中创建隐藏窗口、临时数据库和临时凭据。运行时无需修改个人 Codex 或 Claude Code 配置。

```sh
go test -tags "integration mcpdesktop" ./internal/desktop -run TestMCPDesktop -count=1 -timeout 150s
```

- 设置页在 1200 和 390 像素宽度下分别保存查询权限，再离开页面并重新打开。确认前修改项目配置，预期拒绝保存。重新授权后再撤销，确认查询权限已经失效。
- MCP 客户端通过本机 HTTP 连到面板，连续发布两版静态网站和 Node.js 服务。单独回滚网站后，读取当前目录的文件，确认是第一版。服务控制用模拟的 systemd 记录重启，替换单元文件后再次尝试，预期拒绝重启。
- 常规测试 `go test ./internal/desktop ./internal/localstate -run TestMCP -count=1` 覆盖令牌错误、锁屏、越权、请求去重、备份恢复和输出字段限制。还会验证以下情况。
  - 暂时移开配置文件时拒绝访问，原样恢复后可以重试。检测到配置内容变化后，改回原文件仍需重新授权。
  - 发布标签无效、缺少所需的 Git 提交或组件变量时，`check_config` 返回 `valid: false`。
  - 纯 Compose 发布失败后，即使回滚材料还在，也不能回滚到该版本。
  - 发布或回滚中途关闭数据库，重新打开并核实任务后，按原请求号能查到对应的成功或失败结果。

## 两台 Linux 主机实测

以下步骤只用于隔离的测试环境。先用同架构的 A、B 验证日常发布。混合 amd64 和 arm64 的测试需要单独设置 `DEVINGPANEL_BATCH_ACCEPTANCE=1`，不要把它带入普通验收。

### 测试前准备

1. 新建独立测试项目，按 A、B 的顺序绑定主机，并行度设为 1。记录原有服务、容器、镜像、监听端口和版本保留设置。
2. 准备 Java、Go、Node.js 服务、静态网站和带健康检查的 Compose 容器组。服务仅监听回环地址，测试接口返回版本和主机专属变量，首页显示版本。
3. 在两台主机分别记下服务进程号、网站版本和容器状态。每次操作后都要从对应主机访问测试地址，并对照发布历史。不要只看其中一台的结果。

### 用例一　只更新网站，其他进程继续运行

| 步骤 | 操作 | 通过条件 |
| --- | --- | --- |
| 首次发布 | 只选 JAR、Go、Node.js 服务和网站，发布到 A、B | 两台的接口和网站均可访问。预览的 systemd 服务文件与安装文件一致。三个程序以指定普通账号运行，`env` 权限为 `0600` |
| 单独更新 | 分别记录两台机器上三个服务的 `MainPID`，修改首页版本，只发布网站 | 两台首页都显示新版，六个进程号均未改变 |
| 排除 Docker 依赖 | 在未安装 Docker 的隔离主机上重复纯应用和网站发布 | 可以完成预检和发布，服务及网站检查通过 |

### 用例二　混合发布失败时，核对恢复顺序和影响范围

以下各步按顺序执行。新建一组独立的测试组件，保留 v1、v2 的部署文件，关闭自动清理。每次都按 Java → Go → Compose → Node.js → 网站的顺序发布。

| 版本 | 操作 | A 的预期结果 | B 的预期结果 |
| --- | --- | --- | --- |
| v1、v2 | 发布 v1，再升级到 v2。保持默认的失败自动恢复选项 | 五项均为 v2，容器健康 | A 全部通过后才开始，五项均为 v2，容器健康 |
| v3 | 将网站健康检查指向未监听的本地端口。等 A 报错后终止批次 | 检查失败，按网站 → Node.js → Compose → Go → Java 的顺序恢复，五项回到 v2 | 等待期间未启动更新。终止后版本和进程号不变 |
| v4 | 保留错误地址，关闭自动恢复，再次发布。A 报错后终止批次 | 网站检查失败，已切换的组件保留 v4 | 仍为 v2 |

在 v2 成功后、开始 v3 之前，分别进入两台主机的「系统服务」。查看 Node.js 日志，依次停止、启动、重启服务，每次核对状态。停止 Java 后应显示已停止，systemd 的 `Result` 为 `success`。重新启动并确认接口可用。此时再记录 B 的进程号，作为 v3 的比较依据。

### 用例三　只回滚一个组件，拒绝使用已改动的版本

前提是用例二已完成，A 已切换至 v4，B 仍为 v2。

1. 只把 A 的网站回滚到 v2。核对 A 的网站已恢复，其他组件和 B 均保持原版本。
2. 确认 A 的 v1 网站目录未在使用，仅修改这份测试文件。尝试回滚到 v1，面板应拒绝操作。
3. 核对该目录进入清理候选范围后仍被跳过，当前网站仍为 v2。

### 用例四　更新过程中断开连接

使用独立测试版本，只发布 Node.js。在版本已切换、健康检查尚未完成时断开本次 SSH 连接。预期任务显示「待核实」。重连后点「核实远端结果」，对照当前版本、文件摘要、进程和接口。证据不足时应保留「待核实」。

### 用例五　清理时保护其他主机仍在使用的版本

另建独立项目，使用 Go、Compose 和网站。仅在隔离的测试客户端中修改全局保留策略。

1. 在 Compose 中禁用健康检查，尝试混合发布。预期在上传前停止。
2. 恢复健康检查，向 A、B 发布 v1，确认两台均通过。
3. 关闭自动恢复，在 v2 让 A 的网站检查失败，终止后续批次。确认 B 仍为 v1。
4. 将保留数改为 1，预览清理范围。应只列出 A 的 Go 和 Compose v1。若出现其他项目或主机，停止操作并排查。
5. 确认清理后，核对 A 的 v2 服务、B 的 v1 服务和两台共用的本机 v1 镜像包仍可用。

### 测试结束

恢复原有保留策略和自动清理设置。仅移除本次创建的服务、容器、镜像和版本目录，按测试前的清单复查两台机器。
