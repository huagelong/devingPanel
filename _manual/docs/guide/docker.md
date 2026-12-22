# 用 Docker Compose 发布镜像

面板在本机构建镜像，在目标机用 Compose 启动容器。以下示例把一个静态页面放进容器。测试端口只绑定在目标机的回环地址，发布后从该主机访问。

## 准备目录

按[本机工具检查](local-environment.md)确认 Docker、Buildx 和 Compose 可用，构建器支持目标架构。按[服务器准备指南](server-setup.md#4-需要容器时再检查-docker)确认远端 SSH、SFTP、Docker 和 Compose 可用。确认 18080 端口空闲，服务器上有用于验收的 curl。

在项目根目录创建 `public/index.html`，内容写 `shop-gateway v1`。再在根目录创建以下三个文件。

**Dockerfile**

```dockerfile
FROM busybox:1.37
COPY public/ /www/
HEALTHCHECK --interval=10s --timeout=3s --retries=3 CMD wget -q -O /dev/null http://127.0.0.1:8080/ || exit 1
CMD ["httpd", "-f", "-p", "8080", "-h", "/www"]
```

**compose.yaml**

```yaml
services:
  gateway:
    image: shop-gateway
    ports:
      - "127.0.0.1:18080:8080"
```

**devingpanel.yaml**

```yaml
version: 1
name: shop
tag: "{timestamp}"
builds:
  - service: gateway
    dockerfile: Dockerfile
    image: shop-gateway
    platform: auto
deploy:
  compose:
    files: [compose.yaml]
```

## 发布和验证

1. 导入项目并[绑定目标主机](projects.md)。核对 `builds.service` 与 Compose 的 `services` 下的名称一致，镜像名也一致。面板在发布副本中应用版本标签，保留项目里的原始镜像名。
2. 到「发布」核对预检结果、镜像名和标签。默认用 SSH 直传，单独发布 Compose 时也能使用已配置的镜像仓库。只选容器时没有应用命令信任框。核对无误后点「开始发布」。
3. 发布后在「容器」页检查容器状态和日志。在目标机执行 `curl http://127.0.0.1:18080/`，应看到 `shop-gateway v1`。

镜像里的 `HEALTHCHECK` 在容器内检查 8080。宿主机用 18080 访问映射后的端口。需要多个主机或[混合发布](mixed.md)时，保留有效的镜像健康检查，别在 Compose 中禁用它。

## 常见配置问题

- Compose 里写 `image`。构建由本机的 `builds` 配置负责。远端不支持 `build`、`extends`、`develop`、`label_file`，也不支持顶层 `include`、`configs` 和 `secrets`。
- 需要环境变量时，先在面板保存变量，再在 Compose 中引用，例如 `environment: ["APP_MODE=${APP_MODE}"]`。`env_file` 只能指向本次发布的 `.env`。保留的镜像变量由面板填写。
- 同名镜像已存在时，先核对镜像 ID。想发布本地新代码时选「换新标签」，避免复用旧镜像。
