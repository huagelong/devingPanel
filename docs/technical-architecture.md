# 技术架构

## 技术选型与边界

正式桌面客户端采用 Go 和 [MyGo](https://github.com/egoist/mygo) 的原生 UI 模式。界面、发布流程和本地数据都在客户端进程内。客户端在本机构建，通过 SSH 发布，VPS 无需安装面板代理。只有容器组件依赖 Docker。

## 本机 MCP 服务

面板在用户启用后使用 Go MCP SDK 提供 Streamable HTTP 服务，只监听 `127.0.0.1:19746/mcp`。客户端必须发送 Bearer 令牌。面板校验 Host 并拒绝带 Origin 的请求。桌面进程退出时停止监听。令牌保存在系统凭据管理器，SQLite 只保存凭据引用、授权范围、配置摘要和写操作记录。`devingpanel.yaml` 中不保存 MCP 设置。

每个项目与主机组合单独授权。读取和执行前，面板重新检查绑定、主机和跳板身份、项目目录、YAML、Compose、Dockerfile、生效变量和适用的镜像仓库设置。暂时读不到配置时，面板拒绝本次访问，恢复后可重试。确认配置摘要变化后，必须重新授权，即使改回原文件也一样。构建命令可能调用项目脚本和依赖，请只授权可信项目。

`check_config` 在本机检查授权、发布标签和应用组件的环境变量映射。标签无效或无法读取所需的 Git 提交时，返回 `valid: false` 和 `problem: tag`。组件缺少所需变量时，返回 `valid: false` 和 `problem: environment`。检查通过后，发布仍须执行远端预检。

一个写请求对应一台主机。面板按请求号去重，创建发布或回滚任务时，在同一事务中把任务编号写入请求记录。若结果为 `unknown`，在面板核实后，用原请求号调用 `request_status` 或重试原请求就能查到最新结果，面板不会重复执行。

发布和回滚共用桌面端的任务互斥、SSH 校验和历史记录。发布包含所有组件，遇到需要复用本机镜像的标签会停止。Compose 回滚沿用桌面端的版本筛选规则，仅保留回滚材料还不够。混合发布部分失败时，只有 Compose 自身通过健康检查才可回滚到该版本。服务控制还要核对项目历史、当前版本文件摘要和 systemd 单元。客户端只能查询筛选后的字段，无法传入任意命令或修改授权。备份恢复在同一个数据库事务中清除连接引用、权限和请求记录。

## 从项目配置到服务器

以同时发布 Java 接口、容器组和静态网站为例。项目把接口排在第一个位置，设置 `docker_index: 1`，两台同架构主机的并行度为 1。

```text
开发电脑   读取项目文件和主机绑定 → 预检 A、B → 用户确认 → 本机构建
                ↓ SSH 传输
主机 A     接口 → 容器组 → 网站       每项检查通过后再切换下一项
                ↓ A 全部通过后自动继续
主机 B     接口 → 容器组 → 网站
```

若 B 的网站检查明确失败，A 仍使用新版。开启自动恢复时，客户端在 B 上按网站、容器组、接口的逆序，尝试恢复已经切换且有可用旧版本的组件。连接中断导致结果不明时，先核实 B 的实际版本。

项目根目录的 `devingpanel.yaml` 描述构建和发布方法。`version: 1` 指定配置格式，`tag` 指定每次发布的标签规则。`components` 定义应用，`builds` 定义镜像，至少填写其中一组。混合项目用 `docker_index` 指定先执行几个应用组件，再部署整组 Compose。见[字段参考](https://devingpanel.devinghub.com/docs/components/)和[混合发布示例](https://devingpanel.devinghub.com/docs/guide/mixed/)。

| 阶段 | 应用和静态网站 | Docker Compose |
| --- | --- | --- |
| 本机 | 执行已确认的命令，按平台打包文件或目录 | 按目标架构构建镜像 |
| 传输 | 通过 SSH 的文件传输协议 SFTP 上传归档 | 默认用 `docker save` 导出，经 SFTP 上传，再用 `docker load` 加载。单独发布容器时可选镜像仓库 |
| 远端 | 校验版本文件后切换 `current` 链接。常驻服务交给 systemd 启动，静态文件由已有 Web 服务器读取 | 核对镜像引用，按指定顺序合并 Compose 文件并启动容器，禁止在服务器上构建 |
| 检查 | 核对版本、服务和进程，执行配置的可用性检查 | 核对实际容器、镜像和健康状态 |

## 本地开发与打包

桌面骨架固定使用 MyGo `v1.0.0-beta.6` 和 Go 1.27.3 或更新版本。Windows 开发时从仓库根目录启动：

```sh
go tool mygo dev
```

Windows 可用 `go tool mygo build -platform windows/amd64 -skip-installer` 生成图形版。运行 `build/windows-amd64/devingPanel.exe` 时保留旁边的 SQLite 运行库。直接双击普通 `go build` 生成的 Windows 调试程序会同时打开控制台。图形版执行 Docker 检测时在后台启动命令。

MyGo 原生 UI 使用 Go。客户端申请单实例锁后打开窗口和数据库。重复启动会恢复并聚焦已有窗口，第二个进程随即退出。关闭客户端后可以重新启动。下表包含后续按功能接入的依赖。

## 依赖与功能

| 功能 | Go 包或外部程序 | 使用范围 |
| --- | --- | --- |
| 原生 UI、文件/目录对话框、系统通知、系统凭据 | `github.com/egoist/mygo`、`github.com/egoist/mygo/ui` | 客户端基础能力；优先使用 MyGo 自带 API |
| 本地数据 | `github.com/egoist/mygo/plugins/sqlite` | 主机、项目索引、设置、发布任务/历史与待核实状态；原生 Go 代码直接打开数据库 |
| SSH | `golang.org/x/crypto/ssh` | 密码/私钥认证、主机指纹核对、远端命令和输出流 |
| 文件传输 | `github.com/pkg/sftp` | 复用已验证主机指纹的 SSH 会话，上传应用归档、镜像包、Compose 文件和运行配置 |
| SOCKS5 代理 | `golang.org/x/net/proxy` | 主机选择 SOCKS5 连接方式时使用；HTTP CONNECT 代理可用 Go 标准库实现 |
| SSH 终端 | `github.com/egoist/mygo/plugins/terminal` | 实现主机“连接”入口时渲染终端，接入 SSH PTY 的输入、输出及窗口尺寸变化 |
| 项目配置 | `gopkg.in/yaml.v3` | 读取和写回 `devingpanel.yaml`；项目代码目录可以不是 Git 仓库 |
| 可选 Git 提交标识 | `github.com/go-git/go-git/v5` | 仅当 Tag 规则包含 `{git-sha}` 时，读取项目所属仓库的 `HEAD`；不调用或要求本机 Git CLI |
| S3 配置备份 | `github.com/aws/aws-sdk-go-v2/config`、`github.com/aws/aws-sdk-go-v2/credentials`、`github.com/aws/aws-sdk-go-v2/service/s3` | 上传、列出和下载加密备份 |

### 本机工具和服务器工具

- Go 标准库负责进程调用、JSON、文件操作、日志、并发和 AES-GCM 加密。配置备份和锁屏使用 `golang.org/x/crypto/pbkdf2`。
- 构建应用时，Windows 用 `cmd.exe`，其他系统用 `/bin/sh`。命令在 `workdir` 中执行，继承面板进程的环境。服务器服务所需变量另行写入版本目录。排查 JDK 或 PATH 差异时，先看[本机工具检查](https://devingpanel.devinghub.com/docs/guide/local-environment/)。
- 构建镜像时，客户端用 `os/exec` 调用本机 Docker、Buildx 和 Compose 命令行工具。远端通过 SSH 执行 Docker 和 Compose 命令。发布和回滚无需额外的 Docker SDK 或面板代理。

### 发布标签

`{timestamp}` 是默认 Tag 规则。选择 `{git-sha}` 时，桌面端在项目目录及其父目录查找所属仓库，读取当前 `HEAD` 的完整提交哈希，支持普通仓库和 Git worktree。非 Git 目录或尚无提交时提示提交项目或改用 `{timestamp}`。确认页提示未提交改动不会改变哈希。开始发布前再次读取 `HEAD`，提交变化时要求重新预检。

### 凭据存储

MyGo `Secrets` 保存 SSH、代理、镜像仓库、S3 凭据和敏感环境变量。系统凭据存储不可用时阻止保存，禁止写入明文。

- 单项上限为 2560 字节。超出上限的敏感材料应加密保存为本地文件，只把随机密钥存入 `Secrets`，SQLite 保存引用。
- 首次连接时显示 SSH 主机的 SHA256 指纹，供用户通过独立渠道核对。指纹改变时阻断连接，禁止自动信任。

## 代码职责与发布链路

桌面界面收集选择并显示进度。发布任务负责协调本地命令、SSH 连接和数据库读写。项目文件的读取与校验在 `internal/projectconfig`，发布页面和任务调度在 `internal/desktop`，本机记录在 `internal/localstate`。

1. **确定范围。** 重新读取项目文件、本机绑定和各主机的有效变量。按所选组件预检，开始时再核对并固定配置。仅选应用时跳过 Docker 检查。
2. **构建与传输。** 相同平台的目标可共用构建结果。混合发布通过 SSH 直传。使用镜像仓库时，由本机推送镜像，目标机拉取。服务的 `env` 与 Compose 的 `.env` 分别放在对应版本目录中，权限为 `0600`。
3. **按批次更新。** 并行度决定同一组可同时更新几台主机。每台主机内部仍按确认的顺序切换和检查。客户端把主机指纹、组件版本、摘要和执行状态写入 SQLite 的 `release_components` 表，为中断核实、回滚和清理提供依据。
4. **处理中断。** 结果不明时保存为「待核实」，暂停自动推进。重连后，应用比对版本链接、目录摘要和服务状态，容器比对 Docker 实例、镜像和 Compose 状态。无法确认时保留原状态。
5. **回滚。** 使用已保留的版本材料，无需重新构建。应用按组件恢复，Compose 按容器组恢复。详情见[恢复与清理](https://devingpanel.devinghub.com/docs/guide/rollback/)。

### 主机连接与运维

- 容器列表、日志、资源监控、Docker 安装引导和清理都通过 SSH 执行远端命令。
- 点「连接」时，客户端验证 SSH 身份和主机指纹。取得远端伪终端（PTY）后，将连接交给 MyGo terminal 的 `Conn`，随窗口变化同步终端尺寸。终端插件的原生模块随应用打包。
- 使用多级跳板时，每一跳都要独立核对指纹。HTTP CONNECT 和 SOCKS5 代理只改变连接路径，仍须验证目标主机。
- P2 规划的告警可复用 MyGo 系统通知。

## 数据加载与刷新

| 数据或操作 | 何时刷新 |
| --- | --- |
| 主机、项目和历史记录等持久化数据 | 打开页面时读取本机 SQLite。后台每分钟重读，保留未提交的表单输入 |
| 用户主动保存、发布或操作容器 | 状态变化后立即更新相关视图和进度 |
| 系统服务与实时日志 | 按需通过 SSH 读取。打开系统服务日志并勾选自动跟随后，每次读取结束 3 秒后再刷新。离开服务页时停止 |
| 主机资源采集 | 客户端运行时按设置的间隔采集，写入 SQLite |

「设置 → 本地环境」控制采集间隔，默认 60 秒。可选 10、30、60、300 秒，或输入 10 到 3600 之间的整数秒数。改变采集间隔不会改变页面每分钟重读的频率，手动操作仍即时刷新。

主机资源采集复用已信任的 SSH 连接。CPU 使用率取两次 `/proc/stat` 的差值，内存根据 `MemAvailable` 计算，磁盘读取根文件系统，网络速率汇总除回环设备外的接口，并按远端实际采样时差计算。SQLite 按主机保存最近一次有效读数和采集时间，读取时匹配当时的主机配置。采集失败时保留最近一次有效样本。

MyGo SQLite 和 terminal 插件包含随应用打包的原生模块；跨 Windows、macOS、Linux 目标的模块获取、签名、离线启动，以及 SQLite 的事务和迁移需要在选型验证时实际检查。
