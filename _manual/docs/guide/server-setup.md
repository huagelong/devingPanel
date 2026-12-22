# 准备 Linux 服务器

以下命令在**每一台目标服务器**上执行。先在「主机」完成[连接测试和指纹核对](hosts.md#添加并验证)，点「连接」打开远端终端。示例假设你在 Debian 13 测试机上，安装软件和创建账号的步骤由管理员执行。已有环境先检查，缺什么再装什么。

## 1. 确认主机、架构和工具

```sh
hostname
id -un
cat /etc/os-release
uname -m
command -v bash tar sha256sum realpath readlink
tar --version
df -h /opt
```

确认连接到预期服务器，输出包含各工具路径和 GNU tar 版本。`x86_64` 对应 `linux/amd64`，`aarch64` 对应 `linux/arm64`。两种架构分开发布。还须允许 SFTP 传文件。单纯 SSH 登录成功不能证明 SFTP 可用。

| 只需要发布 | 接下来做什么 |
| --- | --- |
| 网站文件 | 检查第 2 步的目录权限，再按[静态网站](static.md)配置站点 |
| JAR、Go、Node.js 或自定义常驻服务 | 完成第 2、3、5 步 |
| Docker 镜像 | 完成第 4、5 步 |
| 混合项目 | 按实际组件合并以上要求 |

## 2. 准备账号和部署目录

**只发静态网站**时，用 SSH 登录账号检查部署目录是否可写。目录还没创建时，检查最近一级已存在的父目录。需要浏览器访问时，确保 Web 服务器账号能进入各级目录并读取网站文件。可以跳过下面创建服务账号的步骤。

**发布常驻服务**时，面板通过 root 登录，安装由 Linux 的 systemd 管理的后台服务。程序启动后使用已存在的普通账号。若服务器禁止 root 登录，请先和管理员确认部署方式，避免为测试修改 SSH 登录策略。

以服务账号 `shop` 和新目录 `/opt/apps/shop` 为例。先检查现有账号和路径。

```sh
id shop
ls -ld /opt /opt/apps /opt/apps/shop
test -d /run/systemd/system && echo "systemd available"
command -v systemctl
```

若没有 `shop` 账号，可由管理员执行下面的命令创建无登录用途的系统账号。已有同名账号时先确认用途。

```sh
adduser --system --group --no-create-home shop
id shop
```

若 `/opt/apps/shop` 尚不存在，确认路径未被其他业务占用后，以 root 创建父目录。面板会为各组件建立自己的子目录。

```sh
mkdir -p -m 0755 /opt/apps/shop
ls -ld /opt /opt/apps /opt/apps/shop
```

服务部署目录、已有上级目录和 `releases` 的所有者必须是 root，组和其他用户不能写入。常见权限是 `drwxr-xr-x root root`。运行账号需要能进入这些目录。不要把整个部署目录交给 `shop` 写入。应用要写日志、上传文件或数据库时，单独准备版本目录以外的可写路径。

## 3. 只安装应用需要的运行环境

先执行对应的版本检查。若缺少软件，在 Debian 13 上用 `apt-get update` 更新软件索引，再按需执行下表中的安装命令。确认软件包版本和将修改的内容后再继续。

| 用途 | 缺少时安装 | 安装后检查 |
| --- | --- | --- |
| Java 21 服务 | `apt-get install openjdk-21-jre-headless` | `java -version`、`command -v java` |
| Node.js 服务 | `apt-get install nodejs` | `node -v`、`command -v node` |
| HTTP 或 HTTPS 检查 | `apt-get install curl` | `curl --version` |
| TCP 端口检查 | `apt-get install bash coreutils` | `command -v bash timeout` |

将 `command -v` 查出的可执行文件绝对路径填入 `runtime`。确认普通账号也能运行它，例如 `runuser -u shop -- /usr/bin/java -version`。Go 程序通常无需在服务器安装 Go，仍要满足程序所需的动态库。只发布编译好的网站无需安装 Node.js。

可在 Debian 13 软件包页面核对 [Java 21](https://packages.debian.org/trixie/openjdk-21-jre-headless) 和 [Node.js](https://packages.debian.org/trixie/nodejs) 的版本和架构。若与项目要求不符，先选择兼容的运行时。其他 Linux 发行版请使用其对应的软件包和包管理器。

## 4. 需要容器时再检查 Docker

```sh
docker version
docker compose version
docker ps
```

应能看到 Docker 客户端和服务端信息、Compose 版本和容器列表，空列表也可以。权限不足时先核对 SSH 账号。已安装但服务未启动时，让管理员检查服务状态。

全新 Debian 13 服务器还没有 Docker 时，可使用主机详情里的「检查并安装 Docker」。需要已信任的 root 连接和至少 2 GiB 可用空间。确认安装源和影响后再继续。安装会添加软件源和签名密钥、启动服务，可能改变网络和防火墙规则。安装完成后重新测试连接，并重复上面的检查。

## 5. 核对端口

```sh
ss -lnt
```

查看本地监听地址和端口。首次部署时，计划使用的端口如果已被其他服务占用，先查明用途。升级已有服务时，原版本可能正监听该端口。换端口要同步修改应用配置、健康检查和反向代理。

发布后从这台主机请求项目真实提供的接口，例如 `curl -fsS http://127.0.0.1:8080/health`。如果项目没有这个接口，按[故障排查](troubleshooting.md)选择其他检查方式。
