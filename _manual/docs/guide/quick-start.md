# 第一次发布一个测试页面

目标是把本机生成的 `index.html` 传到一台 Linux 测试机，并确认服务器当前使用的是这次发布的文件。完成练习后，在服务器终端里能读到 `panel-demo v1` 就算成功。示例只上传文件，不会创建可在浏览器访问的网址。

## 1. 准备一台测试机

- 本机能打开 devingPanel，在终端运行 `node -v` 能看到版本号。遇到命令不存在时，先检查[本机环境](local-environment.md)。
- 按[添加主机](hosts.md)完成 SSH 测试。服务器需要 SFTP 文件传输、Bash、GNU tar、sha256sum、realpath、readlink 等工具。
- 例子使用 `/opt/panel-demo/web`。确认测试机上这个目录未被占用，且登录账号能在上级目录创建文件夹。普通账号无权写入 `/opt` 时，改用自己有权限的独立目录，例如 `/home/demo/panel-demo/web`，把 `demo` 换成实际账号。后面的 YAML 和验证命令都要改成同一路径。

## 2. 在本机创建两个文件

新建空目录 `panel-demo`。把下面两个文件放在同一层。文件名的大小写要与示例一致。

**build.cjs** 生成带有版本标记的页面。

```js
const fs = require('node:fs')
fs.mkdirSync('dist', { recursive: true })
fs.writeFileSync('dist/index.html', '<h1>panel-demo v1</h1>\n')
```

**devingpanel.direct.yaml**（兼容旧版文件名 `devingpanel.yaml`）告诉面板在哪儿构建、上传哪个目录、放到服务器的什么位置。

```yaml
version: 1
name: panel-demo
tag: "{timestamp}"
components:
  - name: web
    kind: static
    workdir: .
    command: node build.cjs
    output: dist
    directory: /opt/panel-demo/web
```

## 3. 先在本机验证

1. 打开「项目 → 导入已配置项目」，选择 `panel-demo` 目录。
2. 在「构建配置」展开 `web`，点「测试构建」。在「测试本机构建」弹窗中，确认目录是刚创建的 `panel-demo`，命令是 `node build.cjs`，再点「运行命令」。成功提示会显示 `web` 和打包后的字节数。
3. 在本机打开 `panel-demo/dist/index.html`，确认能看到 `panel-demo v1`。如果没生成文件，在 `panel-demo` 目录的终端运行 `node build.cjs` 查看完整报错。
4. 确认测试机在「主机」页已加入一个命名分组（如 `测试`）。在「基本信息 → 部署主机分组」点「+ 添加主机分组」，勾选该分组并确认。示例没有引用环境变量，可以跳过编辑变量。

## 4. 预检并发布

1. 打开「发布 → 执行」，选择 `panel-demo`。看到版本预览时，点「开始预检」。若已经看到组件和主机列表，直接进行下一步。
2. 只勾选 `web` 和这台测试机，点「完成调整」。如果没有可选主机，返回「项目 → 基本信息 → 部署主机分组」，点击「+ 添加主机分组」勾选测试机所在的命名分组。
3. 看到「预检通过」后，核对目标地址、构建命令和部署目录。确认命令可信，勾选「我信任构建命令并确认远端配置」，点「开始发布」。预检本身不会部署文件。

## 5. 确认服务器使用了新版本

在「主机」中选中测试机，点「连接」，在远端终端执行以下只读命令。修改过部署目录的，请同步替换路径。

```sh
readlink -f /opt/panel-demo/web/current
cat /opt/panel-demo/web/current/app/index.html
```

第一行应指向 `/opt/panel-demo/web/releases/` 下的某个版本，第二行应输出 `<h1>panel-demo v1</h1>`。如果目录正确但浏览器打不开，继续看[如何接入已有 Web 服务器](static.md)。

想练习回滚，可以把 `build.cjs` 里的 `v1` 改成 `v2`，再次发布并核对文件，再按[回滚步骤](rollback.md#怎样把测试页面从-v2-切回-v1)恢复 v1。
