# 下载并安装 devingPanel

devingPanel 在你的电脑上构建项目，通过 SSH 将文件或镜像发往 Linux 服务器。服务器无需安装面板。

## 选择安装包

打开 [GitHub 最新版本](https://github.com/huagelong/devingPanel/releases/latest)，在页面下方的 **Assets** 找到适合本机的文件。按运行面板的电脑选择安装包。目标服务器的架构在发布时单独检查。

| 本机系统 | 如何选择 |
| --- | --- |
| Windows | 在「设置 → 系统 → 系统信息」查看系统类型。普通 Intel 或 AMD 电脑选 `setup-*-amd64.exe`，ARM 电脑选 `setup-*-arm64.exe`。便携版选对应架构的 `windows-*-portable.zip`，完整解压后运行 |
| macOS | 点「关于本机」。Apple 芯片选 `arm64.dmg`，Intel 处理器选 `amd64.dmg`。打开镜像后把应用拖到「应用程序」 |
| Linux | 运行 `uname -m` 检查架构。Debian 系选 `.deb`，使用 RPM 的系统选 `.rpm`，也可下载对应架构的 `linux-*.tar.gz` 完整解压后运行 |

打开客户端后，先按[本机环境](guide/local-environment.md)检查构建工具。只想试一下发布流程，跟着[第一次发布](guide/quick-start.md)生成一份静态网页即可。

换电脑时，先了解[哪些配置能迁移、哪些需要重新填写](guide/backup.md)。

本手册跟随项目开发进度更新。安装包中的功能和按钮可能因版本而异。遇到差异时请先核对下载页的版本说明。

## 从源码启动桌面端

开发桌面客户端需要 Go 1.27.3 或更新版本。已安装桌面客户端的用户可跳过这一步。

```sh
git clone https://github.com/huagelong/devingPanel.git
cd devingPanel
go tool mygo dev
```
