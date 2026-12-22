# devingPanel 项目开发约定

开始任务前确认已加载 [AGENTS.shared.md](AGENTS.shared.md)。当前会话尚未加载时，先打开该文件。项目环境初始化按 [PROJECT_INIT.md](PROJECT_INIT.md) 执行。

## 项目结构与测试

- `devingpanel.yaml` 的顶层格式版本统一为 `version: 1`，使用整数。根据 `builds` 和 `components` 判断发布内容，`tag` 保留为发布标签规则。
- `internal/desktop` 是桌面客户端的界面实现，`docs/design` 记录各页面的设计约定。
- `dev` 的 `docs/` 只保留开发和验收资料。用户手册统一在 `gh-pages` 分支的 `_manual/docs/` 维护，桌面端文档链接到[官网手册](https://devingpanel.devinghub.com/docs/intro/)。网站构建会重写根目录的 `docs/`，请在独立的 `gh-pages` 工作树中执行。
- 功能验收用可重复执行的测试用例，覆盖主流程及受影响的失败场景。桌面端可运行 `go test ./...`，涉及实际远端操作时用隔离的测试环境运行对应集成用例。

## 桌面客户端界面

- 页面布局、组件样式和交互以桌面客户端实际实现为准。修改或新增界面前，先读 `DESIGN.md` 和 `docs/design` 对应页面文档，再查看 `internal/desktop` 中的实现。优先复用现有主题、组件和布局。
- 涉及 UI 时，在分析或方案说明中用简单示意图画出界面布局和主要交互，让方案更直观。
- 各页面的操作结果统一在整个桌面窗口正中央弹出，复用 `internal/desktop/feedback.go`。常规窗口和窄窗口都要核对位置、文字和关闭按钮。
- 界面变更须同步更新 `docs/design` 对应页面文档。在运行中的桌面客户端逐页核对常规窗口和窄窗口的布局、主要操作及失败提示。

### Impeccable 使用规则

- 涉及界面设计、布局、视觉样式、响应式或交互体验时，使用 `impeccable` Skill，按当前任务选择子命令；纯后端任务不使用。
- Skill 安装在用户级目录 `~/.codex/skills/impeccable`。使用前读取其中的 `SKILL.md`；Windows 下通过该目录的 `scripts/impeccable.cmd` 执行工具，工作目录保持为当前项目。
- Skill 的通用建议应服从本项目已有规范和桌面客户端的实际交互。
- 分析阶段可使用 `audit` 检查实现问题、使用 `critique` 评估设计，只输出问题和建议；遵守首次需求只分析的规则，不修改代码或设计文件。
- 用户明确要求实施后，按需使用 `polish` 调整细节、`adapt` 处理不同窗口尺寸、`harden` 完善边界状态。修改范围以当前需求为准，不因 Skill 的建议自行扩大范围。
- `init` 用于记录产品背景到 `PRODUCT.md`，`document` 用于从现有实现生成 `DESIGN.md`。只有用户明确要求建立或整理相应文档时才使用；不自动重写设计规范或启用 hooks。
- 完成界面修改后执行文案检查、代码审查和验证流程。
- 例如，`$impeccable audit internal/desktop` 检查桌面界面，`$impeccable polish 项目编辑页` 在已明确的实施范围内调整页面细节。

## 分支管理

- 桌面端开发、修复和开发文档修改在 `dev` 分支进行，官网和用户手册在 `gh-pages` 分支维护。主分支 `main` 仅保留经过验证、用于正式环境发布的最终代码。除发布脚本生成的版本提交外，不直接在主分支上开发或提交修改。
- 桌面端的 GitHub Actions 工作流只在推送到 `main` 时自动运行。推送到 `dev` 或创建、更新拉取请求时不触发编译。
- Git 提交或推送前，先拉取对应远程分支的最新代码，完成合并并处理冲突；确认合并结果和必要验证后再继续，保留本地未提交修改。

