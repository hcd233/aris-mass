# Moonshot 玻璃交互实现计划

**目标**　完成[交互设计](../specs/2026-12-14-glass-interactions-design.md)中的 13 类场景。
**架构**　React、TypeScript、Base UI 保持语义与业务状态，Moonshot 异步加载固定版 Liquid Glass。沿用静态导出，避免改动 Go、生产配置和上游渲染器。

- [x] 交互基础。在 web/src/components/glass/moonshot-glass.test.jsx 和 lib/motion/tier.test.ts 先验证拉动、触控和降级，确认失败后修改 use-glass-button、tier-store、登录页、portal 和 message-jump-button。重跑这两组测试。
- [x] 选择和弹层。在时间范围、刷新、菜单上验证选择与锚点，复用 SegmentedChoice，给 ui/dropdown-menu 与 ui/popover 增加局部可选玻璃。接入分页、思考强度、语言、刷新、用户行、账户和 CLI。验证关闭、焦点和行数无关的画布数量。
- [x] 表单及请求状态。在 glass 下测试清除、受控开关、复选框、动作状态。接入 profile、dataset、cron、demo-config-card、save-button 和 share-dialog。验证输入法、失败重试与禁用状态。
- [x] 在 web 下运行 npm run lint、npm run format:check、npm run typecheck、npm run test 和 next build --webpack。浏览器覆盖桌面及 375px 触控、键盘、无 WebGL 与减少动态效果。复查焦点、画布释放、接口请求次数和变更范围后提交，向 master 开草稿 MR。
