# devingPanel 官网与使用手册

[线上站点](https://devingpanel.devinghub.com/) · [桌面端源码](https://github.com/huagelong/devingPanel)

这个分支只存放网站。`_manual` 为 Docusaurus 源码，根目录下的 `docs` 是 GitHub Pages 发布目录。桌面端的 `dev` 分支也有一个同名目录，请在独立的 `gh-pages` 工作树中构建。

## 本地预览

在本站分支根目录使用 Node.js 22 或 24 和 npm。

```sh
npm --prefix _manual ci
npm --prefix _manual start
```

## 更新手册和发布

直接编辑 [手册源码](_manual/docs/)。新增、移动或删除页面时，同时更新 [侧边栏目录](_manual/sidebars.js) 和相关链接。首页在 [index.jsx](_manual/src/pages/index.jsx)。

在 `gh-pages` 工作树根目录构建并预览。构建会重新生成根目录的 `docs/`，直接修改其中的文件会在下次构建时丢失。

```sh
npm --prefix _manual run build
npm --prefix _manual run serve
```

构建时会检查链接、锚点、站点地图、域名和本地搜索索引。预览确认后，同时提交 `_manual/` 和 `docs/` 的改动，将 `gh-pages` 推送到 GitHub。

GitHub Pages 使用 `gh-pages` 分支的 `/docs`。自定义域名为 `devingpanel.devinghub.com`，DNS 使用指向 `huagelong.github.io` 的 CNAME。`_manual/static/CNAME` 与 `_manual/docusaurus.config.js` 中的地址须一致。发布后检查首页、下载入口、中文搜索和深层链接。
