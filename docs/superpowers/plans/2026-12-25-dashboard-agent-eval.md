# Dashboard Agent 确定性评测实施计划

> **执行方式：** 按选择使用 subagent-driven-development 或 executing-plans，先测试再实现。

**目标：** 在已有 Dashboard → Top 排行 → Agent 内按需查看行为与记录完整性，保留原排行，不打总分，不调用模型。

**架构：** 扩展现有 Dashboard 的仓储、服务和路由，用单独的只读查询计算会话结构，不连接调用审计明细。Web 在 Agent 维度提供按需打开的评测面板，固定打开时的时间窗，不在 5 秒轮询中扫描消息。

**技术栈：** Go 1.25.1、Huma、GORM、PostgreSQL；Next.js、React、TypeScript 和现有 UI、翻译与测试工具。

**依据：** 本次对话已确认的确定性评测和入口，见 `CONTEXT.md` 中 AgentHarness 与 Session、`web/CONTEXT.md` 中 Dashboard。

## 全局约束

不改写会话、评分和权限；不读出正文、工具参数或返回内容。按首轮客户端最长前缀识别，未知为 Other。普通用户限名下有效密钥，无密钥返回空；管理员沿用全局视角，演示账号不开放会话评测。采用创建时间 [startTime, endTime)，排除截止后被更新的会话。不做历史回填、迁移、部署或提交。

## 重点检查

1. 同一消息 ID 多次出现必须保留顺序；相邻用户输入合并，不把工具回传当用户提问。
2. 无工具输入段也进入 P50/P90。无分母显示 —，缺结构的会话不得伪造零数据。
3. 一条助手工具消息是一批；回传按批次核对，多重集忽略顺序但保留次数，数量不符和等量编号不符分开。重复按相邻助手工具消息 ID 计，跳过工具回传但不跨用户输入。
4. 未授权、无 Key、作用域切换不能泄露其他用户的数据。
5. 关闭、换时间范围或账号时不串旧结果；错误、空数据和移动端下原排行仍然可用。

### Task 1: 聚合与接口

- [x] 在 `test/unit/dashboard_service/`、`test/unit/dashboard_handler/`、`test/unit/dashboard_repo/` 和 `test/e2e/` 增加口径、权限、接口和数据范围测试。用 `go test -count=1 ./test/unit/dashboard_...` 验证新断言先失败。
- [x] 扩展 `internal/domain/modelcall/dashboard.go`、`internal/infrastructure/repository/` 和 `internal/application/audit/{port,query}/` 的 Dashboard 读取链路。控制重查询时限，复用当前规则和范围边界。
- [x] 在 `internal/dto/dashboard.go`、`internal/handler/{audit,dashboard}.go` 和 `internal/router/audit.go` 注册 `GET /api/web/v1/audit/stats/dashboard/harness/list?startTime=…&endTime=…`。响应 `data.items` 每项 `name` 为来源；其余 `sessions, segments, toolSessions, toolSegments, toolCalls, batches, multiCallBatches, p50, p90, consecutiveRepeats, countMismatchBatches, idMismatchBatches` 均为计数。更新领域词表并复测。

### Task 2: Agent 入口与展示

- [x] 先为 `web/src/components/dashboard/` 添加展示、空值、提示与按需查询测试，使用 `npm run test -- src/components/dashboard` 观察失败。
- [x] 在 `web/src/lib/{types.ts,api/dashboard.ts}` 同步类型和请求；在 `top-ranking-panel.tsx` 接入 `harness-evaluation.tsx`。原排行保留；展示样本数、每段工具调用和批次、P50/P90、多调用占比、连续重复与两种回传异常，明确不是工具失败率。同步 `web/src/locales/{zh,en,ja}.json` 与 `web/CONTEXT.md`。
- [x] 运行 Web 测试、类型检查和静态检查；验证 360px、空状态与长名称。复核分组与缓存隔离、错误路径和 Git 差异，记录未覆盖条件。
