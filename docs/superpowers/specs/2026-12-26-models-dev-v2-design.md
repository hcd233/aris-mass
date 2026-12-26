# models.dev v2：模型规格与定价导入

2026-12-26 · 已确认 · 基于 `49e43942`

## 1. 目标与决策

两个「从 models.dev 获取」按钮都改用 v2。管理员仍按上游模型真名手动导入，检查草稿后单独保存。目标是保留 v1 能提供的配置和默认写价，并让上游明确公布的 1h、30m、12h 写价真正进入定价规则和后续审计。

**用户已确认：遇到无法准确表达的条件价，保留原定价，提示手填。** 这是整组操作，不是只跳过有问题的那一档。原定价包括启用状态、币种、全部规则及其顺序、时段、上下文区间和未保存编辑。导入被拒绝时，此前未计价的模型保持未计价。规格仍可独立导入。

最终线上只用 v2，不跨版本或跨渠道拼字段。不改转发协议、模型别名、端点、计费公式、数据库结构或 CLI 导出格式；不自动更新存量配置或历史账单。不把目录中列出的套餐、附件、工具费用误当作标准文本价。

## 2. 数据源与可行性

采用 [v2 全量目录](https://models.dev/experimental/v2.0/api.json)，不指定 `type`，不主动加入订阅渠道。仅按 `chat` 过滤会失去其他原有 ID，也会漏掉 `decision`。当前请求只提供模型名；[分渠道索引](https://models.dev/experimental/v2.0/index.json)没有列出每个模型的 ID，无法直接定位分片。长期双读又可能把两家渠道的能力和价格混在一起。因此 [v1](https://models.dev/api.json) 只用于离线差分和旧版本回滚。

### 复核基线（公开目录，不是生产库存）

按下节选源策略逐个 ID 重放。下表来自当日同一轮抓取，摘要为解压后原文 SHA-256 的前 16 位。目录会更新，数字不是固定的测试断言。

| 指标 | v1 | v2 |
|---|---:|---:|
| 目录摘要 | `31a9e524aa0ad5b1` | `21a0a1f3f094b8f5` |
| 原文字节 | 7,478,164 | 14,513,687 |
| 渠道数 / 渠道模型记录数 | 330 / 10,822 | 334 / 12,105 |
| 精确 ID 去重后 | 4,507 | 5,346 |

- 4,401 个 ID 仍命中同一渠道。按现有枚举归一后，上下文、最大输出、输入模态、推理档位无差异。其中 4,151 个可比较标准文本基础四价，输入、输出、缓存读、默认写均一致。该对比不代表条件价和所有分档均可导入。
- 93 个 ID 改变渠道，其中 15 个两边有可比基础价且价格改变。13 个原 ID 缺失，均来自 Amazon Bedrock；另有 852 个新 ID。不能凭相似名猜测 `us.`、`eu.` 或 `global.`。
- v2 选源后，基础写价（含仅提供显式写价的记录）有 245 个 ID 列出 1h、25 个列出 12h；其中分别有 93、21 个同时带倍率。不能只凭存在 `multipliers` 判断标准价不可用，也不能把所有倍率一概忽略。

参考：[官方实验接口说明](https://raw.githubusercontent.com/anomalyco/models.dev/dev/README.md)、[v2 字段定义](https://raw.githubusercontent.com/anomalyco/models.dev/dev/packages/core/src/schema-v2.ts)、[生成 v1 的转换函数](https://raw.githubusercontent.com/anomalyco/models.dev/dev/packages/core/src/translate.ts)。

## 3. 一次选源，两个独立结果

`GET /api/web/v1/model/spec/prefill?upstreamModel=…` 保持不变。路径中的 `v1` 是本项目 Web API 的版本，不是 models.dev 版本。

1. 去除首尾空白，在 `provider.models` 中按原键精确匹配、区分大小写。沿用 `ModelsDevOfficialProviders` 顺序：`openai`、`anthropic`、`google`、`deepseek`、`moonshotai`、`zhipuai`，其余按渠道名升序。既不拆前缀也不改用 `canonical_id`。首选渠道无价，不能去次选渠道补价。
2. `internal/infrastructure/modelsdev/client.go` 在选定同一条记录后分别解析规格、报价。`internal/application/model/port/provider.go` 的 `ModelSpec` 携带来源和解析结果；`PricingTier` 扩充三种独立时长价，保留可选值。`internal/application/model/query/prefill_spec.go` 负责转成规则并验证可保存性。
3. `internal/handler/model.go` 只在所有规则可用时设置 `pricing`，不再对每次命中都构造价格对象。沿用 `huma-dto-conventions`：查询参数在外层，响应经 `WrapHTTPResponse` 输出扁平 JSON，不加 `data`。`internal/dto/model.go` 与 `web/src/lib/types.ts` 同步新增可选字段，既有定价字段继续用 snake_case。

| 结果 | `found` | 返回及消费约束 |
|---|---|---|
| 空名、未命中、整份目录不可用 | `false` | 无 `pricing`；均不修改表单。仅目录不可用时附 `lookupIssue=unavailable`，便于与未命中区分。 |
| 命中且可导入 | `true` | `sourceProvider` 为真实渠道键；`pricing` 含 USD 和非空完整规则，提供可用规格。 |
| 命中但无价或不能表达 | `true` | 有 `sourceProvider`，省略 `pricing`，用 `pricingIssue` 指明原因；规格照常返回。 |
| 部分规格不可靠 | `true` | 省略不可靠字段，`specIssues` 标明应保留的字段；独立的有效定价仍可返回。 |

`pricingIssue` 使用有限原因码：`missing_price`、`unsupported_unit`、`unsupported_condition`、`unsupported_cache`、`invalid_price`、`invalid_tiers`。`specIssues` 是字段名数组，值限 `contextLength`、`maxOutputTokens`、`capabilities`、`reasoningEfforts`。具体类型留给实现者，错误文案由 Web 国际化，不把原文、异常栈或上游请求头透传给浏览器。一次响应只有一个来源；两次点击可能跨目录刷新，两个弹窗分别展示各自的来源。

## 4. 模型配置

| 项目字段 | v2 来源 | 写入规则 |
|---|---|---|
| `contextLength` / `maxOutputTokens` | `limit.context` / `limit.output` | 只写入可表示的正整数。缺失、零或非法时标记该项并保留原值，不用 `limit.input` 替代。 |
| `capabilities` | `modalities.input` | `text`、`image`、`video`、`audio` 及对应 MIME 主类型归一，`application/pdf` 映射 `pdf`。去重，按 `text/image/pdf/video/audio` 排序。忽略未知类型；没有有效输入时保留原值。存在有效输入但缺 `text` 时沿用表单 `ensureText` 补齐（例如仅 `image` → `text,image`），这是本地保存约束，不是对供应商能力的推断。 |
| `reasoningEfforts` | `capabilities.reasoning` | `supported=true` 时只读模型级 `effort`。按 `none/minimal/low/medium/high/xhigh/max` 过滤去重、排序；不把 `default`、`disabled`、开关、预算或某个 API 独有值换算为档位。 |

明确不支持推理，或合法能力对象确实没有档位时，沿用现有测试：主动导入清空旧档位，保存发空数组。能力对象缺失、结构损坏或非空列表全部无法识别时，标记 `reasoningEfforts`，保留旧值和原有 dirty 状态。不能只看响应中是否省略了数组。按模型级处理是因为预填请求没有指定 API；例如同一模型的 Responses 档位不一定也能用于 Chat Completions。

## 5. 定价导入的判定顺序

### 5.1 先判断是否能完整表示标准文本价

按钮明确标示「标准文本价 · USD / 1M tokens」，目标是普通同步请求、默认服务层、全球默认区域。它不是供应商所有模式的总账。

- 必须同时有 `cost.text.input.price` 和 `cost.text.output.price`，单位各自省略或为 `token`。缺失或 `null` 不等于零；明确给出的 0 合法。非有限值、负数、超出 DTO 上限或换算为微单位后使正价变成 0 的值不导入。使用现有微单位转换和统一价格校验。
- 对输入、输出 `overrides` 及影响文本的 `cost.multipliers` 都做判断。只有能证明不适用于上述标准场景的独立选项才排除，例如仅 `batch=true`、仅优先服务层、仅美国区域或明确限定非全球区域。弹窗说明不包含这些选项；不套用倍率，不合并 `experimental.modes`。独立音视频、图片、搜索和存储计量也不折算为文本 token 费用。
- 对一般请求仍可能生效的日期、时段、节假日、推理模式差价、未识别条件或叠加倍率，不能只取基础价。首版只处理纯上下文的单侧下界覆盖；对无法证明排除的组合条件，一律整组返回 `unsupported_condition`。独立推理单价不同于输出价时同样拒绝。已有规则能手工配置时段，不等于能无损翻译上游任意条件。
- **任一档失败即不返回整组 `pricing`**。不允许跳过某一档、补零、插入免费默认规则或用次选渠道重试。只有上下文长度是报价分段的必要输入时，长度缺失才阻断该分段的导入。

### 5.2 缓存写价与零值

先看 `cost.text.input.cache.write`，没有时取 `cache.explicit.write`；读取价为 `cache.read`，只提供显式读价时取 `cache.explicit.read`。两套读价或写价同时存在且不同、无法用一套规则无损表示时，拒绝整组。省略可选缓存维度不表示缺少基础输入输出价；未公布的通用读写价沿用既有零值约定，不给长档推算单价。

| 上游写价 | `cache_creation_price` | 独立写价 |
|---|---|---|
| 数字 | 原值 | 均不推算 |
| `5m`，可带 `1h` | `5m` 价 | 有 `1h` 才填 `cache_creation_1h_price` |
| `30m`，可带 `12h` | `30m` 价 | 明确填 `cache_creation_30m_price`，有 `12h` 再填 `cache_creation_12h_price` |

v1 取源对象列出的首档。读取原始键序核对默认档，不能迭代无序 Go map 猜首项。长档排首位、只有长档、跨族混用、未知时长、重复或损坏的时长项，返回 `unsupported_cache`。通用价仍供 CLI 和缺档回落使用。

- 分档继承以整个 `write` 为单位，不按单个 TTL 递归合并。覆盖档没有 `write` 时继承此前已生效的完整写价；基础档无写价而覆盖档明确给出时，按该档独立解析。两档都有写价时，只允许数字对数字，或同一组 TTL 键的对象整体替换。丢档、跨族或标量与对象互换无法无损解释，整组拒绝。例如基础档 `5m=1, 1h=2`，高档只列 `5m=3`，既不沿用 2 也不猜成 3，提示手填。
- 1h 的 0 在现有计费引擎表示回落。若上游明确给出免费 1h，不能保留独立免费语义，拒绝导入，不把免费改成回落。
- 30m、12h 省略表示回落；显式 0 表示免费。沿用指针语义，空输入清除该可选项，输入 `0` 保留零价；展示时用空值占位提示回落，不把缺省渲染成已配置的 0。
- 计费链路不改：`internal/application/llmproxy/usecase/recorder.go` 按上游协议选长短档，`internal/domain/llmproxy/vo/pricing.go` 用已有回落与可信度判定。获取价格不代表上游一定报告了对应时长的用量。

### 5.3 上下文分档

1. 输入、输出分别读 `overrides`。纯 `when.context.gt=N` 变为整数下界 `N+1`；`gte=N` 变为 `N`。只接受安全的非负整数，拒绝溢出和同侧同下界的冲突定义。
2. 合并两侧下界，加入 0，升序去重。每个区间从基础价出发，按目录原始顺序逐字段合并本侧全部命中覆盖，未指定的字段继承此前生效值；普通和显式缓存分别继承后再校验单价能否无损合并。原文中重复的定价键必须在结构体解码前拒绝。覆盖只改缓存也有效。缺省与显式 0 不同；涉及缓存族切换或无法唯一判定继承的冲突，拒绝整组。
3. 单档为一条无条件默认规则。多档为连续 `[min, nextMin)`，末档上界用目录的 `limit.context`，不读表单旧值，不追加同价兜底。区间无效、缺少有效末档上界或超过 32 条时返回 `invalid_tiers`。保持 `Match` 的末档延伸行为。
4. 按净输入、缓存创建和缓存读取之和整段落档，不做累进单价。按现有 `PricingFromDTO` 和领域校验验证规则，再对外返回。

## 6. Web 行为与缓存

- `model-dialog.tsx` / `model-efforts.ts` 只应用可用规格。`pricing-dialog.tsx` / `use-pricing-dialog.ts` 只在命中、来源明确、无价格问题且规则有效时一次性替换定价草稿；完整导入成功时沿用当前行为：无论原开关如何，草稿切换为启用计价（USD、完整非空规则），不和旧规则拼接；取消弹窗则全部放弃。只有用户点击保存才发 PATCH，定价弹窗只发 `pricing`。
- 导入失败不调用定价 `onChange`，既不打开计价开关也不重置已有编辑。内联示例：「该渠道包含无法导入的条件定价，已保留当前定价，请手动填写。」无价、未命中、服务不可用分别提示，不用全局报错。只公布通用写价时说明「未提供分时长写价」，不是失败。
- 仅应用当前弹窗最新的响应。请求期间目标、上游名或待覆盖草稿已变，或弹窗已关闭，丢弃旧响应；不得覆盖请求发出后的编辑。新 Web 遇到缺少来源的旧响应时不应用；滚动更新期间暂停导入并刷新管理页，避免旧页面误读新响应。
- `internal/common/constant` 中改用 v2 URL 和新键 `pricing:modelsdev:v2:doc`。保留进程内解析结果 1h、Redis 原文 24h、并发未命中合并。旧键自然过期，不清库。读取上限建议由 16 提至 32 MiB，限制解压后字节，超限直接失败；先验证完整 JSON、非空渠道及 v2 结构再发布缓存。损坏的 Redis 内容回源；网络失败不缓存空结果。单个模型的坏报价不能污染其他模型或拖垮全目录。

## 7. 验收与切换

### 离线判例

固定最小响应夹具，不依赖实时价格。金额单位均为 USD / 百万 tokens。

| 输入 | 应观察到的结果 |
|---|---|
| [OpenAI GPT-6.3 Astra](https://models.dev/experimental/v2.0/providers/openai.json) | 271,999 和 272,000 仍在基础档：输入/输出 8/40，读 0.4，通用/30m/12h 为 10/10/20。272,001 起变为 16/60、0.8、20/20/40。末档上界 1,050,000。 |
| [Claude Sonnet 4.6](https://models.dev/experimental/v2.0/providers/anthropic.json) | 默认写价 3.75，1h 为 6；独立批处理或美国区域倍率不改变全球标准报价。 |
| [Kimi K3.1 Pro](https://models.dev/experimental/v2.0/providers/moonshotai.json) 与 [Kimi K3.2 Flash](https://models.dev/experimental/v2.0/providers/opencode-go.json) | 前者默认/1h 为 2/4；后者只有通用 0.3，读 0.006，不生成 1h。 |
| [Gemini 4 Argon](https://models.dev/experimental/v2.0/providers/google.json) 的日期条件、[Qwen Flash](https://models.dev/experimental/v2.0/providers/alibaba.json) 的两种读价 | 规格可用，分别提示条件价或缓存价不可表达。原有时段、手填长档、开关及未保存草稿逐项不变。 |
| 关闭计价后分别导入完整报价、缺一档 TTL 的报价 | 前者只在草稿启用，取消不落库；后者保持关闭，保存前后的旧规则不因导入发生变更。 |
| 仅 `image`、完全未知输入、全部未知推理档位 | 分别补齐必选 `text`、保留原模态、保留原档位和 dirty 状态。 |
| 缺价、显式全零、坏字段、无价首选渠道、迟到响应 | 未提供价格不等于免费；明确全零可计价。不能借其他渠道补全或覆盖新的编辑。 |

测试覆盖 `test/unit/modelsdev/`、`test/unit/prefill_spec/`、`test/unit/model_call_pricing/`、`web/src/app/(dashboard)/upstream/__tests__/` 与 `test/e2e/model_pricing/spec_prefill_test.go`。除表中样本，覆盖 MIME、有效空档与全未知档、`gte`、只改输入或输出、无价与显式零的保存读回、跨版本缓存隔离、损坏或超限目录及并发回源。对照导入、保存、重新读取、审计金额和 CLI 默认写价。接口未配置 E2E 环境时标为未执行，不计为通过。

### 发布门槛与回滚

1. 上线前按同一轮公开快照重新差分，并用经授权获得的实际在用模型清单取交集。所有缺失、换源、非预期价差或原来可导入而现在需手填的在用模型都须有处置结论；未解释则阻断。缺失只能明确接受保留手填，换源须确认新渠道及价格。未检查生产清单时不能声称可直接发布。
2. 冷缓存测量解压大小、峰值内存、首查耗时与并发回源次数，在实际资源限制下验证。发布前通过后端及 Web 测试和规范检查；联调覆盖命中、手填保护、配置独立、保存再读和真实协议的已知用量样本。同步更新两份 `CONTEXT.md` 的旧导入语义。
3. 发布后观察目录加载失败、未命中、拒绝导入原因分布和异常零价。若出现非预期覆盖、错价或持续不可用，暂停导入、回滚前后端版本并刷新管理页。旧版本使用旧缓存键，过期则重新回源。**回滚不会撤销用户已主动保存的价格**，须按变更记录逐项核对，不能批量重算历史审计。

本稿不代表代码已实现、生产清单已核对或发布已获授权。具体解析器拆分、内部类型名和测试夹具组织留给实施阶段。
