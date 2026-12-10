# devingPanel 项目开发约定

开始任务前确认已加载 [AGENTS.shared.md](AGENTS.shared.md)。当前会话尚未加载时，先打开该文件。项目环境初始化按 [PROJECT_INIT.md](PROJECT_INIT.md) 执行。

## 项目结构与测试

- `docs/webui` 是可运行的 WebUI 原型，`docs/design` 记录各页面的设计约定。
- 在仓库根目录运行 `npm --prefix docs/webui start` 启动原型，运行 `npm --prefix docs/webui test` 执行 Playwright 浏览器测试。
- 功能验收用可重复执行的测试用例，覆盖主流程及受影响的失败场景。桌面端可运行 `go test ./...`，涉及实际远端操作时用隔离的测试环境运行对应集成用例。

## 前端与界面

- 各组件前端展示要有一致性
- 布局风格保持一致性
- 修改或新增 UI 前，先读取 ./DESIGN.md。优先复用现有 Token 与组件；DESIGN.md 解释风格和使用边界，不替代真实实现。
- 涉及 UI 时，在分析或方案说明中用简单示意图画出界面布局和主要交互，让方案更直观。
- 正式客户端的页面设计、布局、视觉样式和主要交互必须与 `docs/webui` 中对应页面保持一致。实现前对照原型，完成后逐页核对桌面与窄窗口状态。平台限制导致无法一致时，先说明差异并取得用户确认，不自行改变设计。
- 正式客户端的界面变更，必须同步更新 `docs/webui` 中对应的 WebUI 原型页面和 `docs/design` 中对应的设计文档。
- `docs/webui` 原型的界面或交互变更，必须同步更新 `docs/design` 中对应的设计文档。

### Impeccable 使用规则

- 涉及界面设计、布局、视觉样式、响应式或交互体验时，使用 `impeccable` Skill，按当前任务选择子命令；纯后端任务不使用。
- Skill 安装在用户级目录 `~/.codex/skills/impeccable`。使用前读取其中的 `SKILL.md`；Windows 下通过该目录的 `scripts/impeccable.cmd` 执行工具，工作目录保持为当前项目。
- 使用前读取 `DESIGN.md`、对应的 `docs/design` 文档和 `docs/webui` 原型。Skill 的通用建议应服从本项目已有规范，复用现有 Token、组件和页面结构。
- 分析阶段可使用 `audit` 检查实现问题、使用 `critique` 评估设计，只输出问题和建议；遵守首次需求只分析的规则，不修改代码或设计文件。
- 用户明确要求实施后，按需使用 `polish` 调整细节、`adapt` 处理不同窗口尺寸、`harden` 完善边界状态。修改范围以当前需求为准，不因 Skill 的建议自行扩大范围。
- `init` 用于记录产品背景到 `PRODUCT.md`，`document` 用于从现有实现生成 `DESIGN.md`。只有用户明确要求建立或整理相应文档时才使用；不自动重写设计规范或启用 hooks。
- 完成界面修改后核对桌面与窄窗口状态，同步对应原型和设计文档，并继续执行现有的文案检查、代码审查和验证流程。
- 使用示例：`$impeccable audit docs/webui` 检查原型问题；`$impeccable polish 项目编辑页` 在已明确的实施范围内调整页面细节。

## 分支管理

- 开发、修复和文档修改均在 `dev` 分支进行；主分支(`main`或者`master`)仅保留经过验证、用于正式环境发布的最终代码。除发布脚本生成的版本提交外，不直接在主分支上开发或提交修改。
- Git 提交或推送前，先拉取对应远程分支的最新代码，完成合并并处理冲突；确认合并结果和必要验证后再继续，保留本地未提交修改。

