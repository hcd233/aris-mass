# models.dev v2 模型规格与定价迁移实施计划 · Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 将两个手动预填入口一次性迁至 models.dev v2，保留模型配置和默认写价，导入明确的分时长价格；无法准确表达时整组保留原定价并提示手填。

**Architecture:** 客户端缓存不可变目录，按模型 ID 只选一次渠道；目录解析器分别产出规格与报价，应用层验证整组规则，Handler 只返回可保存的定价。Web 分别应用到当前弹窗的草稿，保存仍走原接口。先以固定夹具打通这条链，最后替换唯一的外部数据源。

**Tech Stack:** Go 1.25.1、Sonic 1.15、Fiber/Huma、go-redis、miniredis、SQLite、标准库 testing；Next 16、React 19、TypeScript、Vitest 3。无新依赖。

**Spec:** [已确认的设计：模型规格与定价导入](../specs/2026-12-26-models-dev-v2-design.md)（2026-12-26 确认，基线 `49e43942`）。执行前同时阅读设计与本计划；本计划不授权发布。

## Global Constraints · 全局约束

- 在 `.worktrees/models-dev-v2-2026-12-26` 内执行，保留原设计和计划。下文路径、命令均相对该工作树，`cd web` 只在子 Shell 内生效。不得在主工作区改代码或在工作树内再建工作树。
- 执行前按 `docs/agents/workflow.md`、`docs/agents/code-tools.md` 读取 Serena 经验、用 CodeGraph 定位、跨文件重构用 Serena。编辑 Go 前加载项目五项必需技能及 `huma-dto-conventions`，原样运行 `sh .agents/skills/external/use-modern-go/scripts/run-tool.sh list --file-path internal/infrastructure/modelsdev/client.go`，不截断、不经 RTK 过滤。按实际文件补充检查。
- 运行首个测试前确认工具链与基线：`rtk git status --short --branch`，不得清理他人修改；沿用共享 `web/node_modules`，不在软链上安装。若 Go embed 缺少 `internal/web/dist/index.html`，按仓库工作流在隔离树内补一个真实的 `<!doctype html>` 占位文件，不覆盖已有产物，不入库。全量离线检查不得带生产凭据或真实上游配置。
- 只用标准库 testing、`t.Context()`、Sonic、`ierr`、具体类型及 `sonic.NoCopyRawMessage`。Go 测试只放 `test/unit/` 或 `test/e2e/`，JSON 放对应 `fixtures/`；不得用真实账户、`time.Sleep`、裸请求体日志或在线固定价格做单测。
- 线上只读 `https://models.dev/experimental/v2.0/api.json`，不用 `type`、`include`、v1 补价或分渠道探测。上游真名 trim 后按原键区分大小写；官方优先级 `openai → anthropic → google → deepseek → moonshotai → zhipuai`，其余按渠道键升序。不拆前缀、不猜区域、不用 `canonical_id`。
- 保持 `GET /api/web/v1/model/spec/prefill?upstreamModel=…` 和 Huma 扁平响应。只预填，不自动 PATCH。定价保存只送 `pricing`；不改表结构、计费公式、CLI 格式、路由、存量行和历史账单。
- 仅普通同步、默认服务层、全球默认区域的标准文本价，USD / 1M tokens。每个价格在 `[0, 1_000_000]`，正数转微单位不得归零。规则最多 32 条，整段 `[min,max)` 匹配。未计价不等于免费；任一档不可靠则不返回 `pricing`，不替换开关、币种、顺序、时段、区间或未保存内容。
- 每项先看指定断言失败，再最小实现并复跑；绿后执行 `rtk git diff --check`、`rtk git status --short`，检查新增文件，逐项评审。下文的“检查点”是提交边界，不是提交授权；只有用户要求时才按仓库约定先写 Serena 工程经验、逐项提交，不推送、不合并。

## Review Focus · 五个高风险输入

1. 首选渠道无价而次选有价，或另一个模型字段损坏：不能换源，不能拖垮整份目录（任务 2、7）。
2. JSON 重复 TTL、长档在前或高档丢掉 1h：不能被 map 覆盖或悄悄继承错误价格（任务 3、4）。
3. `gt:272000` 与 `gte:272001` 同侧归一到同一下界，或输入输出下界不同：防冲突及提前一 token 涨价（任务 4）。
4. 关闭后以同名重开、编辑后改回原值、旧请求最后结束：旧结果、提示和 loading 均不得覆盖新会话（任务 5、6）。
5. 显式 0、缺省、不可映射的推理档位经表单和保存后不能互相转化；CLI 默认价及审计金额必须可追溯（任务 1、5、6、7）。

---

## 文件分工与执行顺序

| 任务 | 负责的边界 | 依赖 |
|---|---|---|
| 1 | 端口、应用查询、预填 DTO 与 Handler，先封住错误报价 | 现有模型定价契约 |
| 2 | 纯目录、精确选源、规格归一 | 1 |
| 3 | 标准基础价、按原键序解析缓存价格 | 2 |
| 4 | 特价排除、覆盖合并和区间校验 | 3 |
| 5 | Web 共同的请求失效保护、规格与来源 | 1 |
| 6 | 定价弹窗整组替换和可选零价 | 5 |
| 7 | v2 回源、缓存隔离、保存读回、审计和 CLI | 1–6 |
| 8 | 可复演的离线差分、E2E 与发布判据 | 7 |

建议按编号执行。任务 2–4 用纯目录直接实现现有 `port.ModelSpecProvider`，不新增运行时开关；任务 7 才让 `Client` 委托给它并移除旧解码器。中间检查点不单独部署。以下 `M` = `internal/infrastructure/modelsdev`，`U` = `web/src/app/(dashboard)/upstream`。`⇒` 表示表驱动测试的预期断言；`∅` 指 wire 字段省略，1h 在端口对应 0，30m/12h 对应 nil。

### Task 1：把“命中模型”和“可用价格”分开

**文件：** 新增 `internal/common/enum/model_prefill.go`；修改 `internal/application/model/port/provider.go:9-35`、`internal/application/model/port/handler.go:92-107`、`internal/application/model/query/prefill_spec.go:27-87`、`internal/dto/model.go:127-142`、`internal/handler/model.go:223-236`。测试修改 `test/unit/prefill_spec/{prefill_spec_test,reasoning_effort_test}.go`，新增 `test/unit/model_handler/prefill_spec_test.go`。

**接口：** 保持 `Describe(context.Context, string) (port.ModelSpec, bool, error)`。`port.ModelSpec`、`port.PrefillSpecResult` 和 `dto.ModelSpecPrefillRsp` 增加 `SourceProvider string`、`SpecIssues []enum.PrefillSpecField`、`PricingIssue enum.PrefillPricingIssue`；后两者另加 `LookupIssue enum.PrefillLookupIssue`。`port.PricingTier` 增加 `CacheCreation1h float64`、`CacheCreation30m, CacheCreation12h *float64`。

- [x] **红：** 改写 `TestPrefillSpecTiersDefaultWhenNoContextLength` 和 `TestPrefillSpecContextLengthNotBeyondLastTier` 的旧兜底预期，分别重命名为 `TestPrefillSpecMissingBandLimit`、`TestPrefillSpecInvalidBandLimit`。给命中用例的 `fakeSpecProvider` 补上渠道。新增 `TestPrefillSpecRejectsPartialQuote`、`TestHandlePrefillSpecWire`，经 `handler.NewModelHandler` 注入 `ModelDependencies.Prefill`，对返回的 `Body` 做 Sonic 序列化断言：

  ```text
  空名/未命中 ⇒ found=false, lookupIssue=∅, pricing=∅；Describe 报错 ⇒ lookupIssue=unavailable，响应无 data 外壳、无错误原文
  规格有效、任一档失败 ⇒ found=true, sourceProvider=openai, contextLength 保留, pricing=∅
  无档 ⇒ missing_price；多档且末界 0/等于起点/低于起点，或 33 档 ⇒ invalid_tiers
  单档且无上界 ⇒ 一条默认规则；明确全零 ⇒ USD + 一条规则
  30m=&0, 12h=nil ⇒ cache_creation_30m_price=0，cache_creation_12h_price 不存在
  ```

- [x] 运行 `rtk go test -count=1 ./test/unit/prefill_spec ./test/unit/model_handler`；应先因新字段缺失或旧规则仍返回默认价而失败。
- [x] 定义上述三种字符串枚举。`lookupIssue` 仅 `unavailable`；`specIssues` 仅 `contextLength/maxOutputTokens/capabilities/reasoningEfforts`；`pricingIssue` 仅 `missing_price/unsupported_unit/unsupported_condition/unsupported_cache/invalid_price/invalid_tiers`。新响应字段用 camelCase、`omitempty`，规则沿用 snake_case；没有 `data` 外壳。
- [x] 在查询层实现 `tiersToRules(tiers []port.PricingTier, contextLength int64) ([]dto.PricingRuleDTO, enum.PrefillPricingIssue)`。拒绝空档、非零首下界、非递增或无效多档；单档清零区间，多档末界只取 `spec.ContextLength`，不追加兜底。传递三个时长值，再用 `port.PricingFromDTO(*dto.PricingDTO)` 做领域校验。上游已给 `PricingIssue` 时直接透传，不用空档错误覆盖真实原因。
- [x] `Handle` 区分未命中与故障，按 `SpecIssues` 省略不可靠的规格。同步记录未命中、故障与拒绝原因，用限长的渠道和枚举值区分，沿用现有日志规范。`HandlePrefillSpec` 在 `found` 分支外也传 `lookupIssue`；只有成功且规则非空才设置 `rsp.Pricing`，沿用 `response.WrapHTTPResponse`。不向浏览器泄露上游错误。
- [x] **绿：** 重跑以上命令及 `rtk go test -count=1 ./test/unit/pricing_dto ./test/unit/pricing`，均为 `ok`。检查点：`feat: 区分模型规格命中与定价可用性`。

### Task 2：选定唯一渠道并独立解析配置

**文件：** 新增 `M/catalog.go`、`M/spec.go`、`test/unit/modelsdev/catalog_test.go`、`test/unit/modelsdev/fixtures/catalog_v2.json`。复用 `internal/common/constant/pricing.go:34-35` 的优先级和现有枚举，暂不改回源。

**接口：** 新增 `modelsdev.ParseCatalog(raw []byte) (*Catalog, error)`、`(*Catalog).Describe(ctx context.Context, modelID string) (port.ModelSpec, bool, error)`。`Catalog` 仅持有不可变的获胜项索引；每项含渠道键和模型原始 JSON。内部分开 `decodeSpec(raw sonic.NoCopyRawMessage) port.ModelSpec` 与任务 3 的报价解码。

- [x] **红：** `TestCatalogSelectsOneProvider`、`TestCatalogSpecIssues`、`TestCatalogRejectsWrongShape` 在同一夹具中设置同名多渠道、非官方逆序、无报价首选、损坏的相邻模型、`decision` 和区域前缀。断言：

  ```text
  " m " ⇒ openai 无价且不取次选；"M" 未命中；只有 z/a ⇒ a；us.m 不匹配 m
  image/jpeg + image/png + application/pdf + video/mp4 + audio/wav + text ⇒ text,image,pdf,video,audio
  只有未知模态、context=0 或缺 output ⇒ 相应 specIssues；不以 limit.input 代填
  supported=true, effort=[max,default,low,low,disabled] ⇒ [low,max]；忽略各 API 单独的档位
  supported=false / 合法无 effort ⇒ 空、无问题码；缺对象 / 非数组 / 全未知 ⇒ reasoningEfforts 问题码
  HTML、空目录、仅 v1 结构 ⇒ error；相邻坏 cost 不影响有效模型及其规格
  ```

- [x] 运行 `rtk go test -count=1 -run '^TestCatalog' ./test/unit/modelsdev`；预期缺少 `ParseCatalog`。
- [x] 用 `sonic.Valid` 和分层原始字段解析检查完整对象和非空模型集合；至少一条记录具有 v2 的 `type` 与 `recommended_api` 结构标记，不能仅凭 `models` 判定。按全局优先级建立索引，先选键再解码，不能因价格坏改选渠道；保留原始字节生命周期，不共享可变解析节点。目录错误返回 `ierr`，单条坏字段只影响该项。
- [x] 规格字段独立解码，长度必须为可安全传递到 JS 与现有 Go 字段的正整数。模态取 MIME 主类型和 `application/pdf`，按现有枚举过滤去重。推理只取 `capabilities.reasoning.effort` 中 `none/minimal/low/medium/high/xhigh/max`；合法空和未知全丢以问题码区分。命中附 `SourceProvider`，价格解码尚未接入时不得生成零价规则。
- [x] **绿：** 重跑 `rtk go test -count=1 ./test/unit/modelsdev ./test/unit/prefill_spec`，新旧夹具均通过。检查点：`feat: 按精确渠道解析 v2 规格`。

### Task 3：标准文本基础价与有序缓存写价

**文件：** 新增 `M/quote.go`、`M/cache_price.go`、`test/unit/modelsdev/cache_price_test.go`、`test/unit/modelsdev/fixtures/cache_prices_v2.json`；修改 `M/catalog.go` 的 `Describe`。原始重复键放在夹具中，禁止先转成 map 再编码。

**接口：** `buildV2Quote(raw sonic.NoCopyRawMessage) (port.PricingQuote, enum.PrefillPricingIssue)` 接收选中记录的 `cost`。`parseWrite(raw sonic.NoCopyRawMessage) (writePrice, enum.PrefillPricingIssue)` 返回私有 `writePrice`，保留形态（缺省、数字、5m、5m+1h、30m、30m+12h）、通用价和独立值。`parseCache(raw sonic.NoCopyRawMessage) (cachePrice, enum.PrefillPricingIssue)` 保留读价是否出现和整个写价形态，供任务 4 继承。

- [x] **红：** 加 `TestCatalogTextPrice`、`TestCatalogWriteTTL`、`TestCatalogExplicitCacheConflict`。使用只含基础价的最小样本；经任务 2 的公开入口断言 `(通用,1h,30m,12h)`：

  ```text
  0.3 ⇒ (0.3,∅,∅,∅)；{5m:3.75,1h:6} ⇒ (3.75,6,∅,∅)；仅 explicit.write={5m:2,1h:4} ⇒ (2,4,∅,∅)
  {30m:10,12h:20} ⇒ (10,∅,10,20)；{30m:0,12h:0} ⇒ (0,∅,0,0)；{30m:10} ⇒ (10,∅,10,∅)
  1h=0 / 长档在前 / 单独长档 / 混族 / 重复键 / 未知 TTL / 双读价 0.01≠0.005 ⇒ unsupported_cache，无档
  缺输入或输出 / null ⇒ missing_price；非 token ⇒ unsupported_unit；负价、非数值、1_000_001、0.0000001 ⇒ invalid_price
  输入输出都为 0 ⇒ 成功；仅一个坏报价 ⇒ 同一响应的有效规格仍在
  ```

- [x] 运行 `rtk go test -count=1 -run '^TestCatalog(TextPrice|WriteTTL|ExplicitCacheConflict)' ./test/unit/modelsdev`，应因无目标报价或原因码不符而失败。
- [x] 解 `text.input/output`，先判缺失与单位，再检查有限数和上限，使用与 `dto.PriceMicroFromDisplay` 一致的微单位舍入。外部 JSON 只取具体字段；忽略独立媒体、工具及存储价。不推断 TTL。尚未能判定的 `overrides` 或文本倍率一律先拒绝，任务 4 只放开可证明安全的场景。
- [x] 从 `ast.NewRaw` 的 `Node.Properties()` 用 `ObjectIterator.Next(*ast.Pair)` 按原文次序检查键与重复；仅接受上表形态。`cache.read/write` 缺省才取 `cache.explicit` 相应值，两套同时出现须逐项相同。缺省通用维度最终为 0；1h 缺省在端口以 0 表示，30m/12h 缺省保留 nil。错误统一返回空报价及具体原因。
- [x] **绿：** 重跑任务 3 命令及 `rtk go test -count=1 ./test/unit/modelsdev`，确认重复键测试没有被夹具工具消掉。检查点：`feat: 导入默认和分时长缓存价格`。

### Task 4：过滤条件价，按完整上下文合并两侧覆盖

**文件：** 修改 `M/quote.go`，新增 `M/overrides.go`、`test/unit/modelsdev/overrides_test.go`、`test/unit/modelsdev/fixtures/bands_v2.json`、`test/unit/prefill_spec/catalog_test.go`。联测任务 1 的查询入口。

**接口：** `classifyWhen(raw sonic.NoCopyRawMessage) (start int64, excluded bool, issue enum.PrefillPricingIssue)`；`mergeTiers(base port.PricingTier, input, output []priceOverride) ([]port.PricingTier, enum.PrefillPricingIssue)`，私有 `priceOverride` 持归一化下界和可选的本侧字段。写价形态校验在合并前完成。

- [x] **红：** 加 `TestCatalogStandardScope`、`TestCatalogMergeTiers`、`TestPrefillSpecV2Bands`，通过 `query.NewPrefillSpecHandler(catalog).Handle` 验证 DTO、`port.PricingFromDTO` 和 `Match`：

  ```text
  GPT-6.3 Astra: [0,272001) ⇒ 输入/输出/读/通用/30m/12h = 8/40/0.4/10/10/20
  [272001,1050000) ⇒ 16/60/0.8/20/20/40；271999、272000 命中前档，272001、1050000 命中后档
  input.gte=10 只改读价，output.gt=19 只改输出 ⇒ 下界 [0,10,20]，第三档读价仍取第二档
  同侧 gt:272000 和 gte:272001 值相同 ⇒ 去重；冲突、负数、小数、溢出、末界不足、33 档 ⇒ invalid_tiers
  一档未指定 write ⇒ 整体继承基础写价；基础 5m+1h 而高档仅 5m ⇒ unsupported_cache，整组为空
  独立 batch=true、priority、仅美国区域、非全球区域 ⇒ 不影响标准价；日期、时段、节假日、未知组合、推理差价 ⇒ unsupported_condition
  Gemini 4 Argon（date.gte=2027-01-12 且非 batch）、Qwen Flash（两种读价）⇒ 规格仍命中，pricing=∅，分别返回 unsupported_condition、unsupported_cache
  ```

- [x] 运行 `rtk go test -count=1 -run 'TestCatalog(StandardScope|MergeTiers)|TestPrefillSpecV2Bands' ./test/unit/modelsdev ./test/unit/prefill_spec`；应先出现受支持样本被拒或边界错误。
- [x] 两侧覆盖和影响文本的倍率统一先排除明确不适用的条件：仅批处理、明确非默认服务层、仅非全球地区或 `not.region.equals=global`。并列条件中只有能证明整个条件必不成立时才排除；不推测未知布尔组合。剩余文本倍率、非纯上下文覆盖、独立推理价与有效输出价不同均整组拒绝，不将 `experimental.modes` 叠加到标准价。
- [x] `gt N → N+1`，`gte N → N`，先检查安全整数和加一溢出。同侧归一后相同定义去重、冲突拒绝。两侧下界与 0 取并集升序；每侧取最后一个适用覆盖，缺字段从该侧基础值继承，不从同侧上一个覆盖逐项累加。`write` 只能整体继承或等形替换，基础未给可独立新增。最终规则仍交任务 1 验证。
- [x] **绿：** 重跑任务 4 命令，再跑 `rtk go test -count=1 ./test/unit/modelsdev ./test/unit/prefill_spec ./test/unit/pricing`。检查点：`feat: 精确映射上下文分档并拦截不完整报价`。

### Task 5：前端请求失效与规格导入

**文件：** 修改 `web/src/lib/types.ts:593-602`、`U/model-efforts.ts:15-30`、`U/model-dialog.tsx:122-270`、`U/__tests__/model-efforts.test.ts`、`web/src/locales/{zh,en,ja}.json`；新增 `U/prefill.ts`、`U/__tests__/prefill.test.ts`。沿用 `web/src/lib/api/upstream.ts:155` 与 `U/page.tsx:669-692` 的弹窗 key。

**接口：** `ModelSpecPrefillRsp` 补任务 1 四个可选字段，枚举用相同字面量联合类型。`createPrefillGuard(): { begin(): number; invalidate(): void; current(ticket: number): boolean }`，`applyModelSpec(form: ModelForm, name: string, rsp: ModelSpecPrefillRsp): ModelForm` 保持签名。任务 6 复用 guard，不跨弹窗共享实例。

- [x] **红：** `model-efforts.test.ts` 中合法命中样本补 `sourceProvider`，保留合法空清除断言；新增以下 Vitest 用例，直接测纯函数，不引入 DOM 依赖：

  ```text
  “规格不可信时保留原值” ⇒ specIssues 含 reasoningEfforts 时保留 [high] 及 dirty 原值；合法无档保存 []
  “只更新可靠且属于当前模型的规格” ⇒ image 补 text；坏长度保持原值；无来源/改名/未命中返回原 form
  “同名重开与逆序返回” ⇒ begin A → invalidate → begin B；current(A)=false，current(B)=true；旧 finally 不能复位 B
  “编辑后撤销也丢弃旧结果” ⇒ 编辑使旧 ticket 过期，即使值改回；关闭或卸载后旧 ticket 仍过期
  ```

- [x] 运行 `(cd web && rtk npm run test -- model-efforts.test.ts prefill.test.ts)`；应先报缺少新模块或旧档位被清空。
- [x] 每个弹窗独立持有递增请求序号。开始取票，目标改变、表单编辑、关闭、保存或卸载立即作废并结束对应忙态；不要只比较模型名或值。成功、异常和 `finally` 都检查当前票，应用时再次检查表单快照。应用自身的更新不当作用户编辑。旧请求不得修改新弹窗的状态。
- [x] 没有 `sourceProvider` 的旧命中不应用；故障、未命中与部分命中给不同内联提示，展示来源。按 `specIssues` 保留字段，补齐并按枚举序排列 `text`。只在有效推理结果时置 dirty，规格按钮不碰价格或模型身份。三语补齐来源、部分保留、不可用与版本不匹配提示。
- [x] **绿：** 重跑任务 5 命令及 `(cd web && rtk npm run test -- model-form.test.ts i18n.test.ts && rtk npm run typecheck)`，均通过。检查点：`feat: 保护模型配置草稿并展示报价来源`。

### Task 6：价格整组应用、手填提示与可选零价

**文件：** 修改 `U/prefill.ts`、`U/pricing-dialog.tsx:41-123`、`U/pricing-editor.tsx:348-369`、`U/pricing-rule.ts`、`web/src/locales/{zh,en,ja}.json`、`web/CONTEXT.md`；新增 `U/__tests__/pricing-prefill.test.ts`，扩展 `U/__tests__/pricing-rule-defaults.test.ts`。保持 `U/use-pricing-dialog.ts:30-46` 的目标和保存边界。

**接口：** `applyPricingPrefill(rsp: ModelSpecPrefillRsp, onChange: (p: PricingDTO) => void): string` 返回内联翻译键；`optionalWritePrice(raw: string): number | undefined | null` 仅用于 30m/12h：`undefined` 清除，`null` 表示拒绝本次编辑、不得写入 DTO，数值 0 保留。既有 `priceOrZero` 继续处理必填维度。

- [x] **红：** 用 `vi.fn()` 记录调用，初始值分别为未启用、含两个时段规则且手填了长档的草稿。断言：

  ```text
  “仅可保存的整组报价才替换” ⇒ 缺来源、非 USD、空规则、任一 pricingIssue、故障或未命中：调用次数 0，旧草稿深相等
  “关闭状态导入成功” ⇒ 调用一次，仅传 {currency:'USD',rules:新规则}，不混入旧时段；取消无 PATCH
  expect(optionalWritePrice('')).toBeUndefined(); expect(optionalWritePrice('0')).toBe(0)
  expect(optionalWritePrice('-1')).toBeNull(); expect(optionalWritePrice('bad')).toBeNull()
  “迟到的价格不能改写新草稿” ⇒ 请求中编辑、关窗同名重开、后发先至均不应用旧结果或提示
  ```

- [x] 运行 `(cd web && rtk npm run test -- pricing-prefill.test.ts pricing-rule-defaults.test.ts)`，预期缺少新函数或可选空值退化为 0。
- [x] 复用任务 5 的失效保护，`PricingEditor` 编辑时先作废请求。仅当前票且 `found`、来源、USD、无 `lookupIssue/pricingIssue`、1–32 条规则均满足时一次性调用 `onChange`。检查四项必填价与已给可选价为有限的非负数且不超限；区间与计费校验以服务端为准。不因 `specIssues` 拒绝合法价格。非法旧响应不得部分替换。保存仍仅 `api.updateModel(target.id, { pricing: form })`，取消不请求。
- [x] 按钮注明「标准文本价 · USD / 1M tokens」和不含的独立选项。区分未命中、目录不可用、无价、单位、条件、缓存、数值、分档错误；条件拒绝文案为「该渠道包含无法导入的条件定价，已保留当前定价，请手动填写。」只给通用写价时提示「未提供分时长写价」。用 `zh/en/ja` 同键同占位符，不用 toast。
- [x] 30m/12h 以空值显示未配置、占位提示回落，空输入删除属性，显式 0 显示并提交 0。无效输入不写回；1h 仍按 0 回落。同步 `web/CONTEXT.md` 两个按钮和编辑器语义。
- [ ] **绿：** 重跑任务 6 命令及 `(cd web && rtk npm run test -- prefill i18n.test.ts && rtk npm run typecheck)`。在隔离的已授权测试页用延迟响应复核两弹窗的编辑、取消、仅保存价格和重新打开；无页面时明确列为待验，纯函数测试不冒充 UI 验收。检查点：`feat: 整组保护手填价格并区分零价与缺省`。

### Task 7：替换唯一回源并跑通保存、计费和导出

**文件：** 修改 `internal/common/constant/{string,pricing}.go`、`M/client.go:25-307`、`test/unit/modelsdev/{modelsdev_test,reasoning_effort_test}.go`、`test/unit/model_call_pricing/model_call_pricing_test.go`、`test/unit/client_models_cost/client_models_cost_test.go`、`CONTEXT.md`；新增 `test/unit/model_repository/prefill_roundtrip_test.go`。各 Go 测试包从本包工作目录按 `../modelsdev/fixtures/` 复用任务 2–4 的最小目录，另用已有 `test/unit/model_call_pricing/fixtures/responses_cache_usage.json`。

**接口：** 保留 `modelsdev.NewClient(hc *http.Client, rdb redis.UniversalClient) *Client`、`Client.Source` 测试注入和 `Describe`。`loadCatalog(ctx context.Context) (*Catalog, error)`、`loadFromSource(ctx context.Context) (*Catalog, error)` 委托 `ParseCatalog`，不再保留 v1 解码分支。

- [x] **红：** 将旧内联目录换成 v2 夹具；`TestDescribeNullCostAsZero` 改为 `TestDescribeNullCostIsMissing`，旧重复阈值用例改查归一冲突。加 `TestV2CacheBoundary`、`TestV2SingleFetch`、`TestV2PricingRoundTrip`、`TestV2ResponsesCost`、`TestV2ClientBasePrice`：

  ```text
  miniredis 只有旧键 / 新键损坏或含 v1 ⇒ 回源一次、旧键不变；HTML/截断/空对象不入缓存，下一次能恢复
  gzip 解压后恰 32 MiB 合法、+1 字节拒绝；并发同一 Client 冷查 ⇒ hits=1；新 Client 读 Redis ⇒ hits 仍为 1
  两档价格保存重读 ⇒ GPT 10/20 与高档 20/40 保留；另测 30m 显式 0 与 12h nil 不混；条件价被拒后旧记录不变
  Responses: 净入 1000、出 500、读 4000、写 30m 3000 + 12h 4000 ⇒ 写 110000、长写 80000、合计 139600 微美元
  Claude: 5m 1000 + 1h 1000 ⇒ 写 9750 微美元；CLI 的 GPT 默认写价 10，不是 20 或 0
  ```

- [x] 运行 `rtk go test -count=1 ./test/unit/modelsdev ./test/unit/model_repository ./test/unit/model_call_pricing ./test/unit/client_models_cost`，预期旧客户端从 v2 读出错误的价格或缓存键不匹配。通过 `httptest`、原 `countingServer`、同步屏障和计数器测试，禁止依赖公网。
- [x] URL 按全局约束，键 `pricing:modelsdev:v2:doc`，进程内 1h、Redis 24h。HTTP 解压后和 Redis 原文都限 `32 << 20` 字节，HTTP 读上限再加 1 判断超限。先完整解析再写缓存；坏缓存回源，坏响应不缓存；复用现有互斥合并。删除旧 `parseCatalog`、`buildQuote`、`fillTier`、`parseCost`、旧线型和已无引用的 v1 常量。继续透传调用方 context，不改 Fx 装配。
- [x] 从真实 `Client` 经预填查询获取规则，不手造最终价。用 `newHistorySyncDB`、`seedModel`、`repository.NewModelRepository` 测 `PricingFromDTO → UpdatePricing → Update → FindByID → PricingToDTO`。复用 `SetTokensFromResponseUsage` 和 `PriceModelCall` 核算，检查可信度；在 CLI 用例中将同一夹具通过 `PricingFromDTO` 还原的定价置于 `detailsRepo` 的投影，并用 `usecase.NewListClientModels(repo).Handle(ctx)` 核对默认价；沿用 `TestListClientModelsCost` 的测试用户上下文。若失败先检查导入映射，不为通过测试改公式。
- [x] 更新根 `CONTEXT.md` 的规格、推理、定价和回落口径。**绿：** 重跑任务 7 各包，再跑 `rtk go test -race -count=1 ./test/unit/modelsdev ./test/unit/prefill_spec`，无竞态、无外部目录访问。检查点：`feat: 切换 models.dev v2 目录并隔离缓存`。

### Task 8：离线差分、真实接口与切换门槛

**文件：** 新增 `test/unit/modelsdev/catalog_diff_test.go`、`test/unit/modelsdev/fixtures/legacy_diff.json`；修改 `test/e2e/model_pricing/spec_prefill_test.go:5-29`。原 `test/e2e/model_pricing/pricing_test.go` 的 `mustEnv/getJSON` 只复用，不在真实模型上写价。

**接口：** 测试专用 `compareCatalogs(v1, v2 []byte) ([]catalogDelta, error)`；`catalogDelta` 记录模型键、旧/新渠道、差异分类。`TestCatalogReplay` 仅在 `MODELSDEV_V1_FILE`、`MODELSDEV_V2_FILE` 同时指向本地公开快照绝对路径时运行；缺参数明确 skip，已给但不可读则失败。v1 取 `https://models.dev/api.json`，v2 取全局约束中的 URL，不在生产包引入 v1 解析器。

- [x] **红：** `TestCatalogDiff` 从 `legacy_diff.json` 的 `v1`、`v2` 两个原始对象各读取一份最小目录，覆盖同源、换源、缺失、新增、原有价现拒绝。断言 `同源规范化等价 ⇒ 无异常；换源即使同价也标记；缺失不得补区域前缀；拒绝不计作免费`。运行 `rtk go test -count=1 -run '^TestCatalogDiff$' ./test/unit/modelsdev`，预期尚无比较函数。
- [x] 测试内按相同优先级选 v1，v2 复用 `ParseCatalog`、查询和领域校验。按 ID 排序，对比四项规格、基础四价、各档下界、TTL 和拒绝原因，标出可解释的 `gt` 修正与新增独立写价。记录两份原文的字节数、摘要、统计和异常 ID；不写入生产数据或把完整目录检入仓库，不硬编码设计稿的实时计数。
- [x] 在同文件新增 `BenchmarkV2ColdCatalog(b *testing.B)`：从 `MODELSDEV_V2_FILE` 预读原文，计时区内每轮新建客户端、用本机 `httptest` 返回此快照、无预热缓存地 `Describe` 一个已知 ID。记录解压字节数、耗时、分配和回源次数；分配量不是峰值 RSS。
- [x] 扩展 `TestSpecPrefill`：`命中 ⇒ found=true、sourceProvider 非空、扁平 JSON、pricing 与 pricingIssue 互斥；虚构 ID ⇒ found=false 且 pricing 缺省`。联调只用获授权测试环境，沿用 `BASE_URL`、`WEB_JWT`；精确单价只在离线夹具验证。
- [ ] **绿：** 重跑 `TestCatalogDiff`。在对应环境已具备时运行 `rtk proxy go test -v -count=1 -run '^TestCatalogReplay$' ./test/unit/modelsdev` 与 `rtk proxy go test -v -count=1 -run '^TestSpecPrefill$' ./test/e2e/model_pricing`；须看到具体测试 `PASS`，`SKIP` 或没有匹配测试均列待验。
- [x] 运行 `rtk make web-lint`、`(cd web && rtk npx next build --webpack)`、`rtk make lint`、`rtk make test`。须全部退出 0。记录各项结果和跳过项，按项目要求执行 `ponytail-review`。检查点：`test: 固定 v2 差分与预填契约`。

## 交付与回滚清单（不是发布授权）

- [ ] 在有权限的隔离环境对同一轮两份快照运行重放，与经授权的在用模型清单取交集。每个缺失、换源、未解释价差、新拒绝项逐项确认；无清单、未确认或未解释均阻断发布。
- [ ] 用 `rtk proxy go test -run '^$' -bench '^BenchmarkV2ColdCatalog$' -benchmem -benchtime=1x ./test/unit/modelsdev` 核对冷读数据；另在目标资源限制下记录服务进程峰值内存、首次查询耗时和并发回源数。验证一轮冷查只有一次上游读取、无超限或内存异常，并完成双弹窗、保存读回、真实协议用量与 CLI 样本验收。
- [ ] 经另行授权才切换。滚动期间暂停导入、刷新管理页；观察目录失败、未命中、拒绝原因和异常零价。若覆盖错误、错价或持续不可用，暂停导入并回滚前后端，刷新管理页；旧键自然回源，禁止清库。逐项核对切换后主动保存的价格，不能靠回滚撤销或批量重算历史审计。
