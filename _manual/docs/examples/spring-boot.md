# 把 Spring Boot 接口发到一台服务器

适合已有 Maven 工程的项目。下面假设接口使用 Java 21、连接已有的测试数据库，启动后提供 `GET /api/health`。示例不创建数据库，也不会替项目添加接口。首次部署请用隔离的测试库，先确认启动时是否会自动执行数据库迁移。

## 1. 核对项目和服务器

```text
orders/
  pom.xml
  src/
  devingpanel.yaml       在这里新建
  target/orders.jar      Maven 构建后生成
```

- **本机**在 `orders` 目录运行 `mvn -v`，确认使用兼容的 JDK。如果电脑上有多个版本，按[只给当前项目指定 JDK](../guide/local-environment.md#windows-上只让一个项目用-jdk-21)调整构建命令。
- **服务器**按[准备 Linux 服务器](../guide/server-setup.md)核对 systemd、普通账号 `shop`、Java 和 curl。确认 8080 可用，服务器能访问测试数据库。
- **项目**确认已包含数据库驱动，能从 Spring 配置读取下表的环境变量。示例只监听服务器本机，适合通过远端终端或同机反向代理检查。

## 2. 写入 orders/devingpanel.yaml

```yaml
version: 1
name: orders
tag: "{timestamp}"
components:
  - name: api
    kind: java
    workdir: .
    command: mvn -B clean package
    output: target/orders.jar
    directory: /opt/apps/shop/orders
    unit: shop-orders
    user: shop
    runtime: /usr/bin/java
    environment: "SERVER_ADDRESS SERVER_PORT SPRING_DATASOURCE_URL=DB_URL SPRING_DATASOURCE_USERNAME=DB_USER SPRING_DATASOURCE_PASSWORD=DB_PASSWORD"
    health: http://127.0.0.1:8080/api/health
    timeout: "90"
```

按实际项目修改 `output`、`runtime`、`user` 和 `health`。例如打出的文件叫 `orders-1.0.jar`，则写 `target/orders-1.0.jar`。健康检查要能在目标机直接访问。如果没有可用的 HTTP 路径，可临时改用 `tcp://127.0.0.1:8080`，发布后另测业务接口。

## 3. 在面板中保存变量

导入 `orders` 目录，测试构建，在「基本信息 → 部署主机分组」勾选测试机所在的命名分组，再点击分组行「编辑」打开「部署环境」弹框，每加一项都点「保存变量」。左列是面板输入框里要填的名字。

| 面板变量名 | 填什么 | 程序收到的名字 |
| --- | --- | --- |
| `SERVER_ADDRESS` | `127.0.0.1` | `SERVER_ADDRESS` |
| `SERVER_PORT` | `8080` | `SERVER_PORT` |
| `DB_URL` | 测试库的 JDBC 连接地址 | `SPRING_DATASOURCE_URL` |
| `DB_USER` | 测试库账号 | `SPRING_DATASOURCE_USERNAME` |
| `DB_PASSWORD` | 测试库密码 | `SPRING_DATASOURCE_PASSWORD` |

连接地址、账号和密码保留「敏感变量」选项。不要把值直接填进 YAML 的 `environment`。

## 4. 发布和验收

选择 `api` 和测试机，点「完成调整」。预检通过后点「查看 systemd 服务文件」，核对 `User=shop`、Java 路径和工作目录。确认命令可信后勾选确认并发布。

在目标机运行以下只读命令。

```sh
systemctl is-active shop-orders.service
curl -fsS http://127.0.0.1:8080/api/health
```

第一条应返回 `active`，第二条应返回项目定义的正常结果。再访问一个只读的数据库查询接口，核对确实连接到测试库。

服务反复重启时，在「主机 → 系统服务」找 `shop-orders` 的日志。连接数据库失败时，先检查这台主机的三个数据库变量和网络。修复变量后重新发布以生成新的服务环境文件。回滚程序前单独核对[数据库兼容性](../guide/rollback.md)。
