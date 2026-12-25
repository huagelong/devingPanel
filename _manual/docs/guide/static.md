# 发布前端静态网站

适用于 Vue、React 等项目生成的静态文件。开发机负责编译，目标机上的 Nginx 等 Web 服务器负责响应浏览器请求。只发布静态文件时，服务器无需安装 Node.js 或 Docker，也不用创建 systemd 服务。

## devingpanel.direct.yaml（兼容 devingpanel.yaml）

假设项目根目录下的 `frontend` 有 `package.json` 和 `package-lock.json`，构建后能找到 `frontend/dist/index.html`。

```yaml
version: 1
name: shop-web
tag: "{timestamp}"
components:
  - name: web
    kind: static
    workdir: frontend
    command: npm ci && npm run build
    output: dist
    directory: /opt/apps/shop/web
```

如果 `package.json` 就在项目根目录，把 `workdir` 改为 `.`。用 pnpm 的项目可以把命令换成 `pnpm install --frozen-lockfile && pnpm build`。确认项目有对应锁文件。`output` 以 `workdir` 为起点，因此写 `dist`。如果实际输出是 `build`，只改产物路径。

## 把网站指向当前版本

1. 先按[发布流程](release.md)完成一次发布。在目标机检查 `/opt/apps/shop/web/current/app/index.html` 是否存在。
2. 将现有站点的根目录指向 `/opt/apps/shop/web/current/app`。不要指向某一次发布的固定版本目录。确认 Web 服务账号有权限读取文件和经过各级父目录。
3. 使用目标站点的真实 URL 访问首页和至少一个脚本文件。单页应用再测试一次直接打开子路由。出现 404 时检查站点根目录、资源路径和路由回退配置。

需要在同一站点提供前端页面和后端接口时，可直接参考 [Nginx 站点配置与验证](../examples/vue-java.md#4-让-nginx-读取网站和转发接口)。

## 高级启动选项（可选）

展开静态网站组件的「高级启动选项」，可按需配置持久化目录和切换前后命令：

```yaml
    persist: "uploads"
    pre_start:
      - /usr/sbin/nginx -t
    post_start:
      - -/usr/sbin/nginx -s reload
```

- `persist`：空格分隔的相对路径，软链到 `<directory>/shared/`，发版与回滚不丢失（不修改属主）。
- `pre_start`：切换 `current` 软链前按顺序执行，须以 `./` 或绝对路径开头。
- `post_start`：切换 `current` 软链后按顺序执行；失败会触发回滚，行首加 `-` 可忽略失败。相对 `./` 脚本打包时自动赋予 `0755` 权限。

面板不会修改 Web 服务器配置。未填写 `health` 或 `post_start` 时，发布成功只表示已切换网站文件。站点准备好以后，可以增加一个从目标机本地就能访问、确实指向该站点的 HTTP 检查地址。

前端构建时写入浏览器资源的值可能被访客看到。不要把数据库密码或服务端令牌放入前端项目。
