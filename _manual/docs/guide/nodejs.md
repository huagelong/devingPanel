# 发布 Node.js 服务

如果发布后需要一直运行 `node server.js`，选择 `node`。如果构建只生成 HTML、CSS 和 JavaScript 文件，按[静态网站](static.md)部署。

## 准备完整的运行目录

本机需要 Node.js 和项目使用的包管理器。目标机需要兼容的 Node.js 和[服务运行账号](hosts.md)。运行 `command -v node` 获取可执行文件的绝对路径。systemd 不会自动加载你终端里的版本管理脚本。

下面的项目用 `npm ci` 安装锁定的依赖，用 `npm run build` 生成 `dist`。`npm ci` 通常把依赖安装在项目根目录。只有 `dist` 会上传，构建脚本需要把运行时依赖打进程序或放进 `dist/node_modules`。

```text
dist/
  server.js       启动入口
  public/         程序需要的静态资源
  node_modules/   仅当依赖没有打进产物时需要
```

**先排除“本机能跑，上线却找不到模块”的情况。** 把 `dist` 复制到项目目录之外的空目录，在兼容的测试环境中进入复制后的 `dist`，执行 `node server.js`。请使用测试配置，不连接生产数据。确认服务能启动并响应请求，按 Ctrl+C 停止。若报 `Cannot find module`，先调整构建脚本，避免程序依赖项目上级目录中的文件。

下面的例子假设服务会监听 3000。如果端口由 `process.env.PORT` 决定，记得在组件里写 `environment: PORT`，再到面板保存 `PORT` 的值。和其他服务共用一个项目时可参照[多服务配置](../examples/multi-service.md)。

## devingpanel.yaml

```yaml
version: 1
name: shop-node
tag: "{timestamp}"
components:
  - name: api
    kind: node
    workdir: .
    command: npm ci && npm run build
    output: dist
    entry: server.js
    runtime: /usr/bin/node
    directory: /opt/apps/shop/node
    unit: shop-node
    user: shop
    health: tcp://127.0.0.1:3000
```

`entry` 从 `output` 目录开始计算。这里写 `server.js`，写成 `dist/server.js` 会多找一层。把端口改为应用实际监听的端口。

## 验证与排错

- 先点「测试构建」。成功表示产物能打包，面板不会替你运行 `server.js` 验证所有依赖。确认运行所需的配置模板和资源已放进产物目录，服务器不会执行 `npm install`。
- Next.js 使用独立输出时，要把所需的 `public`、静态资源和运行依赖一起放入最终目录。不要把 `.env`、`.npmrc` 或指向目录外的链接打包进去。
- [发布](release.md)后检查 `shop-node.service` 日志。看到 `Cannot find module` 时，先核对入口和依赖是否打包完整。原生扩展 `.node` 要匹配目标 Linux 架构、系统库和 Node.js 版本。
