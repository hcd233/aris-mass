# Moonshot 局部液态玻璃实施计划

**目标**　为门户和账户菜单增加可降级的真实玻璃效果。

**架构**　使用 React 19 客户端 Hook 延迟加载独立源码，沿用 Next.js 静态导出、Base UI 和 Tailwind v4。详见[设计](../specs/2026-12-12-moonshot-liquid-glass-design.md)。

## 全局约束

仅增强 Moonshot 的 immersive 档。保持原链接、焦点、键盘与本地化语义。不引入新的 npm 依赖。测试在 web 下运行。

## 评审重点

首帧主链接不能被延迟。切换主题或档位必须撤销特效。无 WebGL2 的浏览器仍能工作。按钮不叠加磁吸。两个单选组独立且始终只有一个选中项。

### Task 1: 门户导航与主按钮

- [x] 在 src/components/glass/moonshot-glass.test.jsx 验证导航、两处主按钮、次链接与回退路径，运行 npm test -- moonshot-glass 观察失败。
- [x] 在 src/components/liquid-glass 保留上游源码，在 src/components/glass/use-moonshot-glass.ts 封装 useMoonshotGlass()，返回可用的渲染组件或 null。
- [x] 在 src/components/portal/portal-hero.tsx 和 portal-closing.tsx 共用 PortalActions，调整 src/components/motion/interaction-layer.tsx 及 src/styles/motion-moonshot.css 的反馈互斥和焦点。
- [x] 运行 npm test -- moonshot-glass portal-access-first，验证首帧、分流和开关。

### Task 2: 账户偏好与整体验证

- [x] 在同一测试中断言单选语义和唯一高亮，运行 npm test -- moonshot-glass 观察失败。
- [x] src/components/capsule-switch.tsx 使用任务一的 useMoonshotGlass()，保留选中元素的原点、键盘和工具提示。
- [x] 运行 npm run typecheck、npm run lint、npm run format:check、npm test 和静态导出。通过浏览器检查两套主题、无 WebGL2、三语、窄屏、按键和鼠标。

### 交互回归

在支持 WebGL2 的桌面浏览器下使用 Moonshot 和 immersive，对生产静态导出做以下检查。

- [x] 延迟玻璃脚本响应，将指针停在首屏主按钮边缘。放行脚本后保持指针静止，确认按钮不再包含 `data-magnetic-active` 和 `--mag-x`、`--mag-y`。
- [x] 让主链接获得焦点并进入悬停缩放。开启系统的减少动态效果，确认原链接仍有焦点、内联 `scale` 已清空。
- [x] 在账户菜单未选中的语言格内横向拖动 7px 后松手。确认只发起一次语言转场、只写入一次语言偏好。跨格拖动、方向键、Home、End 仍能正确改变选中项。
