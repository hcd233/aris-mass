# Moonshot 刷新与保存实施计划

**目标**　在仪表盘、监控、个人资料和 Demo 配置页复用已有的玻璃引擎。参见[设计](../specs/2026-12-12-glass-actions-design.md)。

**实现**　React 19、Base UI 和 Tailwind。按组件分别补 Vitest 测试，再接入 GlassLayer。保留共享 Button 与 useMoonshotGlass 的回退路径。

## 全局约束

不新增依赖，不修改接口、权限与自动刷新调度，不在共享 UI 基础层启用玻璃。

## 复核重点

- 频率菜单用键盘选择后焦点返回触发器，倒计时能重启。
- 主题或动效档位在请求中途切换时保留按钮与请求状态。
- 连点保存只发一次请求，失败后可重试且错误只提示一次。
- 慢请求完成时保留更新的草稿。
- 窄屏三语标签不截断，两个独立按钮的焦点清晰可见。

### Task 1: 刷新组合

- [x] 在 web/src/components/glass/moonshot-glass.test.jsx 中验证刷新组合只用一层玻璃、两个可聚焦按钮和计时环，先运行测试观察失败。
- [x] 在 web/src/components/shared/auto-refresh-button.tsx 接入整组玻璃并复测开关态与回退。

### Task 2: 保存反馈与整体复核

- [x] 先测 web/src/components/shared/save-button.tsx 的状态和降级，再接入 web/src/app/(dashboard)/profile/page.tsx 与 web/src/components/demo-config-card.tsx。
- [x] 检查失败、成功、重复点击、并发编辑与动效切换。验证中英日、窄屏、禁用 WebGL2 和减少动态效果。
- [x] 运行前端全量测试、类型检查、ESLint、Prettier 和 webpack 静态构建。复核后提交 MR。

## 浏览器复测方法

使用静态导出与模拟 API 数据，按以下步骤复测。

1. 监控和仪表盘分别用 Tab 进入频率菜单，方向键选择 10s，确认焦点回到触发器。手动刷新后倒计时环重新开始，选择关闭后环消失。
2. 修改昵称，同一轮触发两次保存。仅发一份 PATCH，原邮箱与头像保留。响应为空对象也应显示已保存。模拟错误后可原地重试。
3. 保存 Demo 配置时修改模块，确认旧响应不覆盖新选择。重试期间切到减少动态效果，检查按钮节点、提交锁、缩放和读屏名称。
4. 在 360px 视口切换中英日文，确认控件完整、宽度稳定。禁用 WebGL2 或切换到 Anthropic 后复测保存与刷新。
5. 个人资料保存成功时，侧栏和资料卡同步更新昵称。分别模拟登录过期和续期成功。前者只出现重新登录的提示，后者保留手动重试入口，均不自动重发 PATCH。
