# 准备运行面板的电脑

以下命令都在**打开 devingPanel 的电脑**上执行。用已编译的桌面客户端时，只准备所发项目用到的工具。需要从源码运行面板时，另看[启动方法](../../README.md#从源码启动桌面端)。

## 先检查项目用到的工具

在项目的工作目录里打开终端。Windows 可以用 PowerShell。仅运行与你的项目有关的命令。

| 我要发布 | 运行什么 | 应看到什么 |
| --- | --- | --- |
| Maven 构建的 JAR | `mvn -v`、`javac -version` | Maven 输出中的 Java 版本、安装路径和编译器符合项目要求 |
| Go 程序 | `go version` | 版本满足项目 `go.mod` 的要求 |
| Vue 网站或 Node.js 服务 | `node -v`、`npm -v` | 版本符合项目要求。使用 pnpm 时检查 `pnpm -v` |
| Docker 镜像 | `docker version`、`docker buildx ls`、`docker compose version` | 能看到客户端和服务端版本，构建器支持目标平台，Compose 命令可用 |

如果 Windows 提示命令不存在，先在 PowerShell 用 `Get-Command mvn` 等命令检查工具路径。把命令名换成缺少的工具。安装或调整 PATH 后，完全退出面板再打开。面板启动后不会自动取得另一个终端里临时设置的环境变量。

## Windows 上只让一个项目用 JDK 21

如果命令行能打包，面板却报 `invalid target release: 21`，先核对面板运行 Maven 时用的 Java。Windows 面板用 `cmd.exe` 执行构建命令，下面的配置只作用于这次命令及其子进程。

1. 找到已安装 JDK 的根目录，确认里面有 `bin\java.exe` 和 `bin\javac.exe`。将下方路径改成自己的。不要在 `JAVA_HOME` 末尾加 `\bin`。
2. 在项目「构建配置」中只修改需要 JDK 21 的 Java 组件。下面展示 YAML 中的一行。在面板输入框里只填引号内的命令，保留双引号。

```yaml
command: 'set "JAVA_HOME=C:\Program Files\Java\jdk-21.0.10" && mvn -v && mvn -B clean package'
```

3. 项目原来有 `-pl`、`-am` 或其他 Maven 参数时，保留原来的打包命令，只在前面加设置和版本检查。多个组件共用一次构建时，保持工作目录和命令完全相同。
4. 点「测试构建」。检查 Maven 输出中的 Java 版本及实际生成的 JAR。如果日志只保留了末尾几行，可在本机 **命令提示符（cmd）** 中进入相同目录，单独运行下面这行核对版本。

```bat
set "JAVA_HOME=C:\Program Files\Java\jdk-21.0.10" && mvn -v
```

服务器上用哪个 Java 由 `runtime` 决定。换了本机 JDK 后，仍需在[目标机确认运行环境](server-setup.md)。

## 怎样确认面板能找到产物

假设项目根目录是 `shop`，`workdir` 填 `backend`，`output` 填 `target/shop.jar`。测试构建后，本机应能找到 `shop/backend/target/shop.jar`。若文件名含版本号，填写构建出来的完整名称。首次测试前先阅读命令，确认它不会误删本机数据或操作生产环境。
