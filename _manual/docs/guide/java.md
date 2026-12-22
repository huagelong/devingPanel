# 发布可执行 JAR

适用于能通过 `java -jar` 启动的应用。下面以 Maven 构建的 Spring Boot 服务为例，项目根目录包含 `pom.xml`，构建结果为 `target/shop.jar`。

## 发布前检查

- 在运行面板的电脑上执行 `mvn -v`，核对 Maven 实际使用的 JDK。项目要求 Java 21 时，参照[Windows 多 JDK 设置](local-environment.md#windows-上只让一个项目用-jdk-21)为当前构建命令指定版本。
- 在目标机执行 `command -v java`、`java -version` 和 `id shop`。把配置中的 Java 路径和普通账号改成实际值。安装服务的 SSH 账号和目录权限见[主机准备](hosts.md)。
- 确认应用读取 `SERVER_PORT` 并能监听 8080。端口被占用时同步调整变量和健康检查。

## 项目根目录的 devingpanel.yaml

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

1. [导入项目](projects.md)，点「测试构建」，确认 `output` 与实际文件名完全一致。例如产物叫 `shop-1.0.jar`，就把路径改成 `target/shop-1.0.jar`。JAR 主清单要有非空的 `Main-Class`。
2. 在「环境变量」中保存 `API_PORT` 和 `APP_MODE`，示例可分别填 `8080` 和 `prod`。多台主机使用不同端口时，先读[端口与健康检查](environment.md)。
3. [预检](release.md)时展开服务文件，核对 `User=shop`、Java 路径和 JVM 参数。`options` 放 JVM 参数，`args` 放应用参数。
4. 发布后在「主机 → 系统服务」查看 `shop-api.service` 的状态和日志。TCP 检查只能证明端口能连通，还应请求一个已知的业务接口。

需要为接口配置数据库时，可直接对照 [Spring Boot 案例](../examples/spring-boot.md)填写变量并检查连接。

## 同一个 Maven 工程生成两个 JAR

例如 DataSail 的调度服务和管理服务可以共用根目录。给两个组件填写相同的 `workdir` 和 `command`，分别指定各自的 JAR 路径、部署目录、服务名和变量。面板会复用符合条件的同一次构建。把必须先就绪的服务排在前面，并给它配置可用性检查。

如果本机能构建、服务器启动失败，检查 Java 版本、日志目录写权限和运行参数。面板把上传的 JAR 统一命名为 `current/app/app.jar`。
