# Liquid Glass 源码

取自 [bilalgursen/liquid-glass 的 7780238 版本](https://github.com/bilalgursen/liquid-glass/tree/7780238992b64e7938f45a8273a42c84c7e68f1c/src/components/liquid-glass)，使用 MIT 许可，见同目录 LICENSE。

渲染器、DOM 快照、GlassLayer、GlassLens 和 GlassCard 五个源码文件按上游原样保留。升级时一起替换并保留许可，在上一级 glass 目录维护按需加载与主题适配。门户引导使用 GlassLayer 绘制展开项、GlassCard 绘制演示窗，交互由现有组件处理。

## 接入与回退

业务组件通过 [useMoonshotGlass](../glass/use-moonshot-glass.ts) 按需加载。只有 Moonshot 沉浸档、控件处于活动状态且系统允许透明效果时才发起加载。强制颜色、减少透明度、模块加载失败或 WebGL2 不可用时，原控件继续处理键盘、焦点和请求。切换偏好时只卸载装饰层。

| 使用位置 | 组件 | 维护要点 |
| --- | --- | --- |
| 门户主链接、OAuth 和 Demo 登录、保存 | GlassLayer | 用 useGlassButton 恢复宿主缩放。等待提示不要只依赖宿主阴影 |
| 导航、账户入口、刷新组合、消息跳转 | GlassLayer | 保留原有点击区域与弹窗锚点，组合内各按钮分别显示焦点 |
| 账户偏好、控制台分段选择 | GlassLens | 保留单选语义，拖动只提交一次。强制颜色下通过 aria-checked 标识选中项 |
| 门户四步引导 | GlassLayer、GlassCard | 只绘制展开项和演示窗。玻璃作底层时，在共同容器设置 data-glass-skip，避免把前景文字画入背景 |

复测时在模块加载前、加载中和加载后分别切换显示偏好。观察渲染模块请求、画布数量、当前焦点及业务状态。恢复后应只有一套选中提示。
