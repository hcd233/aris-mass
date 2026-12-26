# Web Frontend

管理后台前端（`web/`，Next.js 静态导出 + Tailwind v4 + shadcn/ui）。本文件是前端领域的词汇表（glossary），只定义术语，不含实现细节。后端领域术语见根目录 `CONTEXT.md`。

## i18n & Layout Stability（国际化与布局稳定性）

**Locale（语言区域）**:
当前激活的 UI 语言，取值 `en` / `zh` / `ja`。首次访问按浏览器语言探测，之后持久化在 `localStorage("locale")`。反映到 `<html lang>` 上，是所有 per-locale 行为的单一事实来源。
_Avoid_: language, lang code

**Switch Flicker（切换闪烁）**:
用户主动切换语言时感知到的布局跳变。根因是元素盒模型尺寸随翻译变化（字号缩放、标签长短、滚动条出没、`auto` 网格列伸缩），而非文字内容本身替换。本工作的目标是消除它。
_Avoid_: language flash, transition glitch

**Locale-Stable（语言切换稳定）**:
一个组件在激活 Locale 改变时宽高均不变的属性。是本工作对每个结构性组件的追求目标。
_Avoid_: i18n-safe, translation-proof

**Rigid Element（刚性元素）**:
交互类 UI 骨架元素（动作按钮、徽章、分页触发器等），其宽度按分类预留，跨语言不位移。侧边栏导航项不属此类（侧边栏容器本身定宽）。
_Avoid_: fixed element, locked component

**Elastic Element（弹性元素）**:
承载自然语言文本的块（描述、对话框正文、表格描述列等），随翻译长度自由换行；其高度由布局规则稳定，关键内容永不截断。
_Avoid_: fluid element, auto-size block

**Category Reserve（分类预留）**:
按组件类别统一预留最小尺寸（如「主操作按钮」「徽章」各一档 `min-w`）。是 Label Reserve 之外的兜底：保证短标签也不会窄到难点。
_Avoid_: per-key reservation, dynamic min-width

**Label Reserve（标签预留）**:
按钮、徽章的文字标签按「三种语言里最长的译文」占宽：所有译文叠在同一格、只显示当前语言，切换语言时元素宽度不变。共享同一译文的 key 并为一组，组内预留同一宽度。插值拼接出的文本（如「38 条消息」）查不到译文，不受保护。代价是短译文语言下标签两侧留白。
_Avoid_: max-width label, ghost text

**Preference Sweep（偏好切换过渡）**
切换语言或主题时，Liquid Glass Sweep 从触发控件中心展开，未指定位置时从视口中心展开。偏好切换走完整 Wave：拍新旧页面快照，波前经过时对页面做透镜折射与渐进模糊，并保留波色/边缘/粒子层；主题切换会跳过换肤触发的入场动画重放。布局继续满足 Locale-Stable，避免新旧快照错位。系统限制动效或浏览器无法播放时直接应用偏好；连续切换时按最近一次选择计算目标。只有偏好过渡可以相互替换，已确认的导航继续执行。

**Text Floor（字号下限）**:
全站任何文字不小于 11px：密集数据标签（表头、环比、坐标轴）用 11px，正文与说明不小于 12px。三种语言共用同一套字号，不按语言缩放（缩放会让切换语言时整页重排）。
_Avoid_: min font size, readable size

**Layout-Pattern Height Fix（布局高度约定）**:
按布局类型分别约束高度：表格表头不换行 + 单行单元格截断带提示；卡片网格等高 + 描述限两行；对话框正文按最长语言的行数预留最小高度。自由描述文本不受约束。
_Avoid_: row lock, height freeze

**Table Fit（表格列宽自适应）**:
列多的表格不再靠横向滚动看全内容，而是把列宽按预算固定、单元格内容收在自己的列内。开启后主列吃掉剩余空间，其余列宽由声明值决定。
_Avoid_: responsive table, auto-width table

**Column Budget（列宽预算）**:
一张 `Table fit` 表所有列宽声明之和必须小于容器可用宽度，否则 fixed 布局会溢出成横向滚动。时间戳一类不可截断的等宽内容按实测宽度给足（不足会被静默裁掉），可截断内容一律配 Tooltip。含固定尺寸按钮的操作列也按实测给足：行内 flex 右对齐时溢出从左侧裁掉，`scrollWidth` 检测不到，表现为最左按钮整颗消失。
_Avoid_: column width, col size

**Header Budget（表头预算）**:
`Table fit` 的声明列宽必须覆盖「三种语言里最宽的表头文字 + 排序图标 + 内边距」。`fit` 只裁单元格、不裁表头，宽度不足时表头会压到相邻列而不是出现省略号。固定列宽的表头不要用 `Button` 包裸字符串——`LocaleStableText` 会按全语言最宽译文（含共享译文的其它 key）预留，窄列必溢出。
_Avoid_: head width, column label width

**Progressive Columns（渐进显示列）**:
面板或表格宽度不够放下所有列时，不压缩主列，而是按优先级逐列隐藏次要列（容器查询驱动）；宽度变大再逐列展开。保证主列始终有足够可见宽度。仪表盘的 Endpoint / Top 排行两张表、会话记录、模型调用审计都采用；阈值是容器可用宽度，不是视口宽度。
_Avoid_: responsive columns, column hiding

## Mobile（移动端适配）

**Touch Fallback（触屏兜底）**:
只在悬停（或精确指针）下成立的交互，在粗指针设备上的替代呈现。典型是「默认隐藏、悬停显示」的操作按钮在触屏上改为常显。按指针类型（`pointer: coarse`）判定，不按视口宽度判定——平板是宽屏触屏。
_Avoid_: mobile mode, touch version

**Phone Content Width（手机内容宽度）**:
最小支持视口（360）去掉页面左右内边距后的可用宽度，取整为 320px。手机上生效的定宽、最小宽度、定长网格轨道都不得超过它。
_Avoid_: mobile breakpoint, min viewport

## Navigation（导航）

**Command Palette（页面跳转面板）**:
`⌘K` / `Ctrl+K`（或侧栏搜索按钮、移动端顶栏图标）打开的页面搜索框，按标题、路径、分组名过滤，回车跳转。与侧栏共用同一份导航配置，按当前身份裁剪；demo 账户未开放的模块不会出现。
_Avoid_: spotlight, quick switcher, global search

**Pinned Group（置顶分组）**:
导航配置里不可折叠、没有组头的分组，条目直接铺在导航顶层。仪表盘是唯一成员，避免「只有一项的分组还要多点一次」。
_Avoid_: single-item group, top-level item

**Break Hint（断行提示）**:
文案里用 U+200B（零宽空格）显式标出的允许断行位置。逐字入场标题（SplitText）在有提示时，中日文连续文字只在提示处断行；没有空格的 CJK 无法可靠分词，所以由文案作者决定。
_Avoid_: soft hyphen, wbr

## Session Detail（会话详情）

**Question Index（提问目录）**:
按会话顺序列出每次用户提问的短文本及其在完整消息序列中的位置。相同内容重复出现时各有独立位置；助手回复和工具结果不属于提问目录。目录可用于预览和跳转，不代表正文已经加载。

## Dataset Page（训练数据页）

**Dataset Workbench（数据集工作台）**:
Dataset 页面的心智模型：筛选条件就是一个查询，结果实时可见，主操作始终在手边。没有步骤、没有向导——改任何条件，结果栏与样本检查器原地刷新。设计见 `docs/superpowers/specs/2026-11-09-dataset-workbench-design.md`。
_Avoid_: wizard, stepper, filter-explore-export flow

**Recipe（配方）**:
决定导出哪些会话的条件组合：时间范围（页头）、质量门槛、模型。配方变化即视为一个新查询，样本位置归零、已下载提示收起。
_Avoid_: filter form, export config

**Result Bar（结果栏）**:
吸顶的当前配方结果：匹配会话数、消息数、平均每段消息数、带工具占比，以及导出按钮。是页面上唯一展示「当前结果」的地方；导出在这里原地进行（进度线、取消、完成后的文件名）。
_Avoid_: export confirmation panel, summary card

**Quality Histogram（质量直方图）**:
质量门槛的选择器本身：未评分与 1–5 分六根柱，点第 k 根即保留 k 分及以上，点未评分即不限。计数遵循分面计数（不应用评分阈值），阈值以下的柱变淡。
_Avoid_: score slider, score distribution

**Sample Inspector（样本检查器）**:
逐段翻看匹配会话的阅读面，首屏即打开。默认按 ShareGPT 原字段（`from` 原值作角色名）渲染，同一回合的并行 `function_calls` 按原顺序和编号展示，兼容单条 `function_call`。可切到原始 JSON 行；支持上一段 / 下一段 / 随机。
_Avoid_: format preview, preview toggle

## Models Page（模型管理页）

**Model Alias（模型别名）**:
模型对外暴露的本地别名，客户端请求时作为 model 参数传入（如 `gpt-4o`）。同一 alias 可关联多个 endpoint 做负载均衡。
_Avoid_: exposed name, local model name

**Model ID（业务模型 ID）**:
模型在网关内唯一的业务标识（默认等于 alias，可更新），用于审计/会话等模块引用模型，区别于数据库主键 `id`。
_Avoid_: model key, business id

**Upstream Model（上游模型名）**:
转发到上游 Endpoint 时真正发送的模型名（如 `gpt-4o-2024-08-06`），区别于对外 Alias。前端字段 `upstreamModel` / 数据库列 `upstream_model`（旧名 `model`/`modelName`，2026-08 统一命名）。
_Avoid_: model name, upstream alias

## Theme（主题皮肤）

**Theme（主题皮肤）**:
整套视觉皮肤的命名集合，取值 `anthropic`（默认，暖纸色）| `moonshot`（纯黑深色）。持久化于 `localStorage("theme")`，由根布局内联脚本在 hydration 前反映到 `<html data-theme>`，是所有 per-theme 行为的单一事实来源。与明暗模式正交：moonshot 主题不受 `.dark` class 影响。页面背景使用各主题的纯色 `--background`；整页根容器携带 `page-surface` 标记类并保持透明，以透出 body 背景；小组件不携带。
_Avoid_: color scheme, dark mode toggle

## Pricing & Cost（定价与成本）

**PricingEditor（定价规则编辑器）**:
定价弹窗的正文：与「编辑模型配置」平级的「定价」操作打开，保存时 PATCH `model` **只发 `pricing` 字段**（其余字段缺省 = 不修改，不会用行内旧快照覆盖并发的规格编辑）。内容为「启用计价」开关（关 = 未计价，币种固定 USD）+ 规则行列表（时段窗口组、上下文区间、四价），行可增删与上下移（数组顺序 = 匹配优先级），无条件默认规则行标注「默认」。「从 models.dev 获取定价」只接受带来源的 v2 标准文本完整报价，成功后整体替换草稿并开启计价。不能准确表示的条件价、缺价和错误响应均保留现有规则并内联提示；30m/12h 留空回落、显式 0 免费。
_Avoid_: price form, billing editor, pricing collapse card

**PricingInline（定价列）**:
Upstream 列表新增的定价列（分组/平铺两视图、桌面与移动端共用同一组件）：已计价显示代表档的输入/输出单价（`$1 / $5`，多档时追加 `+N`），悬停 Tooltip 展开各档位与单价；未计价显示占位 `—`（恒定短占位不加 tooltip）。「代表档」取无条件默认规则，没有时退化为首条规则。
_Avoid_: price column, cost column (那是审计费用列)

**SpecFetch（规格导入按钮）**:
模型弹窗「从 models.dev 获取规格」按钮：上游真名为空或请求进行中时禁用，按同一渠道更新上下文、最大输出、输入模态与推理档位，specIssues 列出的字段保持不变；合法空档位清除旧值。两类预填均显示来源，编辑、换目标、关闭或身份复核暂停后抛弃旧响应，恢复后允许重新获取。命中结果缺 `text` 时补上——text 是保存校验的必选模态。与「从 models.dev 获取定价」是两个独立按钮（分属两个弹窗），触发均为显式点击。
_Avoid_: autofill, debounce prefill, dirty tracking

**Cache Cost Snapshot（缓存费用详情）**:
调用审计详情弹窗中的缓存与费用区块：净输入、缓存读、缓存写入（可展开 30m/12h 或 5m/1h 分档）与输出四项 Token 及费用拆分、合计、无缓存基准、净节省与可信度徽标。旧记录只展示实际存在的字段，未计价显示 `—`；净节省为负时使用警示色。

**Cost Column（费用列）**:
审计列表的单次调用估算费用列（`formatCost` 渲染，`—` 表示未计价）。金额 wire 为展示单位浮点 + 币种，微单位只在后端与 DB。
_Avoid_: price column

**Cache Savings（缓存成本分析）**:
「模型调用审计」默认显示「调用记录」。切到「缓存成本分析」时，按币种展示无缓存基准、实际输入费用（净输入加缓存读写）、净节省、节省率与覆盖率。默认按模型分组，可切到端点。明细中的缓存命中率按可比样本的缓存读取 Token 总量除以总输入 Token（净输入、缓存读取与写入之和），无输入时显示 `—`。只展示已计价且有可比样本的币种和明细，保留零费用与零节省的记录。净节省升序优先显示额外开销。币种覆盖率仍以该币种的全部成功请求为分母。

**Dashboard Cost Card（本期成本卡）**:
仪表盘的费用指标，概览所选周期的费用、环比与趋势。
_Avoid_: spending card

**Token Layer（Token 四维）**:
Dashboard Token 吞吐量图使用的审计口径：输入（净输入，已扣除缓存读取）、输出、缓存读取、缓存写入四个互斥维度；图面直接堆叠原值，禁止二次扣减，头部显示区间总量。
_Avoid_: prompt tokens, total tokens

**Uptime Strip（可用性状态条）**:
Dashboard 可用性面板的色块条：把选中区间等分为固定数量的桶（由 `GET /stats/dashboard/overview` 的 `uptimeBuckets` 查询参数指定，前端固定 32），按失败率分档着色，悬停看单桶请求数、成功率与失败拆分。桶数不随图表时间序列粒度变化：后端用 `date_bin` 按区间等分并补齐无请求的桶，前端不再二次合并。
_Avoid_: availability table, uptime heatmap

**formatCost（金额格式化）**:
金额展示统一入口：去尾零、小数位上限 6，规避浮点尾差直出（`0.30000000000000004`）；null/undefined 渲染 `—`。
_Avoid_: money format

## Records & Analysis（记录与分析）

**分析页签**
分析按需查询，打开时固定时间区间。模型调用审计的两个页签共用时间选择，缓存成本分析不使用调用记录中的搜索和筛选条件。返回记录时保留原筛选，时间范围有变化才回到第一页。

**Harness Evaluation（Harness 分析）**:
「网关配置」下的 Harness 对管理员默认显示「匹配规则」，可切换到「Harness 分析」。普通用户直接查看自己的分析，不加载规则。演示账号不可访问。时间选择只在分析中出现，默认最近 7 天。分析按完整会话的首轮客户端比较调用行为与回传完整性。回传数量不符、等量编号不符是互斥的记录质量指标，不能据此判断工具是否执行成功。无分母显示 `—`。

## Dashboard（仪表盘）

**Ranking Metric（排行指标）**:
Top 排行取前 N 名与排列顺序所依据的指标，取值 `cost`（已计价费用，默认）或 `requests`（请求数），均降序。它决定榜单集合本身——后端按该指标全量排序后再截断（`sortBy` 查询参数），不是对费用前 N 名做二次重排。
_Avoid_: sort direction, order by column

**Share Metric（占比口径）**:
Top 排行占比列的口径，与 Ranking Metric 相互独立：`cost` 用 `costShare`（费用占比），`requests` 用 `requestShare`（次数占比），两者都由后端按全量合计计算。
_Avoid_: percentage mode, ratio type

## Numeric Display（数值展示）

**Compact Token Count（token 量级缩写）**:
token 数值（输入/输出/缓存读/缓存写、上下文窗口、最大输出、吞吐图坐标轴与 tooltip）的统一入口 `formatTokenCount`：≥1000 起缩写为 `K`/`M`/`B`，最多 1 位小数并省略尾零（`1.5K`、`1M`、`1.2B`），四舍五入满千自动进一级（`999_960 → 1M`，不会出现 `1000K`）。表格与徽标只显示缩写，精确值收进 Tooltip 或详情面板。
_Avoid_: token abbreviation, K suffix, compact tokens

**formatInteger（计数格式化）**:
计数类数值（总数、分页 total、分布统计、token 精确值）的统一入口：固定 en-US 千分位分组，空值渲染 `—`。固定 locale 保证 SSR/hydration 一致，切换语言时数字宽度不抖动。
_Avoid_: thousands separator, number format

**formatDurationMs（时长格式化）**:
时长（首字延迟、流式时长、cron 耗时、Playground 轮次耗时）的统一入口：<1s 显示 `850ms`，≥1s 换算成 `1.3s`（最多 2 位小数、省略尾零）。
_Avoid_: latency format, ms format

**formatDecimal（小数格式化）**:
非计数的小数（速率、占比、CPU/内存等运行时指标）的统一入口：千分位 + 最多 N 位小数（默认 2）。
_Avoid_: float format

## Playground（模型调试台）

**Playground Session（调试会话）**:
Playground 页的本地多会话单元（localStorage `playground.sessions.v1`，上限 50 淘汰最旧）。调试流量走后端 `SkipStore` 不沉淀会话数据集，会话仅存在浏览器本地。
_Avoid_: chat session, local chat

**Turn Meta（轮次元信息）**:
跟随 assistant 消息持久化的调试指标：usage（输入/输出/缓存 tokens）、首字延迟、总耗时、估算费用、请求体快照、中断/错误标记。指标行折叠展示。
_Avoid_: message metadata, debug info

**估算费用（Estimated Cost）**:
按模型 pricing 的「无条件默认规则（代表档）」估算的单轮费用：`(prompt−cached)×input + cached×cacheRead + completion×output`，单价每 1M tokens。不做时段/上下文区间匹配，精确值以审计为准。
_Avoid_: cost, billing amount

## Refresh（刷新）

**Auto Refresh（自动刷新）**:
Dashboard / Monitor 页头的刷新按钮（`components/shared/auto-refresh-button.tsx`）：主按钮立即刷新，图标外圈的倒计时环转满即自动刷新，右侧菜单选「关闭」或频率档位。间隔持久化在 `localStorage`（`dashboard.autoRefreshMs` 默认关闭、`monitor.autoRefreshMs` 默认 5s），`0` 表示关闭。标签页隐藏时停表，回到前台立即补一次。
_Avoid_: polling, live update

**Refresh Tween（刷新补间）**:
同一视图内刷新时，只让真正变化的部分动：数据先与上一份做结构共享（`lib/structural-share.ts`），内容不变则引用不变、图表完全静止；变化的图表按 `time` 配对新旧点位过渡（新点滑入、过期点滑出）。切换时间范围属于「换视图」，图表以 scope 作 key 整图重新入场。
_Avoid_: re-render animation, chart replay

## Motion（动效）

**Motion World（动效世界）**:
一个主题的完整动效人格，含 token、组件语法、组件交互与签名时刻。anthropic → `atelier`（纸与墨），moonshot → `lunar`（月光与引力）；两者页面背景都保持各自的纯色 `--background`。
_Avoid_: animation theme, motion skin

**Motion Tier（动效档位）**:
`immersive | lite | still`，反映到 `<html data-motion-tier>`，是动效强度的单一事实来源。首帧前由内联脚本判定。运行时若浏览器报告减少动态效果、省流量或主指针类型变化，重新计算档位。减少动态效果优先切换到 `still`，省流量、低配或粗指针使用 `lite`。页面背景始终是主题纯色。
_Avoid_: animation level, quality setting

**Liquid Glass（液态玻璃）**
两个主题共用 Sweep 和筛选值建议下拉框的 GlassPopup，其他局部玻璃效果用于 Moonshot。首屏保留原生控件，动效允许时按需加载渲染器。仅因粗指针进入轻量档时保留控件反馈，页面仍为轻量档。省流量、低配、减少动态效果、强制颜色、减少透明度或缺少 WebGL2 时关闭玻璃绘制，控件仍可操作。

**Interaction Layer（交互委托层）**:
根布局挂载一次的文档级指针监听（`components/motion/interaction-layer.tsx`），按 `data-slot` / `data-variant` / `data-interactive` / `data-magnetic` 命中目标并写 CSS 变量，驱动磁吸按钮、卡片倾斜与边缘光、点击冲击波。业务组件不需要任何接线。
_Avoid_: hover handler, mouse tracker

**Motion Grammar（动效语法层）**:
`src/styles/motion-anthropic.css` / `motion-moonshot.css` 中按 `[data-theme]` 定义的 token 与组件动效（页面进场、弹层进出场、按钮按压、卡片、表格、Toast、骨架、Switch、焦点环，以及勾选 / 取消、分段滑块、按钮状态切换这类 State Switch）。业务页面零改动继承；`--animate-page` / `--animate-rise` / `--animate-scale-in` 由各世界覆写。
_Avoid_: animation css, theme animations

**Signature Moment（签名时刻）**:
为单个高光场景专门编排的动效序列（主题转场、登录页、Dashboard、侧栏指示器、Playground 流式输出）。
_Avoid_: hero animation, special effect

**OAuth Popup（授权小窗）**
桌面用户选择 GitHub 或 Google 后，在独立窗口完成第三方授权。原页显示等待面板，收到回调后兑换授权码并加载账号资料。Demo 无需第三方授权，直接进入登录中。

**Login Handoff（登录交接封面）**
触屏、窄屏、浏览器拦截小窗或不支持跨窗口通信时，用户在当前页完成授权。离站前用短 Sweep 显示交接封面，回调时根据一次性标记揭幕。Sweep 不可用时直接跳转。
_Avoid_: login cover, redirect screen

**Enter Slide（滑入控制台）**
令牌与账号资料都就绪后，登录进度线在原位展开为确认条。键盘或拖拽确认后，控制台从滑块终点展开。Moonshot 用 `GlassSlideToConfirm`，Anthropic 与降级环境用普通 CSS 滑块。两种滑块共用 90% 的拖动确认阈值。
_Avoid_: login slider, confirm bar

## Agent Connections（Agent 连接）

**原生会话（Native Session）**
「Agent → 连接」按设备、工具和工作目录选择的本机对话。草稿按当前账号和完整目标保存在页面内存中。只有发送首条消息才创建会话。删除前确认设备、工具和目录，完成后内容移入本机归档。

**网关会话（Session）**
会话列表、详情和分享页展示的网关捕获记录。连接页复用详情页的消息阅读与提问导航，访问和操作本机仍须独立鉴权。

**连接任务（Agent Task）**
一次原生操作。连接页持久保存当前账号的定位标识、待核实任务 ID 及所属设备；归档额外保留动作和原工具、目录、会话的标识，不持久化标题、路径、草稿或内容。行消失不证明归档成功，找不到回执时可按原任务单独确认。重开先查设备在线状态和完整清单，再核对未决、活动及该会话最近一次生成；另一浏览器的更新也会反映在这里。

**模型和推理强度（Model Selection）**
发送前在输入区按设备上报的模型和档位选择。同名模型用提供方和不透明键区分。未发选择只在当前账号和完整目标的内存草稿中；发送成功后沿用会话偏好。「跟随本机」不下发模型或强度覆盖。本轮实际模型只作改派提示，不改写偏好。无法确认旧会话设置或原档位失效时须重选或明确跟随本机，不自动用推荐项代替。会话的 `nativeEffort=true` 表示用户已选择模型并由本机决定强度，不是历史缺档。已受理的生成只有首帧即 `target_changed` 时才自动恢复本页保留的未改写原稿。若先收到历史或用户回显再拒绝，无法确认是否已投递，原生历史回读后仍可手动取回原文。原稿只保存在本页内存，按账号和完整目标隔离，改写或清空后不再恢复，不自动重发。

**可见消息块（Message Part）**
正文、公开思考（Codex 为摘要）和工具调用按首次出现顺序阅读。思考及工具详情默认折叠，同名调用即使倒序完成也在各自原位更新；工具输入输出仅供查看。旧版 `delta` 归入同一消息的首个正文块。原生历史与实时流的 ID 不互推，回读用完整历史替换已结束的实时窗口。在线时只在所选原生会话的 `updatedAt` 改变时使其历史窗口过期；过期任务的回执和错误不得覆盖新窗口。

**已应用序号（lastAppliedSeq）**
当前任务已连续合入页面的最后一条事件序号。浏览器短断网后，核实设备在线且内容仍在时从该序号后补读。设备离线则冻结已收内容，可在本页展开详情，但不再拉取清单、任务或消息；刷新后只显示离线提示。重新上线并核实目标后，无内存窗口时从 `after=0` 回放，过期则按权限读取原生历史。补读不会重发提问。
