# Changelog

All notable changes to devingPanel are documented in this file.

## 0.2.1

### 新功能

- 支持应用内检查更新与签名自更新，可在「官方镜像」（Cloudflare R2）与「GitHub」之间切换，支持跳过此版本、稍后提醒、下载进度显示和失败换源重试。
- 新增「设置 → 关于与更新」分类和底栏版本点击入口，并在安装前检查进行中的任务与未保存的项目草稿。
- 发布工作流自动生成 Ed25519 签名更新清单、更新归档与增量补丁，并同步分发至 Cloudflare R2。

### 优化与修复

- 打磨桌面端核心操作与表格布局，完善多标签镜像保护与失败标签清理。

## 0.2.0

### 新功能

- 支持通过 SSH 管理主机、跳板机与代理，配置并发布 Java JAR、Go、Node.js、静态网站和 Docker Compose 项目。
- 支持多主机顺序与分批发布、中断核实、版本回滚与保留策略清理。
- 支持容器与镜像管理、主机资源监控、加密配置备份与 S3 备份、本机锁屏及 MCP 授权接入。
- 提供 Windows、macOS 与 Linux 安装包及 GitHub Release 自动发布流程。
