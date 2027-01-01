# 项目代理说明

## 项目 Skills

项目 skill 统一维护在 `.agents/skills/`。活动主题适配、截图裁剪和素材归档使用其中的 `mda-event-update`；一般任务/选项生成使用 `generate-pi-task`。

## 平台与环境

- **操作系统**：Windows（此 AGENTS.md 面向 Windows）
- **Shell**：PowerShell 7
- **路径分隔符**：在终端命令中引用 Windows 本地路径时优先使用反斜杠 `\`（例如 `C:\Users\...`）；Markdown 链接、URL、前端 import、配置约定等语境按各自规范使用 `/` 或 `\`

## 终端环境

- 本项目在 Windows 的 **PowerShell 7** 中运行终端命令。
- 执行命令时，使用兼容 PowerShell 7 的语法，并为包含空格的路径加引号。
- 除非任务明确要求且工具可用，否则避免使用 Bash 专用语法，例如 heredoc（`cat <<'EOF'`）、依赖 GNU 工具的 Unix 管道，以及 `grep`、`find`、`sed`、`awk` 等命令。
- 避免使用 Linux/macOS 专用命令（例如 `ls`、`cat`、`chmod`、`mkdir -p`、`rm -rf`）。
- 优先使用 PowerShell 原生命令、PowerShell 7 现代特性，或仓库提供的 npm/scripts 命令，减少因 shell 语法差异导致的反复试错。
- 除非任务明确要求，否则不要切换到 `cmd`、Git Bash、WSL Bash 或其他 shell。

## 常用 PowerShell 对照

| Linux/macOS | PowerShell                                     |
| ----------- | ---------------------------------------------- |
| `ls`        | `Get-ChildItem` 或 `dir`                       |
| `cat`       | `Get-Content` 或 `type`                        |
| `mkdir -p`  | `New-Item -ItemType Directory -Force`          |
| `rm -rf`    | `Remove-Item -Recurse -Force`                  |
| `cp -r`     | `Copy-Item -Recurse`                           |
| `mv`        | `Move-Item`                                    |
| `chmod`     | `Set-ItemProperty` 或 `icacls`                 |
| `grep`      | `Select-String`                                |
| `find`      | `Get-ChildItem -Recurse`                       |
| `sed`       | `-replace` 运算符或 `ForEach-Object`           |
| `awk`       | `ConvertFrom-Csv`、`Select-Object` 或 `-split` |

## 文件检索与命令开销（硬性）

- **禁止 `Get-ChildItem -Recurse -Include <多个扩展名>`**：`-Include` 会先把每个目录的全部条目枚举出来，再逐项做通配匹配，在文件多的仓库里会慢到不可用；改用 `-Filter` 后是量级差异。
- **检索顺序**：① 先收窄到具体子目录（如 `assets\resource\image`、`debug\character-prep`）；② 用 `-Filter`（单个 pattern，直接下推到文件系统层）；③ 确实需要全仓库时才全扫，且仍然只用 `-Filter`。
- **排除目录靠 `-Path`，不靠事后过滤**：不要先把 `.cache`、`debug`、`node_modules` 枚举出来再用 `Where-Object { $_.FullName -notmatch ... }` 丢掉——那时开销已经付完了。
- **合并调用**：每次 `pwsh` 工具调用都是新进程，多个小检查应写进同一次命令；需要多次 `maafw-live` 实测时用 `maafw-live repl` 连一次复用，不要发 N 条一次性命令（每条都要重新起 node 并重连设备）。

## 调查与收敛

- **观测优先于溯源**：先用当前页面、一次识别回放或一次可复现的现场把结论定下来，再考虑读历史材料。可复现的现场等价于原件，不要求找到「当时那张图」。
- **要求落在属性上**：文档写「同像素空间、同界面状态」，不写「某个具体文件」。遇到「确认 X」先找最便宜的观测手段；手段不存在就问用户，不靠扩大调查范围替代。
- **证据三态**：已验证 / 同源未验证 / 未知。缺口写进交付说明与提交正文，不用更多调查去补一个本可复现的缺口。
- **上游源码先本地后联网**：需要查阅上游源码（如 MaaFramework、MXU）时，先找本仓库同级目录下的对应本地克隆（如 `..\MaaFramework`、`..\MXU`）；本地没有再从网上获取。
- **溯源材料有预算**：桌面截图、`~/.dsh` 会话记录、旧日志、`git stash` 只在结论无法由现场观测得出、且缺失会改变交付时读，每类最多一次；读完仍不能判定就标未知。
- **请求按交付物解读**：用户说「检查工作区」要的是输入清单、当前状态与缺口，不是溯源报告；「适配某活动」要的是模板、接线与回放分数，不是去找原始截图。

## 项目约定

- 与用户对话、生成文件内容时优先使用中文。
- 编写、检查或重写 commit 信息前必读[提交规范](docs/commit-spec.md)。中文 Conventional Commits 的标题、任务与活动 scope、正文字段、提交核验和对话收尾以该文件为准。
- 只提交本任务的变更，保留其他任务的暂存和工作区内容。提交后不自动 push，由用户决定何时推送。
- 本地化 JSON 的键序由 Prettier 及其排序插件统一维护。
- 界面任务顺序由 `assets/interface.json` 的 `import` 顺序决定（客户端按 import 逐个追加任务再按 `group` 归桶，桶内不二次排序），调整任务显示顺序时改 `import`，不要改 `tasks/*.json` 的书写顺序。
- 大活动和小活动的主题 i18n 显示名统一使用全大写；新增或调整主题时，同时检查 `LargeEventTheme` 和 `SmallEventTheme` 的往期主题是否保持一致。
- Go 测试从仓库根目录运行；Go module 位于 `agent\go-service`。
- 若本次修改涉及 Go 相关代码，则在会话收尾时自动重新构建 Go（`agent\go-service`），确保改动后的 Go Agent 已编译可用；未改动 Go 代码时不构建。
- `And` 的 `box_index` 通常不需要：默认取 `all_of[0]` 的识别框，要取哪个子识别的框就把它放到首位；只有确实需要非首项框、又不便调整顺序时才写 `box_index`。
- **`recognition` 中禁止嵌套 `recognition`**：`And` / `Or` 的 `all_of` / `any_of` 内不允许内联子 `recognition` 对象，如有需要一律另起独立节点并通过节点名引用。
- 审查 pipeline 名称时，要检查每个节点的实际职责，不只根据后缀判断。
- 对 OCR 添加 `threshold` 没有意义：OCR 节点不要写 `threshold`，阈值只对模板匹配 / 颜色匹配等识别有效。
- `on_error` 只用于明确失败后的处置，不能当作 `next` 的 else 分支。框架只在「命中节点动作失败」或「当前节点 `next` 列表整体超时」后才进入 `on_error`，进入即产生失败事件和 `on_error` 截图；正常分派、可选功能、常态重试应写进 `next`（顺序候选、自环 + `max_hit`）或 `[JumpBack]`。
- 项目框架默认按 `1280*720` 这个分辨率基准来算。用户传入更大图片并要提取内容、生成涉及 `roi` 的信息时，不用死板地先把图缩成 `1280*720`；只要最终识别结果和 `roi` 坐标都换算到 `1280*720` 坐标系即可，直接按比例缩放坐标往往更省事。

## Pipeline 与 Go 的分工

- MDA 同时使用 Pipeline 与 Go 两种语言实现任务，二者是互补关系，不是竞争关系。
- 简单逻辑用 Pipeline 实现，复杂逻辑用 Go 实现。
- 避免用 Pipeline 硬写复杂逻辑导致配置冗长、难以维护；也避免用 Go 实现简单逻辑，无端抬高维护成本。
- 一个任务同时包含 Pipeline 与 Go 是正常且合理的现象；涉及任务实现时，按此分工为每个环节选择最合适的语言。

### 基本识别交给 Pipeline，复杂业务交给 Go

参考 MaaEnd（`C:\Users\12042\Documents\GitHub\MaaEnd`）的项目实践：涉及 Go 的任务中，**基本识别一律由 Pipeline 声明式完成，Go 只负责更深层的业务逻辑**，这样更容易维护、调试面板更直观。

- **基本识别放 Pipeline**：模板定位、OCR、颜色确认（ColorMatch）、二次验证、区域偏移（`roi_offset`）、页面/弹窗确认等，都用 Pipeline JSON 声明。
    - 识别参数（ROI、模板、阈值、颜色区间、`count`、`roi_offset`、`expected`）应留在 Pipeline 中，不要在 Go 代码里硬编码。
    - 需要组合/二次验证时，优先用 Pipeline 的 `TemplateMatch` + `ColorMatch` + `And`/`Or` + `roi_offset` 表达；例如“模板匹配到槽位后，再确认匹配框内颜色数量达标”。
- **Go 只承载业务**：跨节点状态/快照、决策算法、路由、结果解释、数据聚合、需要动态计算或 Pipeline 无法表达的逻辑。
    - Go 复用 Pipeline 识别节点时使用 `ctx.RunRecognition("节点名", img)`，不要用 `ctx.RunRecognitionDirect` 在 Go 内硬编码识别参数。
    - 若某个识别必须动态计算 ROI，优先把可变的识别参数下沉到 Pipeline（如通过 `roi_offset`/锚点组合），实在无法表达时才允许在 Go 中计算。
- **审查原则**：
    - 审查 Go 代码时，若发现识别参数写在 Go 里，优先考虑挪回 Pipeline。
    - 审查 Pipeline 时，若发现复杂业务逻辑（状态机、决策、计算、跨节点聚合）硬写在 JSON，优先考虑挪到 Go。
    - 判断一个环节归属时，问“这是‘看到了什么/在哪里’，还是‘看到之后要做什么/怎么算’”：前者给 Pipeline，后者给 Go。

## Pipeline `desc` 与注释

- `desc` 是节点名片：只写一句话（≤ 24 字、单句、无 `。` `；`、逗号不超过 1 个），写“这是什么”；不写识别/动作类型、不写 ROI/阈值/坐标/字段名、不复述节点名。没有补充价值就省略，`desc` 是可选字段。
- 解释“为什么这么写 / 取值依据 / 和谁耦合 / 踩过什么坑”一律用 `//` 注释，**写在被说明那一行的行尾（同一行），不另起一行**；开头不要重复键名或键值（写 `"max_hit": 1, // 只点一次…`，不要写 `// max_hit 1：只点一次…`）。
- **注释不写具体坐标数值**：`//` 注释中不写具体像素坐标、ROI 数值或偏移数值（如 `[x,y,w,h]`、`y=90~190`、`(-80,-30)`），字段自身已给出数值；注释只说明几何语义、锚点关系或避让目的（如「只框顶部标题以排除底部同名按钮」「向左下补偿偏移到关卡主体」）。
- **注释不写识别实测数值；无充分理由不写 `threshold`**：`//` 注释中不记录模板匹配的实测分数，也不写 `ColorMatch` 的实测像素计数等单阈值实测数值（具体实测数据写入提交信息或 `docs/`）；注释只写**判断依据与过滤目的**（如过滤相似字符、区分启用/禁用底色、避免角标边缘误命中）。确实需要脱离默认阈值 `0.7` 单独填写 `threshold` 时，只说明为何不用默认阈值；若没有充分理由则直接删去 `threshold` 使用默认值。历史存量中未附理由的 `"threshold": 0.8` 等配置暂保留不动，后续新增或修改 `threshold` 时须补齐理由。
- 对象/数组整体说明写到容器内第一条可挂注释的行尾，数组整体说明写到该节点 `desc` 行尾——`"next": [ // …` 这种容器行尾注释会被 Prettier 抬成独立行。
- 用户可见文案写在 `assets/tasks/*.json` 的 `description`（配合 locale），不要用 pipeline `desc` 承担；PI 层不使用 `desc`。
- 规范全文见 [docs/pipeline-desc-and-comments.md](docs/pipeline-desc-and-comments.md)，护栏 `npm run check:desc`。

## Pipeline 实测、识别与稳定性

- **不尝试控制游戏**：目标进程若提权（`OpenProcess(PROCESS_QUERY_INFORMATION)` 被拒绝即属此类），普通会话的合成点击/按键不会生效，换控制器重试也没用。此时只做观测与离线实测（截图、`reco`、`crop`、`color`、OCR）；需要某个界面状态时请用户点一下，自己抓帧留证。
- **本机调试优先后台截图**：使用 `maafw-live` 连接本机 NIKKE 做观测调试时，优先用 `Win32-Window`（`screencap: Background`，如 `--project assets --controller Win32-Window --hwnd <hwnd> --no-pretask`），可在游戏不聚焦的情况下稳定截取 `1280×720` 画面，避免 `Win32-Front`（`ScreenDC`）抢占前台焦点。仅在 `Win32-Window` 连接或截屏异常时再尝试其他控制器（`Win32-Window-Background` 的 `PrintWindow` 曾出现 `post_connection status=4000`）。
- **识别方式按优先级选**：有文字的按钮用 OCR（如「全部使用」白/蓝两态都能识别，点文字有效）；通用图标先查 `Common/` 是否已有模板可复用（如 `Common/ConfirmWithFilledCircle.png`）；只有纯形状才做模板。
- **模板只裁元素本身**：分类图标只裁字形（如 24×20 白色字形），不要把角标红点、数量文字等动态覆盖裁进去——带角标的版本实机匹配只有 0.5 左右。单帧自匹配 1.0 不代表跨位置稳，同一模板换一列可能只剩 0.9，必须跨帧、跨位置、跨状态实测。
- **是否区分选中/未选中，先问它是否改变动作**：点击幂等就不需要状态分支；同一张未选中模板在选中态通常仍能高于默认阈值。若确需脱离默认阈值，只在行尾注释说明为何不用默认，不写实测分数；无充分理由不单独填 `threshold`。
- **延迟出现的界面用 `wait_freezes` 桥接**：`next` 每轮把每个候选各识别一次（间隔 `rate_limit`，默认 1s；总预算为当前节点 `timeout`，默认 20s），全部未命中按节点失败处理；因此每个 `next` 都需要一个必然命中的终止节点（`CommonEndTask`）。但 `DirectHit` 终止节点会**抢跑**：弹框/结算晚出现一次就被兜底拦走。凡是「点击后过一会儿才出现」的界面，都在点击节点上挂 `post_wait_freezes`（`time` 是要静止多久，`rate_limit` 是采样间隔，建议 200ms 以捕捉过渡帧）。实测：点「使用」→ 弹框约 0.3s；点弹框「使用」→ REWARD 约 1.1s；只等 200ms 会在过渡静止帧上提前返回。`wait_freezes` 失败不阻断流程（框架忽略返回值）。
- **页面遍历用 `[JumpBack]`**：照 `DailyRewards` 的形态——分发节点的 `next` 写 `[JumpBack]各页`，页入口节点 `max_hit: 1`，末尾 `CommonEndTask`。不要造「长链 + 指向下一分类的兜底」，也不要给每页加只做转发的包装节点；弹窗式流程（如领奖）放在产生它的节点 `next` 里，不在每页开头重复兜底。
- **调试看命中序列，不看任务成功**：`Tasker.Task.Succeeded` 只代表流程跑完。核对 `recognize_list reco hit` / `PipelineTask node done` 判断分支与跳过；`debug/vision/*_<reco_id>.jpg` 是识别失败帧，与 `debug/maafw.log` 时间戳对齐即可量出「点击 → 画面变化」的延迟。
- **方案整体作废时先回滚**：`git checkout` + `git rm` 回到干净起点再重写，别在旧结构上叠补丁；实测数据与日志时间点按[提交规范](docs/commit-spec.md#三正文)写入正文。
- `npx maa-tools check` 偶发要 1~2 分钟，放后台跑；改动后必过 `prettier --check` 与 `npm run check:desc`。
- **OCR 批量会并 ROI**：同一 `next` 列表里的 OCR 节点会被合并成一个 union ROI 跑一次再按节点切分。小字号文本（约 10px 级）在大 union 里容易漏检，结果也可能串到别的节点。计数类小字节点加 `only_rec: true`（源码里 `only_rec` 直接跳过批处理），或把大字号文本与小字数字拆到不同 `next` 列表；怀疑时用 `reco` 对比单 ROI 与 union ROI。
- **瞬态提示不要挂 `wait_freezes`**：提示条类 UI 存在时间很短；在点击节点上挂 `post_wait_freezes` 会等到提示消失、画面重新稳定才返回，之后再去查就永远查不到。做法是点击节点不等待，点完立刻在 `next` 里查提示节点。
- **动态页面不要挂 `wait_freezes`**：带 live2d 或循环动画的页面（大厅、主界面）永远等不到静止，会白等到超时（实测 16s 量级）。关闭弹窗返回这类场景的节点不要等待。
- **淡入的面板只等面板区域**：面板淡入期间模板分数可能只有 0.4 左右，直接识别会判 miss。这类「延迟出现且需要操作」的面板可以在点击节点挂 `post_wait_freezes`，`target` 指到面板 ROI，别等整屏。
- **分支优先用 UI 状态，不用 OCR 计数**：数量类数字小、位置随状态漂移、批量识别还会漏。改用「结算界面 / 提示文案 / 选择面板 / 关闭按钮」等真实 UI 状态驱动分支。
- **一次性步骤写成 `next` 链，可重入检查放列表**：`[JumpBack]` 的父列表每轮都会从头重识别，把「点选项」这类一次性动作放进列表会反复点同一步；只有「有就处理、没有就跳过」的检查适合放列表。
- **列表循环要自环兜底 + `max_hit`**：`CommonEndTask` 是 `DirectHit`，一轮全 miss 会立刻被它结束；循环流程用自环 + `max_hit` 限次重试，`max_hit` 也可用来表达「只做一次」（如切换类动作）。
- **偏移点击先收敛再偏移**：`target_offset` 叠加在识别框上，点击点会在结果矩形内随机取点（不一定在中心），框越大越容易打空；先把框收敛到中心（负宽高）再偏移，禁止硬编码绝对坐标。
- **只做最小修复，不过度兜底**：只针对日志或实测已证实的故障点做最小改动；不要为了给 `CommonClosePage`、`CommonGoBack` 等简单公共动作附带参数，而额外套 `And` 壳节点或造多层退出包装，也不要为未发生的假想分支堆砌额外哨兵与重试链，避免简单流程膨胀并掩盖真问题。确有实证需要确认回到上一页时，直接用 `["目标页哨兵", "[JumpBack]CommonGoBack"]` 这类轻量单节点即可。
- **勿用 `CommonEndTask` 放行未关闭页面**：在弹层或子页流程 `next` 末尾用 `CommonEndTask` 兜底（如「关不了也结束」）会在关闭失效时带着脏界面直接弹栈，导致后续任务误在错误页面起步并消耗唯一一次 `max_hit`。需要保证退出干净的子流程，收尾兜底优先用 `CommonReturnHall` 而非静默 `CommonEndTask`。

## 活动主题「当前活动」路由

### 机制

- `LargeEventTheme` 和 `SmallEventTheme` 的首个 case 固定为 `CurrentEvent`（显示名「当前活动」），并且是该选项的 `default_case`。
- 客户端把用户选中的 case 名写进 `config\maa_pi_config.json`，且存的是**当时选的具体 case 名**（真实样例：`"SmallEventTheme": "GreatVillainUnion"`）。框架按 `case.name == 配置值` 精确查找，命中则应用该 case 的 override，未命中则 `LogWarn` 后跳过。由此推出两条重要结论：
    - 只改 `default_case` 只影响**新用户**与**未配置过的用户**；已配置的老用户配置里存的是具体 case 名，不会因 `default_case` 改动而变化。
    - 选了 `CurrentEvent` 的用户配置里存的是字符串 `"CurrentEvent"`，该 case 永久存在，因此会随 base 自动跟随最新活动——这是「当前活动」机制成立的根本原因。
- `CurrentEvent` **不携带 `pipeline_override`**。它靠 resource 侧 base 模板和路由指向最新主题来工作，用户选它即可在下次更新后自动跟随，无需重写。
- `CurrentEvent` 不是主题名，locale 显示名用「当前活动」/ `Current Event`，不适用全大写约定；同时在 `zh_cn`、`en_us` 中补上 `option.{LargeEventTheme,SmallEventTheme}.CurrentEvent` 与对应 `.description`。

### base 节点承载最新主题

- base 模板节点承载最新主题，并加注释 `//当前活动，随最新主题更新`：
    - 大活动：`LargeEventEnterMainPage`、`LargeEventClickStoryStage`、`LargeEventClickStoryStageRepeatable`。
    - 小活动：`SmallEventEnterMainPage`、`SmallEventClickStage`、`SmallEventClickStageRepeatable`（当最新主题复用共用扫荡节点时）。
- **小活动扫荡按「默认共用节点 + 特例主题进 `Themes/`」双轨维护**：
    - 常规主题（无特殊偏移或无需按难度/Story 拆分动作）：复用共用节点 `SmallEventClickStageRepeatable`（**禁止在共用节点写 `target_offset`**），主题 case 仅覆盖 `SmallEventClickStageRepeatable.recognition.param.template` 并显式声明 `SmallEventEventStageQuickBattleFlow.next` 为 `["SmallEventClickStageRepeatable", "SmallEventGoBack"]`；禁止在 `Themes/` 为常规主题新建纯样板文件。
    - 特例主题（需要专属 `target_offset` 或按难度/Story 拆分点击动作）：在 `assets/resource/pipeline/Event/SmallEvent/Themes/{CaseName}.json` 声明 `SmallEvent{CaseName}ClickStage...Repeatable` 节点，并将 `SmallEventEventStageQuickBattleFlow.next` 完整覆盖为 `[...主题节点, "SmallEventGoBack"]`。
    - `SmallEventEventStageQuickBattleFlow` 是无识别、无点击动作的纯路由节点，`CurrentEvent` 和 `Other` 均无 override，保持跟随 base 的既有行为。
    - 相同点击策略的模板可以合并；偏移不同就拆入 `Themes/` 点击节点，无需复制共用战斗/扫荡业务流程。
    - `LittleWitchTrick` Normal 使用 `[-80, -30, 0, 0]`，Hard 使用独立节点的 `[-40, 45, 0, 0]`。后者根据 Hard 糖果位于南瓜右上侧的截图定位，移向左下关卡主体；截图离线回放不代替实机点击后的页面验收。
    - 新增特例主题只新增自己的点击节点并切换路由，旧主题节点与共用节点保持原样。共用扫荡路由与共用扫荡节点均不承载主题偏移，也无需给其他主题逐个写归零补丁。
    - 点击节点保留 `order_by: Vertical`、`index: -1`、`post_wait_freezes: 500`，点击后接 `SmallEventEventStageBattlePage` / `SmallEventGoBack`，不恢复历史的 `max_hit: 1` 或 `[JumpBack]` 点击流程。
- 大活动各具体主题显式覆盖 `LargeEventEventStageQuickBattleFlow.next`，末尾固定为 `LargeEventClickStoryStageRepeatable`、`LargeEventGoBack`。需要偏移的模板从共用节点移到 `LargeEvent/Themes/{CaseName}.json`，专属点击节点排在共用节点之前。详见[大活动扫荡和小游戏](docs/event-theme-routing.md#大活动扫荡和小游戏)。
- 大活动小游戏路由 `LargeEventMiniGame` 的 base 指向最新主题小游戏入口并接 `CommonEndTask`；无小游戏时为 `["CommonEndTask"]`。
- 识别与动作参数的 override 仍按字段继承，换模板不会自动清除偏移。`SmallEventEnterMainPage` / `LargeEventEnterMainPage` 的 `[30, 0, 0, 0]` 属全主题通用入口调参，继续保留在 base。主题专属动作配置应集中在主题节点，避免放入共用节点后要求所有主题反向归零。
- **`CurrentEvent` 与小游戏机制**：`CurrentEvent` **不携带 `pipeline_override`**，因此当前活动是否跑小游戏**100% 依赖 base 节点的 `LargeEventMiniGame`**！
- **防止往期主题静默继承小游戏**：因为 base 节点的 `LargeEventMiniGame` 承载了最新主题的小游戏，**所有往期主题 case（包括不支持小游戏的主题如 `StarAnis`、`Other`）必须在各自的 `pipeline_override` 中全量覆盖 `LargeEventMiniGame`**（有小游戏的覆写为自己的小游戏入口+`CommonEndTask`，无小游戏的覆写为 `["CommonEndTask"]`）。漏覆写会导致回选老活动时误跑当前活动的小游戏。
- `LargeEventEnterMission` 是**中性红点检测**（`Common/RedDot.png` + `Common/RedDotSP.png`），不是主题模板节点，**不要改动**。
- `LargeEventMissionClaimed` 是**颜色阈值特例节点**（base 灰白 `[190,190,190]`~~`[219,219,219]`，`ArkRanger` 覆盖为蓝紫 `[15,25,55]`~~`[35,35,65]`）。它**不纳入 base 承载范围**，保持 base 原值；只有需要特例的主题才在自己的 case 里覆盖。

### 适配新主题的操作顺序

1. 为新主题写好完整 case：大活动覆盖三个模板节点、扫荡路由与 `LargeEventMiniGame`；小活动覆盖 `SmallEventEnterMainPage`、`SmallEventClickStage`，并按主题是否需要专属偏移/拆分选择扫荡接线：
    - 常规主题：直接覆盖 `SmallEventClickStageRepeatable.recognition.param.template`，并将 `SmallEventEventStageQuickBattleFlow.next` 设为 `["SmallEventClickStageRepeatable", "SmallEventGoBack"]`，不在 `Themes/` 新建文件。
    - 特例主题（不同难度/Story 需独立 `target_offset` 或拆分点击节点）：先在 `Themes/{CaseName}.json` 声明独立点击节点（不同难度偏移不同时拆节点分别测量），再将完整节点列表加 `SmallEventGoBack` 写入 `SmallEventEventStageQuickBattleFlow.next`。
2. 更新 base 的当前主题：大活动更新三个模板、扫荡路由及小游戏路由；小活动更新 `SmallEventEnterMainPage`、`SmallEventClickStage` 及 `SmallEventEventStageQuickBattleFlow.next`（当前主题为常规主题时同步更新 `SmallEventClickStageRepeatable` 的模板）。
3. `CurrentEvent` **不动**：它没有 override，base 一改就自动跟随。
4. 往期主题 case 的 `pipeline_override` 一律保留不动，供用户显式回选仍在开放的老活动。
5. 跑 `npm run test:theme`、`npm run check:theme`，并执行相关框架离线回放与资源/schema 校验。
6. **本次适配是否下架或重命名了某个往期主题 case？** 若是，见下节「用户影响与提示话术」，需要在更新说明里提示这批用户重选主题；若否，不要发提示。

### 用户影响与提示话术

改动前先判断自己属于哪种情况——框架在 `Configurator.cpp:447-468` 按 `case.name == 配置里的值` 查找，找不到就 `LogWarn` 后跳过该 option 的全部 override：

| 用户配置里存的值                                   | 改 base 后的行为                                            | 是否要提示                 |
| -------------------------------------------------- | ----------------------------------------------------------- | -------------------------- |
| 某个**仍在的**具体主题名（如 `GreatVillainUnion`） | case 命中，override 照常应用，行为与改动前完全一致          | 不需要，无感               |
| `CurrentEvent`                                     | case 命中，`pipeline_override` 为空 → 落到 base = 最新主题  | 不需要，**这就是自动跟随** |
| **已下架主题**的名字                               | `case not found` → 跳过全部 override → 落到 base = 最新主题 | **需要，用户需重选主题**   |

- 大多数用户存的是**具体主题名**（真实配置样例：`"SmallEventTheme": "GreatVillainUnion"`），因此改 base **不会打扰他们**，不要过度提示。
- 只有「往期主题 case 被删除 / 重命名」才会让用户失配。此时该用户想打的老活动已识别不到，必须重选。
- 提示时给可操作的信息，不要只丢结论。建议话术：

    > 本次更新下架了往期主题活动 XXX，若你在「活动主题」中选的是它，请在任务设置里重新选择当前开放的主题（或直接选「当前活动」以后自动跟随）。

- 反过来说：**适配新主题本身不需要任何提示**。只有「操作顺序」第 6 步确认删了 case 才提示，避免每次更新都发无用公告。
- `case not found` 的降级是"吃 base"而非报错崩溃，所以用户侧表现为"识别不到关卡"而非程序异常，缺少日志的用户很难自己定位——这正是必须主动提示的原因。

### 护栏：`npm run check:theme`

`scripts/check-theme-sync.mjs` 自动守住四条不变量，违规时退出码 1：

- **断言 A**：`CurrentEvent` 不得携带非空 `pipeline_override`（否则自动跟随失效）。
- **断言 B**：所有往期主题 case 必须逐个覆盖同一批模板类节点。漏覆盖的主题在 base 换新后会**静默继承新主题模板**，导致回选老活动时永远匹配不上且不报错——这正是护栏存在的意义。
- **断言 C**：所有往期主题 case（含 `Other`）必须显式覆盖 `LargeEventMiniGame` 的 `next` 数组。漏覆盖的主题会**静默继承最新主题的小游戏**，导致在老活动中误识别当前小游戏。
- **断言 D**：大小活动的共用扫荡节点禁止携带 `target_offset`，具体主题必须完整声明扫荡路由。大活动将专属节点排在共用节点之前，不能重复挂载模板。小活动的两种路由不得混用。其余检查见[活动主题路由与点击参数隔离](docs/event-theme-routing.md)。

新增大小活动特例主题时，按 case 名命名 `Themes/{CaseName}.json`，护栏自动发现其中节点；常规主题直接复用共用节点即可。公共模板节点或大活动小游戏路由集合变化时，再更新脚本的对应清单。`npm run test:theme` 覆盖换主题漏改路由、共用节点误加偏移、纯样板文件及 Normal/Hard 偏移混用等回归。

## 大型小活动适配

### 先判断：这个 SmallEvent 主题有没有 Story

小活动分两类，**命名体系完全不同**，适配前先确认属于哪一类：

| 类型                          | 判断依据                                  | 命名体系                                                                                 | 实例                                            |
| ----------------------------- | ----------------------------------------- | ---------------------------------------------------------------------------------------- | ----------------------------------------------- |
| **无 Story** 的普通小活动     | 活动主页没有 STORY I / STORY II 切换按钮  | `{Theme}StageNormal.png` / `{Theme}StageHard.png`                                        | `BitterSpice`、`BSideIdol`、`GreatVillainUnion` |
| **有 Story** 的特殊大型小活动 | 活动主页有独立按钮切换 STORY I / STORY II | `{Theme}Story1Stage.png` / `{Theme}Story2StageNormal.png` / `{Theme}Story2StageHard.png` | `ProjectMatis`                                  |

- **不要把 `Story1` / `Story2` 用在没有 Story 的小活动上。** `GreatVillainUnion` 曾误用这套前缀（`Story1Stage` / `Story2StageHard`），已被纠正为 `StageNormal` / `StageHard`。
- 判据是**活动主页有没有 Story 切换按钮**，不是"有没有两批关卡"。普通小活动也可能有多个关卡，但那是同一 Story 下的关卡序号（`1-01`、`1-02`…），不是 Story。
- `Normal` / `Hard` 指**难度模式**。同一模式下 EVENT 可点击标记的外观不同（颜色、字号、装饰），因此两种模式各自需要独立模板。Repeatable（扫荡按钮）同理，两种模式各一张。

### Story 切换与覆盖

- 有 Story 的活动，不适配 Story 切换按钮。Story 2 开放后，活动页面会自动切换到 Story 2，无需 Pipeline 额外点击；不要照搬 `LargeEvent` 的 Story 优先级或 Story 入口切换流程。
- 有 Story 时，关卡模板必须按实际 Story 语义命名。Story 1 使用 `{Theme}Story1Stage.png` 和 `{Theme}Story1StageRepeatable.png`；Story 2 普通难度使用 `{Theme}Story2StageNormal.png` 和 `{Theme}Story2StageNormalRepeatable.png`。不要用 `SP` 代指 Story 2。
- 将 Story 1、Story 2 普通关卡模板加入 `SmallEventClickStage` 的主题覆盖；扫荡模板通常直接覆盖共用节点 `SmallEventClickStageRepeatable`，仅当点击策略或偏移不同时才拆到 `Themes/{CaseName}.json` 的主题节点中，由 `SmallEventEventStageQuickBattleFlow` 路由识别并接回统一流程。
- Story 2 Hard 未开放时，不添加 `{Theme}Story2StageHard*` 模板或配置；开放后再根据实际素材适配。

### 关卡已全清（CLEAR）时截不到 EVENT

- **Normal / Hard 关卡全部 CLEAR 后，关卡行显示 `CLEAR` 而不是 `EVENT`，此时无法截到该模式的 EVENT 模板。**
- 判断图层归属时不要因为"截图里没有 EVENT"就断定模板作废。更可靠的方式是**用该模板对截图做模板匹配**：若在 ROI 内找不到高分命中（如 < 0.5），才可疑；若截图上该模式已全 CLEAR，属于正常现象。
- 需要补某模式的模板时，必须在该模式**仍有未 CLEAR 关卡**的状态下截图。
