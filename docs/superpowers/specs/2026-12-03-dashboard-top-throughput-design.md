# Dashboard Top 排行新增 token 吞吐量列

日期：2026-12-03
状态：已确认（需求与方案经用户逐项确认）

## 1. 为什么做

用户希望在日常使用 dashboard 时，横向比较同一时段内不同模型的缓存命中率与 token 吞吐量。现状：

- 模型维度的缓存命中率已经存在于 Top 排行（默认即模型维度），但只是所选时间段的汇总值，且只在面板宽度足够时显示。
- 模型维度的 token 吞吐量不存在。只有 Endpoint 健康度面板按端点展示输出速度；用量趋势的模型序列（`DashboardModelSeriesSelect`）没有缓存 token 与流式时长，无法推导。

审计表 `model_call_audits` 已记录每次调用的四维 token 与流式时长，本次不需要新增采集。

## 2. 目标 / 非目标 / 反目标

目标

- Top 排行在缓存命中率列右侧新增一列「tok/s」，展示逻辑与命中率列一致：右对齐、面板宽度不足 520px 时隐藏、无数据时显示「—」。
- 四个维度（model / user / apikey / harness）都提供这一列，范围与命中率列相同。
- 口径与 Endpoint 健康度面板的输出速度一致。

非目标

- 不新增按吞吐量排序，榜单仍按费用或请求数取前 N。
- 不做吞吐量的时间趋势、独立面板或 KPI 卡片。
- 不改 Endpoint 健康度面板、延迟面板与用量趋势面板。

反目标（做成这样就算失败）

- 同一时段、同一分组在 Top 排行与 Endpoint 面板读到两个不同的速度。
- 用户维度对各 Key 的速度取平均，导致小流量高速 Key 拉高整体速度。
- 新列把主名列挤到不可读。

## 3. 口径

输出速度（tok/s）与 `DashboardOutputSpeedExpr` 同义：

```
SUM(output_tokens)      FILTER (WHERE upstream_status_code = 200 AND stream_duration_ms > 0) * 1000.0
÷ SUM(stream_duration_ms) FILTER (WHERE upstream_status_code = 200 AND stream_duration_ms > 0)
```

- 只统计成功的流式调用，非流式调用不参与（其 `stream_duration_ms` 为 0）。
- 按流式时长加权：先求 token 总量与时长总量，再相除；不是对单次请求的速度取平均。
- 分母为 0（该分组没有流式成功调用）时为空，前端显示「—」。
- 前端按整数展示（`formatDecimal(v, 0)`），与 Endpoint 健康度面板一致。

## 4. 设计

### 4.1 后端

数据层（`internal/common/constant/dashboard.go`、`internal/domain/modelcall/dashboard.go`）

- `dashboardUsageAggregates` 增加两个求和列：`stream_output_tokens`（流式成功调用的输出 token）与 `stream_duration_ms`（流式成功调用的流式时长）。直接分组维度（model / apikey）经 `DashboardGroupUsageSelect` 自动带上。
- harness 维度是两层聚合：内层 `DashboardUAUsageSelect` 复用 `dashboardUsageAggregates`，自带这两列；外层 `DashboardUAUsageOuterSelect` 对两列求和。
- `DashboardGroupRow` 增加 `StreamOutputTokens` / `StreamDurationMs`（int64），携带原始量而不是比值。

应用层（`internal/application/audit/port/dashboard.go`、`dashboard_dto.go`、`internal/application/audit/query/dashboard_service.go`）

- `port.DashboardTopItem` 增加 `StreamOutputTokens` / `StreamDurationMs`；`toTopItem` 填充，`mergeByOwner` 累加。与命中率「携带 `CacheReadTokens` / `PromptTokens`、转换时求比值」的结构相同，保证用户维度合并后口径仍是「总量 ÷ 总时长」。
- `ToDashboardTopDTO` 在 `StreamDurationMs > 0` 时计算 `StreamOutputTokens * 1000 / StreamDurationMs` 写入 `OutputTokensPerSecond`，否则保持 nil。
- `dto.DashboardTopItem` 增加 `OutputTokensPerSecond *float64`，JSON 字段 `outputTokensPerSecond`（`omitempty`），文档标注「输出速度 tok/s」。

缓存

- `ReadCachePurposeDashboardGroup` 升为 `dashboard:group:v2`。缓存值结构新增字段，滚动发布期间新实例可能读到旧实例写入的旧结构，升版本避免命中。

### 4.2 前端

- `web/src/lib/types.ts` 的 `DashboardTopItem` 增加 `outputTokensPerSecond?: number`。
- `web/src/components/dashboard/top-ranking-panel.tsx` 在缓存命中率列右侧新增表头与单元格：
  - 表头文案复用已有的 `dashboard.col.speed`（三语均为 `tok/s`），不新增翻译。
  - 可见性与命中率列相同：`SHOW_FROM_520`。
  - 列宽 `w-16`：表头只有 5 个 ASCII 字符，比命中率列窄，给主名列留出空间。
  - 单元格 `formatDecimal(item.outputTokensPerSecond, 0)`，空值显示「—」。

## 5. 测试

- 仓储 SQL 断言（dry-run 捕获）：model 维度与 harness 维度的 `QueryGroupUsage` SQL 都包含两个新列。
- 服务层：`toTopItem` 带出两个原始量；`mergeByOwner` 累加原始量；`ToDashboardTopDTO` 在分母为 0 时省略字段，否则给出正确比值。
- 前端：`table-fit-headers` 表头预算测试覆盖新列；其余按现有测试结构补充。

## 6. 验证

- Go：`go test ./test/unit/dashboard_repo/ ./test/unit/dashboard_service/ ./test/unit/dashboard_handler/`，并通过 `make lint-conv`。
- 前端：`npm run lint`、`npm run format:check`、`npm run typecheck`、`npm run test`、worktree 内 `npx next build --webpack`。
- 浏览器：zh / en / ja × 1280 / 1440 / 1920 下核对主名列可见、表头无裁切、窄面板下新列与命中率列一同隐藏。
