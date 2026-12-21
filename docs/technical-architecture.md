# 技术架构

## 技术选型与边界

正式桌面客户端采用 Go 和 [MyGo](https://github.com/egoist/mygo) 的原生 UI 模式。界面、发布流程和本地数据都在客户端进程内。客户端在本机构建，通过 SSH 发布，VPS 无需安装面板代理。只有容器组件依赖 Docker。

项目配置文件 `devingpanel.yaml` 统一使用 `version: 1`。[多组件项目](components.md) 用 `builds` 定义镜像构建，用 `components` 定义应用组件。两者至少配置一项。混合发布时，`docker_index` 指定 Compose 的执行位置。发布前冻结选择，分平台构建产物。各主机先接收归档，再按顺序切换版本。应用通过 SFTP 传输，校验后切换软链接，常驻进程交给 systemd。SQLite 的 release_components 表按任务记录主机指纹、组件版本、摘要和执行状态。中断核实、手动回滚和版本清理使用同一份记录。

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
| 文件传输 | `github.com/pkg/sftp` | 镜像归档、Compose 文件及 `.env` 上传；连接复用已确认指纹的 SSH 会话 |
| SOCKS5 代理 | `golang.org/x/net/proxy` | 主机选择 SOCKS5 连接方式时使用；HTTP CONNECT 代理可用 Go 标准库实现 |
| SSH 终端 | `github.com/egoist/mygo/plugins/terminal` | 实现主机“连接”入口时渲染终端，接入 SSH PTY 的输入、输出及窗口尺寸变化 |
| 项目配置 | `gopkg.in/yaml.v3` | 读取和写回 `devingpanel.yaml`；项目代码目录可以不是 Git 仓库 |
| 可选 Git 提交标识 | `github.com/go-git/go-git/v5` | 仅当 Tag 规则包含 `{git-sha}` 时，读取项目所属仓库的 `HEAD`；不调用或要求本机 Git CLI |
| S3 配置备份 | `github.com/aws/aws-sdk-go-v2/config`、`github.com/aws/aws-sdk-go-v2/credentials`、`github.com/aws/aws-sdk-go-v2/service/s3` | 上传、列出和下载加密备份 |

Go 标准库负责本地进程调用、JSON、文件操作、日志、并发及 AES-GCM 加密；备份和锁屏的 PBKDF2 可复用 `golang.org/x/crypto/pbkdf2`。本地 Docker/Buildx/Compose 通过 `os/exec` 调用已安装的 CLI，远端 Docker/Compose 通过 SSH 调用；这些 CLI 是运行环境前提，不是 Go 依赖。镜像构建、导出、上传、加载及回滚不需要额外引入 Docker SDK 或 VPS agent。

`{timestamp}` 是默认 Tag 规则。选择 `{git-sha}` 时，桌面端在项目目录及其父目录查找所属仓库，读取当前 `HEAD` 的完整提交哈希，支持普通仓库和 Git worktree。非 Git 目录或尚无提交时提示提交项目或改用 `{timestamp}`。确认页提示未提交改动不会改变哈希。开始发布前再次读取 `HEAD`，提交变化时要求重新预检。

MyGo `Secrets` 用于 SSH、代理、Registry、S3 凭据和敏感环境变量。它的单项上限为 2560 字节；超过上限的敏感材料不能截断或明文落盘，应加密保存为本地文件，只把随机生成的加密密钥存入 `Secrets`，SQLite 仅记录不含秘密的引用。系统凭据存储不可用时阻止保存敏感数据，不回退到明文。首次 SSH 连接须显示 SHA256 主机指纹供独立核对；指纹变化时阻断连接，不能自动信任。

## 代码职责与发布链路

正式客户端按职责分为原生 UI、主机/项目/发布等应用逻辑，以及 SQLite、凭据、SSH/SFTP、本地 Docker CLI 和项目文件的访问代码。UI 不直接执行远端命令；发布任务负责协调预检、构建、传输、启动、健康核对和状态持久化。不需要为每个页面复制一套 SSH 或 Docker 实现。

发布前重新读取并校验项目目录中的 `devingpanel.yaml`，冻结本次配置。先核对本地构建能力、目标主机架构、SSH 信任与凭据、Compose 合并结果和远端 Docker；然后在本机构建对应架构镜像。默认通过 `docker save`、SFTP、远端 `docker load` 分发，或在用户启用 Registry 模式后推送并由目标主机拉取。最后上传 Compose 与权限为 600 的 `.env`，远端执行 Compose 并核对容器健康。多主机共享构建产物，逐主机记录结果；断线、超时或结果不明时持久化为“待核实”，重新连接核对前不自动重试。回滚使用留存的本机归档和远端版本材料，不重新构建。

容器列表、日志、资源监控、Docker 安装引导和精确清理复用上述 SSH/CLI 能力。主机“连接”入口复用 SSH 认证和指纹验证，取得远端 PTY 后连接 MyGo terminal 的 `Conn`，并同步终端尺寸；终端插件包含随应用打包的原生模块。多级跳板连接依次经已信任的 SSH 主机建立到目标的连接，每一跳独立核对指纹；HTTP CONNECT 和 SOCKS5 代理只改变底层连接路径，不跳过目标主机指纹核对。P2 告警可复用 MyGo 系统通知。

## 数据加载与刷新

桌面客户端展示的持久化数据统一从本地 SQLite 加载。页面打开时读取，后台采集先写入 SQLite，此后每 1 分钟重新读取并刷新显示；页面不直接轮询 SSH、Docker 等外部数据源。由当前客户端发起的保存、发布和容器操作，在状态写入 SQLite 后应立即刷新相关视图和进度，不能让用户等待下一次分钟刷新。分钟刷新也不能覆盖未提交的表单输入。

主机数据的后台采集写入周期由“设置 → 本地环境”配置，默认 60 秒，可选 10 / 30 / 60 / 300 秒或自定义 10–3600 秒整数，仅在客户端运行期间执行。采集写入周期与上面的 SQLite 重读周期分别控制；调整采集周期不延迟用户主动操作后的即时刷新。

主机资源采集复用已信任的 SSH 连接。CPU 使用率取两次 `/proc/stat` 的差值，内存根据 `MemAvailable` 计算，磁盘读取根文件系统，网络速率汇总除回环设备外的接口，并按远端实际采样时差计算。SQLite 按主机保存最近一次有效读数和采集时间，读取时匹配当时的主机配置。采集失败时保留最近一次有效样本。

MyGo SQLite 和 terminal 插件包含随应用打包的原生模块；跨 Windows、macOS、Linux 目标的模块获取、签名、离线启动，以及 SQLite 的事务和迁移需要在选型验证时实际检查。
