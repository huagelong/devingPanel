# 准备运行面板的电脑

以下命令都在**打开 devingPanel 的电脑**上执行。用已编译的桌面客户端时，只准备所发项目用到的工具。需要从源码运行面板时，另看[启动方法](../intro.md#从源码启动桌面端)。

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

遇到 `invalid target release: 21` 时，先检查运行 Maven 的 Java 版本。Windows 面板使用 `cmd.exe` 执行构建命令。以下设置只影响本次命令及其子进程。

### 先在本机命令提示符验证

打开 Windows 的「命令提示符」（cmd），进入组件的工作目录。把路径换成本机 JDK 的安装目录，里面应有 `bin\java.exe` 和 `bin\javac.exe`。`JAVA_HOME` 末尾不要加 `\bin`。

```bat
set "JAVA_HOME=C:\Program Files\Java\jdk-21.0.10" && mvn -v
```

查看输出中的 `Java version` 和 Java 安装路径。确认是 Java 21 再继续。上面的 `set` 写法用于 cmd，在 PowerShell 中请先输入 `cmd` 进入命令提示符。

### 选一种方式保存到项目

**使用面板时**，打开「项目 → 构建配置」，展开 Java 组件。把下面一行填到「本机构建命令」，点「保存」。

```bat
set "JAVA_HOME=C:\Program Files\Java\jdk-21.0.10" && mvn -v && mvn -B clean package
```

**使用编辑器时**，在 `devingpanel.yaml` 找到该组件的 `command`，保留原缩进，用下面一行替换。若面板已有未保存修改，先处理草稿，改完文件再重新读取。

```yaml
command: 'set "JAVA_HOME=C:\Program Files\Java\jdk-21.0.10" && mvn -v && mvn -B clean package'
```

两种写法都要换成自己的 JDK 路径。把最后的 `mvn -B clean package` 换成原项目的完整打包命令，保留 `-pl`、`-am` 等参数。多个 JAR 共用一次构建时，让对应组件的工作目录和命令保持一致。

### 回到面板验证

点「测试构建」，核对目录和命令后点「运行命令」。成功提示只显示组件名和打包大小。打开本机产物目录，核对本次生成的 JAR 文件名和修改时间。失败提示可能只显示末尾一行，在相同目录的 cmd 中运行完整命令可查看详细输出。

`runtime` 控制服务器启动程序时用的 Java。改本机 JDK 不会改变它，仍要在[目标机确认运行环境](server-setup.md)。

## 怎样确认面板能找到产物

假设项目根目录是 `shop`，`workdir` 填 `backend`，`output` 填 `target/shop.jar`。测试构建后，本机应能找到 `shop/backend/target/shop.jar`。若文件名含版本号，填写构建出来的完整名称。首次测试前先阅读命令，确认它不会误删本机数据或操作生产环境。
