# 发布可执行 JAR

适用于能通过 `java -jar` 启动的应用。下面以 Maven 构建的 Spring Boot 服务为例，项目根目录包含 `pom.xml`，构建结果为 `target/shop.jar`。

## 发布前检查

- 在运行面板的电脑上执行 `mvn -v`，核对 Maven 实际使用的 JDK。项目要求 Java 21 时，参照[Windows 多 JDK 设置](local-environment.md#windows-上只让一个项目用-jdk-21)为当前构建命令指定版本。
- 在目标机执行 `command -v java`、`java -version` 和 `id shop`。把配置中的 Java 路径和普通账号改成实际值。安装服务的 SSH 账号和目录权限见[主机准备](hosts.md)。
- 确认应用读取 `SERVER_PORT` 并能监听 8080。端口被占用时同步调整变量和健康检查。

## 项目根目录的 devingpanel.yaml

复制前先看三个容易填错的位置。

| 字段 | 示例对应的位置 | 什么时候要改 |
| --- | --- | --- |
| `output` | 本机项目目录下的 `target/shop.jar` | 构建出的文件名带版本号时，填实际完整文件名 |
| `runtime` | 服务器上的 `/usr/bin/java` | 目标机的 `command -v java` 输出不同时 |
| `user` | 服务器上运行接口的普通账号 `shop` | 管理员准备的账号名称不同时。不要填 SSH 登录用的 root |

```yaml
version: 1
name: shop
tag: "{timestamp}"
components:
  - name: api
    kind: java
    workdir: .
    command: mvn -B clean package
    output: target/shop.jar
    directory: /opt/apps/shop/api
    unit: shop-api
    user: shop
    runtime: /usr/bin/java
    options: -Xmx512m
    environment: "SERVER_PORT=API_PORT APP_MODE"
    health: tcp://127.0.0.1:8080
    timeout: "90"
```

## 从测试构建到检查接口

1. [导入项目](projects.md)，点「测试构建」，核对目录和命令后点「运行命令」。如果本机生成的是 `shop-1.0.jar`，把 `output` 改为 `target/shop-1.0.jar` 后再测。若提示 JAR 不可执行，检查打包配置，确保 JAR 主清单声明了启动类 `Main-Class`。
2. 在「环境变量」中保存 `API_PORT` 和 `APP_MODE`，示例可在「项目通用」范围分别填 `8080` 和 `prod`。这里要添加的名称是 `API_PORT`，程序收到的是 `SERVER_PORT`。多台主机使用不同端口时，先读[端口与健康检查](environment.md)。
3. [预检](release.md)时展开服务文件，核对 `User=shop`、Java 路径和 JVM 参数。`options` 放 JVM 参数，`args` 放应用参数。
4. 发布后在「主机 → 系统服务」查看 `shop-api.service` 的状态和日志。TCP 检查只能证明端口能连通，还应请求一个已知的业务接口。

需要为接口配置数据库时，可直接对照 [Spring Boot 案例](../examples/spring-boot.md)填写变量并检查连接。

## 同一个 Maven 工程生成两个 JAR

例如 DataSail 的调度服务和管理服务可以共用根目录。给两个组件填写相同的 `workdir` 和 `command`，分别指定各自的 JAR 路径、部署目录、服务名和变量。面板会复用符合条件的同一次构建。把必须先就绪的服务排在前面，并给它配置可用性检查。

如果本机能构建、服务器启动失败，检查 Java 版本、日志目录写权限和运行参数。面板把上传的 JAR 统一命名为 `current/app/app.jar`。
