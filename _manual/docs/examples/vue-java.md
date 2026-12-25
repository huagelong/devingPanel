# 同时发布 Vue 网站和 Java 接口

假设已有两个能独立构建的子项目。浏览器请求 `/api/orders` 时，Nginx 把请求转给同机的 Java 服务。直接打开 `/orders` 时，Nginx 返回 Vue 首页，再由前端路由显示订单页面。

```text
store/
  devingpanel.yaml
  backend/pom.xml            → backend/target/store.jar
  frontend/package.json
  frontend/package-lock.json → frontend/dist/index.html
```

## 1. 确认应用约定

本机需要 Maven、项目要求的 JDK、Node.js 和 npm。前端构建脚本是 `npm run build`，接口地址使用相对路径 `/api/`。后端监听 `127.0.0.1:8080` 并提供 `/api/health`。如果项目依赖数据库，先按 [Spring Boot 案例](spring-boot.md)增加变量映射及对应值。

按[服务器准备步骤](../guide/server-setup.md)检查运行账号 `shop`、Java、curl 和部署目录。以下演示使用已有的 Nginx，在独立测试机上预留本机端口 18081。没有 Nginx 仍可先完成文件发布。

## 2. 在 store 根目录新建 devingpanel.yaml

```yaml
version: 1
name: store
tag: "{timestamp}"
components:
  - name: api
    kind: java
    workdir: backend
    command: mvn -B clean package
    output: target/store.jar
    directory: /opt/apps/shop/store-api
    unit: shop-store-api
    user: shop
    runtime: /usr/bin/java
    args: "--server.address=127.0.0.1 --server.port=8080"
    health: http://127.0.0.1:8080/api/health
  - name: web
    kind: static
    workdir: frontend
    command: npm ci && npm run build
    output: dist
    directory: /opt/apps/shop/store-web
```

`output` 从各自的 `workdir` 开始计算。前端实际生成 `build` 目录时，只把 `dist` 改成 `build`。接口路径或端口有变动时，同步修改后端、健康检查和下方代理配置。

## 3. 先发布，再接入站点

1. 在面板导入 `store`，分别测试构建。确认能找到 `backend/target/store.jar` 和 `frontend/dist/index.html`。
2. 在「基本信息 → 部署主机分组」勾选测试机所在的命名分组。选择 `api` 和 `web`，预检后核对命令。只有 `api` 提供 systemd 服务文件。开始发布后，接口通过检查才会切换网站。
3. 在服务器运行 `curl -fsS http://127.0.0.1:8080/api/health` 和 `test -r /opt/apps/shop/store-web/current/app/index.html && echo OK`。确认接口和文件各自可用后，再配置 Nginx。

## 4. 让 Nginx 读取网站和转发接口

请管理员把以下独立站点配置放进已有 Nginx 的 `http` 配置范围。使用新文件，保留原站点。确认 Nginx 的运行账号能进入所有上级目录并读取静态文件。这里只监听回环地址，外部浏览器无法直接访问。

```nginx
server {
    listen 127.0.0.1:18081;
    server_name localhost;
    root /opt/apps/shop/store-web/current/app;
    index index.html;

    location /api/ {
        proxy_pass http://127.0.0.1:8080;
    }

    location / {
        try_files $uri $uri/ /index.html;
    }
}
```

`proxy_pass` 在端口后不加斜线，后端收到的路径保留 `/api/`。先运行 `nginx -t`。检查通过且确认没有其他待生效的站点修改后，才由管理员执行 `systemctl reload nginx`。检查失败时先修正新文件，保留运行中的配置。

## 5. 在服务器验证

```sh
curl -fsS http://127.0.0.1:18081/
curl -fsS http://127.0.0.1:18081/orders
curl -fsS http://127.0.0.1:18081/api/health
```

前两条应返回前端 HTML，第三条应返回后端健康结果。若第三条返回网页，检查代理路径和生效的站点。若出现 502，先从服务器直接访问 8080 排查后端。

以后只改了页面时，可只选 `web`。需要恢复旧站点时，在历史里回滚 `web` 并重新访问页面。面板不会随应用版本恢复 Nginx 配置。
