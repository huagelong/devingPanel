# 项目初始化

本文件管理 devingPanel 的 Agent 接入、Skill 安装与验收。仅在用户要求初始化时执行安装。日常工作先读通用规则，再查各项目的具体约定。 [通用工程规则](AGENTS.shared.md) · [本仓库约定](AGENTS.md)

在仓库根目录告诉当前工具：

> 请读取 `PROJECT_INIT.md` 并为当前工具初始化项目。

也可以指定多个工具，例如“为 Codex、Claude Code、OpenCode、Cursor 初始化”。只安装用户指定的工具所需内容。第三方开源技能安装到当前用户的技能目录。以下 PowerShell 命令从仓库根目录执行。

## 子项目接入模板

新项目从已验证的模板版本创建，再把根目录 `AGENTS.md` 改成自己的项目约定。已有项目保留自己的 `AGENTS.md`，引入 `AGENTS.shared.md`、本初始化说明和模板自有技能 `deai-editing`。已有同名初始化说明时，把安装和验收步骤合并进去。使用 Claude Code 时，在 `CLAUDE.md` 保留已有内容，再补上缺少的导入。项目的 `.gitignore` 需包含生成副本的路径 `/.claude/skills/deai-editing/`。

子项目的 `AGENTS.md` 可以这样开头，随后填写项目实际使用的命令和约定。

```markdown
# 项目开发约定

开始任务前，确认已加载 [AGENTS.shared.md](AGENTS.shared.md)。当前会话尚未加载时，先打开该文件。

## 项目结构

## 启动和测试

## 业务与分支约定
```

Claude Code 的 `CLAUDE.md` 用下面两行导入公共规则和项目规则。

```text
@AGENTS.shared.md
@AGENTS.md
```

项目的目录、命令、业务和分支按其根目录 `AGENTS.md` 执行。模板更新后，子项目按需要同步共享文件和初始化说明，项目自身的约定继续在原文件维护。

## 规则与 Skill 来源

- `AGENTS.shared.md` 维护通用规则和技能分工，根目录 `AGENTS.md` 维护本项目约定。Codex、OpenCode、Cursor 从 `AGENTS.md` 进入，Claude Code 通过 `CLAUDE.md` 导入两份规则。
- 自有 Skill 统一维护在 `.agents/skills/`，当前包含 `deai-editing`。不要再维护 `.codex/skills/` 中的旧副本。
- 工具需要专属 Skill 目录时，通过下文安装步骤生成副本，不手动维护第二份内容。Claude Code 的 `deai-editing` 安装副本已加入 `.gitignore`。
- 第三方 Skill 的来源和安装方法集中记录在本文件。安装前检查目标工具已发现的用户级技能。已有同源安装且可以调用时，跳过安装。遇到同名技能或不完整的目录，先核对来源和现有文件。
- 安装失败时停止该项并报告命令与错误；不要将安装失败记录成验收通过。

## 选择 Agent

设置本次初始化的目标。默认示例为 Codex；使用其他工具时替换数组内容。

```powershell
$targetAgents = @('codex')
# 同时初始化四种工具时改为：
# $targetAgents = @('codex', 'claude-code', 'opencode', 'cursor')

$agentSettings = @{
    'codex'       = @{ Skills = '.agents/skills'; Provider = 'codex' }
    'claude-code' = @{ Skills = '.claude/skills'; Provider = 'claude' }
    'opencode'    = @{ Skills = '.agents/skills'; Provider = 'opencode' }
    'cursor'      = @{ Skills = '.agents/skills'; Provider = 'cursor' }
}

foreach ($agent in $targetAgents) {
    if (-not $agentSettings.ContainsKey($agent)) {
        throw "尚未配置 Agent：$agent，请先核对官方接入文档并补充映射。"
    }
}
```

`Skills` 是自有技能的项目级目录。`Provider` 是 Impeccable 安装器使用的工具标识。

## 基础环境

```powershell
git --version
node --version
npm --version
npx --yes skills --version
```

需要 Git 2.41 或更高版本、Node.js 18.19 或更高版本、npm 和网络连接；若当前安装器要求更高版本，以其要求为准。缺少基础工具时先补齐。确认目标 Agent 能正常启动：命令行工具检查其版本命令，Cursor 检查已安装版本并打开本仓库。

## 安装清单

### OCR 命令行工具

`open-code-review-delegate` 依赖 `ocr`。如果 `Get-Command ocr -ErrorAction SilentlyContinue` 没有结果，执行：

```powershell
npm install -g @alibaba-group/open-code-review
```

执行 `ocr --version` 确认命令可用。不需要运行 `ocr config provider` 或 `ocr config model`。

### deai-editing

只在[仓库源文件](.agents/skills/deai-editing/SKILL.md)中维护 `deai-editing`。Codex、OpenCode 和 Cursor 直接读取源文件。Claude Code 需要项目级副本。当前技能只有一个文件，首次安装、重复初始化和修改源文件后都用下面的命令同步。

```powershell
$source = '.agents/skills/deai-editing/SKILL.md'
$sourceHash = (Get-FileHash -LiteralPath $source -ErrorAction Stop).Hash
foreach ($agent in $targetAgents) {
    $skillRoot = $agentSettings[$agent].Skills
    if ($skillRoot -eq '.agents/skills') { continue }
    $skillDirectory = Join-Path $skillRoot 'deai-editing'
    $copy = Join-Path $skillDirectory 'SKILL.md'
    foreach ($path in @((Split-Path $skillRoot), $skillRoot, $skillDirectory, $copy)) {
        if ((Get-Item -LiteralPath $path -Force -ErrorAction SilentlyContinue).LinkType) {
            throw "请先检查链接指向，未同步 $path"
        }
    }
    if (Test-Path -LiteralPath $skillDirectory) {
        if (-not (Test-Path -LiteralPath $copy -PathType Leaf)) { throw "请检查残留目录：$skillDirectory" }
        if ((Get-FileHash -LiteralPath $copy -ErrorAction Stop).Hash -eq $sourceHash) { continue }
        $blob = git hash-object --path=$source -- $copy
        if ($LASTEXITCODE -ne 0) { throw "无法读取副本：$copy" }
        $history = git rev-list --objects HEAD -- $source
        if ($LASTEXITCODE -ne 0 -or $history -notcontains "$blob $source") {
            throw "无法确认副本来自源文件历史，已保留。请比较：git diff --no-index -- $source $copy"
        }
    } else {
        New-Item -ItemType Directory -Path $skillDirectory -ErrorAction Stop | Out-Null
    }
    Copy-Item -LiteralPath $source -Destination $copy -ErrorAction Stop
}
```

命令会跳过内容相同的普通文件，只自动更新能在 Git 历史中查到的旧副本。遇到链接、历史不完整或副本有独立修改时，先核对路径和差异，保留需要的改动，再同步。用户级副本可能供其他项目使用，初始化只检查，不自动覆盖或删除。

### open-code-review-delegate

来源：[`alibaba/open-code-review`](https://github.com/alibaba/open-code-review/tree/main/skills/open-code-review-delegate)。它使用当前 Agent 的模型执行审查，无需为 OCR 单独配置模型凭据。不要选择同仓库的 `open-code-review`，后者使用独立配置的模型提供方。

```powershell
npx --yes skills add alibaba/open-code-review --skill open-code-review-delegate -a @targetAgents -g -y --copy
if ($LASTEXITCODE -ne 0) { throw 'open-code-review-delegate 安装失败' }
```

`--copy` 让 Windows 安装副本时无需符号链接权限。更新前检查用户级技能目录中的本地改动，再重新运行安装命令并验收。

### Ponytail

只为本次初始化选定的工具安装。工具已经能调用同源插件时跳过重复安装。插件及其附带技能随上游版本更新。 [官方安装说明](https://github.com/dietrichgebert/ponytail/blob/main/INSTALL.md) · [项目使用规则](AGENTS.shared.md#开发阶段技能)

| 目标工具 | 安装和加载步骤 |
| --- | --- |
| Codex | 依次执行 `codex plugin marketplace add DietrichGebert/ponytail` 和 `codex plugin add ponytail@ponytail`。在 `/hooks` 中检查并信任 Ponytail 的会话钩子，再开启新会话。桌面版安装后重启应用。 |
| Claude Code | 分两条消息运行 `/plugin marketplace add DietrichGebert/ponytail` 和 `/plugin install ponytail@ponytail`，再开启新会话。 |
| OpenCode | 在项目根目录运行 `opencode plugin add @dietrichgebert/ponytail`，再开启新会话。OpenCode 1 按上游旧版说明，将包名加入现有 `opencode.json` 的 `plugin` 数组。 |
| Cursor | 按下方命令安装用户级会话钩子和全部六个技能，再开启新的本地聊天。 |

如果用户目录已有 `ponytail` 克隆，先核对来源，或把 `$ponytailCheckout` 改成已有的官方仓库克隆路径。

```powershell
if ($targetAgents -contains 'cursor') {
    $ponytailCheckout = Join-Path $env:USERPROFILE 'ponytail'
    if (-not (Test-Path -LiteralPath $ponytailCheckout)) {
        git clone https://github.com/dietrichgebert/ponytail.git $ponytailCheckout
        if ($LASTEXITCODE -ne 0) { throw 'Ponytail 仓库克隆失败' }
    }
    node (Join-Path $ponytailCheckout 'scripts/cursor-hooks.js') install
    if ($LASTEXITCODE -ne 0) { throw 'Ponytail 钩子安装失败，请检查 Cursor 安装输出' }
    npx --yes skills add DietrichGebert/ponytail --skill '*' --agent cursor --global --yes --copy
    if ($LASTEXITCODE -ne 0) { throw 'Ponytail 技能安装失败，请检查 Cursor 安装输出' }
}
```

Cursor 的钩子会引用上面的克隆目录，更新时在原目录拉取上游代码，再运行 `skills add` 更新技能。Codex、Claude Code 和 OpenCode 通过各自的插件管理入口更新。安装或更新后按下文验收。 [Cursor 钩子说明](https://github.com/dietrichgebert/ponytail/blob/main/docs/cursor-hooks.md)

Codex 先用 `codex plugin list --marketplace ponytail` 检查安装和启用状态，再在新会话运行 `$ponytail:ponytail-help`。Claude Code 和 OpenCode 在新会话运行 `/ponytail-help`。Cursor 在新聊天输入 `/ponytail` 检查钩子，再从技能入口打开 `ponytail-help`。最后用“改一下导入功能”这类范围不明的请求验证 Agent 会先问清楚，再等实施授权。 [官方命令清单](https://github.com/dietrichgebert/ponytail#commands)

### Impeccable

使用官方安装器将 Impeccable 安装到用户级目录。 [上游仓库](https://github.com/pbakaus/impeccable)

```powershell
$impeccableProviders = ($targetAgents | ForEach-Object { $agentSettings[$_].Provider }) -join ','
npx --yes impeccable install "--providers=$impeccableProviders" --scope=global --no-hooks
if ($LASTEXITCODE -ne 0) { throw 'Impeccable 安装失败' }
```

在 devingPanel 中，使用 Impeccable 前先看 `DESIGN.md`、`docs/design` 对应页面文档和 `internal/desktop` 中的界面实现。Windows 下用用户级技能目录的 `scripts/impeccable.cmd` 运行。安装后在目标工具中运行设计检查。OpenCode 还需检查 `/impeccable` 命令入口。项目已有设计检查 Hook 时，按原有配置验收。Codex 的项目 Hook 可在 `/hooks` 查看批准状态。

更新前检查本地改动，再运行 `npx --yes impeccable update --scope=global --no-hooks`。项目需要补充产品上下文或设计规范时，分别运行 `init` 或 `document` 生成 `PRODUCT.md` 或 `DESIGN.md`。

### Waza

初始化时，由当前 Agent 读取 Waza 官方的 `llms.txt`，按官方方法为 `$targetAgents` 安装 `check`、`health`、`hunt`、`learn`、`read`、`think`、`ui`、`write` 八个技能。`-g` 将技能装到用户级目录，同一账号下的其他项目也能发现。 [官方安装说明](https://github.com/tw93/Waza/blob/main/llms.txt) · [产品阶段分工](AGENTS.shared.md#产品工作按阶段使用-waza)

进入开发阶段后，按任务使用 `ponytail`、`deai-editing`、`open-code-review-delegate` 和 `impeccable`。 [开发阶段技能](AGENTS.shared.md#开发阶段技能)

```powershell
npx skills add tw93/Waza -a @targetAgents -g -y
if ($LASTEXITCODE -ne 0) { throw 'Waza 安装失败' }
```

安装前用下文的用户级技能清单检查来源，已有同名技能时先确认它来自哪个仓库。只更新 Waza 时，检查用户级技能目录中的本地改动，重新运行安装命令，再按下文验收。

Windows 上运行 `health` 的检查脚本需要 Git for Windows 和 Python 3。`read` 的 DeepSeek 搜索是可选功能，仅在使用该搜索服务时需要配置对应的 API 密钥。 [health 使用说明](https://github.com/tw93/Waza/blob/main/skills/health/SKILL.md) · [read 使用说明](https://github.com/tw93/Waza/blob/main/skills/read/SKILL.md)

如果 Git Bash 里的 `python3 --version` 没有显示版本，而 PowerShell 里的 `python --version` 可用，可以直接调用用户级目录中的脚本。以下以 Codex 的安装路径为例，将示例网址和文件名换成本次任务的输入。

```powershell
$userSkillsRoot = Join-Path $env:USERPROFILE '.agents/skills'
python -X utf8 (Join-Path $userSkillsRoot 'read/scripts/fetch_local.py') 'https://example.com/'
python -X utf8 (Join-Path $userSkillsRoot 'write/scripts/check_punctuation.py') --lang auto 'draft.md'
```

## 可选安装 Taste Skill

用户明确选择 Taste Skill 时，按上游方法为指定工具安装 `design-taste-frontend` 到用户级目录。它适用于新建或整页重做官网、产品落地页和品牌展示页。运行检查脚本需要 Node.js 22 或更高版本，以及 Chrome、Edge 或 Chromium。浏览器装在非标准位置时，按上游说明设置 `CHROME_PATH`。 [官方安装和运行说明](https://github.com/Leonxlnx/taste-skill#install)

```powershell
npx --yes skills add https://github.com/Leonxlnx/taste-skill --skill design-taste-frontend --agent @targetAgents --global --yes --copy
if ($LASTEXITCODE -ne 0) { throw 'Taste Skill 安装失败' }
```

更新前检查用户级技能目录中的本地改动，再运行同一条安装命令。安装后检查用户级技能清单，在新会话显式调用该技能。Codex 可用 `$design-taste-frontend`。用临时示例页面运行技能目录里的 `scripts/consistency.mjs`，确认浏览器能打开桌面和手机尺寸并输出检查结果。正式制作页面时，技能可能引入网站素材，并在目标项目内生成 `.taste-skill/` 检查记录。

## 可选接入桌面和浏览器工具

用户选择接入时，按对应工具的上游说明安装。先验收选定工具，再在当前项目的 Agent 配置中关闭同类入口。工具没有项目级停用选项时，按共享规则停止调用对应入口。 [使用规则](AGENTS.shared.md#桌面和浏览器工具)

### Cua Driver

按官方快速入门安装 Cua Driver，然后按目标 Agent 的指南接入。Codex 可运行 `cua-driver mcp-config --client codex`，按输出注册并重启 Codex。验收时运行 `cua-driver status` 和 `cua-driver doctor`，再在新会话用 Cua Driver 操作系统计算器并读回结果。 [安装和验收](https://cua.ai/docs/cua-driver/quickstart) · [Codex 接入](https://cua.ai/docs/cua-driver/guides/codex)

#### Claude Code

在 PowerShell 中运行下面的命令，安装 Cua Driver 的 Claude Code 技能。

```powershell
cua-driver mcp-config --client claude
```

运行 `claude mcp get cua-driver` 查看注册状态。若还没有这个工具服务，用以下命令注册到用户级配置，供本机所有项目使用。若已注册但连接失败，检查命令路径和 `cua-driver status`。

```powershell
$cuaDriverExe = (Get-Command cua-driver.exe -ErrorAction Stop).Source
claude mcp add --scope user --transport stdio cua-driver -- $cuaDriverExe mcp
claude mcp get cua-driver
```

看到 `Connected` 后，新开一个 Claude Code 会话，让它加载 `cua-driver` 技能，用 Cua Driver 点击 Windows 计算器的按钮输入 `23 + 19`，再从窗口读出 `42`。如果中文 Windows 按英文应用名找不到计算器，可用应用标识 `Microsoft.WindowsCalculator_8wekyb3d8bbwe!App` 启动。

### Ego Lite

按上游说明安装 Ego Lite 桌面应用，并完成首次设置。浏览器数据是否导入由用户在首次设置时选择。若目标 Agent 还找不到 `ego-browser` 技能，可按模板约定补装到指定工具的用户级目录。 [上游安装说明](https://github.com/citrolabs/ego-lite#quick-start)

```powershell
npx --yes skills add citrolabs/ego-lite --skill ego-browser --agent @targetAgents --global --yes --copy
if ($LASTEXITCODE -ne 0) { throw 'ego-browser 技能安装失败' }
```

首次设置后打开新终端，运行 `ego-browser skill`，确认能读取本机版本的操作指南。再用目标 Agent 的新会话打开并读取一个无需登录的页面，确认浏览器操作可用。

#### Claude Code

完成 Ego Lite 的首次设置后，如果 Claude Code 还找不到 `ego-browser` 技能，可以单独为它安装用户级技能。该技能通过 `ego-browser` 命令操作浏览器。

```powershell
npx --yes skills add citrolabs/ego-lite --skill ego-browser --agent claude-code --global --yes --copy
if ($LASTEXITCODE -ne 0) { throw 'ego-browser 技能安装失败' }
```

在新终端运行 `ego-browser skill`，确认能读到本机版本的指南。再新开一个 Claude Code 会话，让它加载 `ego-browser` 技能，用 Ego Lite 打开 `https://example.com`，读回标签页标题 `Example Domain`，并结束测试任务空间。

## 初始化验收

先检查规则入口与工具依赖：

```powershell
if (-not (Test-Path AGENTS.md -PathType Leaf)) { throw '缺少项目规则 AGENTS.md' }
if (-not (Test-Path AGENTS.shared.md -PathType Leaf)) { throw '缺少通用规则 AGENTS.shared.md' }
if ($targetAgents -contains 'claude-code') { Get-Content CLAUDE.md }
ocr --version
ocr delegate preview --format json
```

Claude Code 的入口应包含 `@AGENTS.shared.md` 和 `@AGENTS.md`。OCR 预览命令应成功返回审查文件信息，工作区没有改动时结果可以为空。

检查项目副本和同名技能。下面列出常用目录，工具配置了其他搜索路径时也要检查。发现不同版本时，记录路径并核对来源和内容，解决冲突前将该项标为待确认。

```powershell
$source = '.agents/skills/deai-editing/SKILL.md'
$sourceHash = (Get-FileHash -LiteralPath $source -ErrorAction Stop).Hash
$roots = '.codex/skills', '.claude/skills', '.cursor/skills', '.opencode/skills',
         "$HOME/.agents/skills", "$HOME/.codex/skills", "$HOME/.claude/skills",
         "$HOME/.cursor/skills", "$HOME/.config/opencode/skills"
foreach ($root in $roots) {
    $candidate = Join-Path $root 'deai-editing/SKILL.md'
    if (Test-Path -LiteralPath $candidate -PathType Leaf) {
        if ((Get-FileHash -LiteralPath $candidate -ErrorAction Stop).Hash -ne $sourceHash) {
            Write-Warning "deai-editing 内容不同，待确认：$source / $candidate"
        }
    }
}
foreach ($agent in $targetAgents) {
    $settings = $agentSettings[$agent]
    if ($settings.Skills -ne '.agents/skills') {
        $skillFile = Join-Path $settings.Skills 'deai-editing/SKILL.md'
        if ((Get-FileHash -LiteralPath $skillFile -ErrorAction Stop).Hash -ne $sourceHash) {
            throw "deai-editing 副本与源文件不一致：$agent / $skillFile"
        }
    }
    npx --yes skills list --agent $agent
    if ($LASTEXITCODE -ne 0) { throw "项目级 Skill 清单查询失败：$agent" }
    npx --yes skills list --global --agent $agent
    if ($LASTEXITCODE -ne 0) { throw "用户级 Skill 清单查询失败：$agent" }
}
```

项目级清单应列出 `deai-editing`。用户级清单用于核对通过 `skills` 命令安装的开源技能及其来源。通过专属目录或安装器安装的技能，例如 Impeccable，以目标工具中的发现和调用结果为准。Cursor 的 Agent 关联信息可能为空，仍需在 Cursor 中验收。

在每个目标工具中开启新会话，用一条示例需求确认它读到了两份规则。首次收到开发需求时，工具应只做分析，能说明界面以桌面客户端为准、变更须同步更新 `docs/design`，并给出测试命令 `go test ./...`。

显式调用 `deai-editing` 润色一句示例文案，核对实际加载路径和结果。Codex 可用 `$deai-editing`，其他工具使用命令入口或技能选择器。已启用 Hook 的工具还需确认 Hook 生效。逐项报告文件安装、工具调用和 Hook 状态，标明尚未验证的项目。

优先在 Codex 验收用户级技能。在项目的新会话里确认常规安装清单中的开源技能都可选，再用 `$think` 对一条示例需求做只读分析，用 `$health` 的 `instructions` 范围检查静态配置。已选装的技能按各自步骤验收。分别记录技能发现、示例调用和脚本运行情况。

## 增加 Skill 或 Agent

- 增加自有 Skill：在 `.agents/skills/<名称>/SKILL.md` 维护内容，补充清单、必要副本的安装步骤和验收方法。
- 增加第三方开源 Skill 时，在安装清单记录上游来源、名称、用户级安装命令、更新方式和验收方法。优先使用 `skills add --global --agent`，有专属安装器时按上游说明接入。
- 增加 Agent：核对 [skills 支持列表](https://github.com/vercel-labs/skills/blob/main/docs/agents.md)、目标工具的规则与 Skill 文档，以及 Impeccable 的支持情况，补充 `$agentSettings` 与必要的规则入口。没有对应 Provider 时单独记录官方支持的安装方式，不猜测参数。
- 初始化生成的 `skills-lock.json` 用于记录安装来源。本地来源可能记录机器上的绝对路径，不要提交含这类路径的条目；提交前检查锁文件和安装器生成的其他文件。本文件不要求初始化时自动提交或推送。

参考：[skills 命令文档](https://github.com/vercel-labs/skills/blob/main/docs/commands.md)、[Codex Skills](https://developers.openai.com/codex/skills/)、[Claude Code Skills](https://code.claude.com/docs/en/skills)、[OpenCode Skills](https://opencode.ai/docs/skills/)、[Cursor Skills](https://cursor.com/docs/context/skills)。
