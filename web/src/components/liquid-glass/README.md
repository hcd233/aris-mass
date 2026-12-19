# Liquid Glass 源码

取自 [bilalgursen/liquid-glass 的 ce60ac1 版本](https://github.com/bilalgursen/liquid-glass/tree/ce60ac1563d41a28db965233eeb793e6608b7774/src/components/liquid-glass)。升级时一并保留同目录的 MIT 许可与波纹文件中的署名。

- 引擎、GlassLayer、GlassLens、GlassCard 及其波纹和聚拢渲染文件与上游一致；`glass-sweep.ts`、`dom-snapshot.ts`、`glass-wave-renderer.ts` 保留项目扩展（见下），升级上游时同步保留。
- `glass-popup.tsx` 在清理锚点时重置绘制状态，保证系统偏好恢复后能重新显示。
- `glass-sweep.ts` 保留 `bare` 选项（项目扩展）：不拍 `drawDom` 双页快照、跳过透镜与渐进模糊，只画波色/边缘/粒子，波画布像素比上限 1.5；新旧页面由 View Transition 快照承接。另有 `replace` 选项（项目扩展）：仅前后两段都声明 `replace: true` 时允许替换。偏好切换可互相打断并播放完整 Wave，登录及站内导航使用 `bare` 且不可被替换；升级上游时保留这两处分支。
- `glass-wave-renderer.ts` 保留性能扩展（外观不变）：环形的角度弯曲改用三角多项式与每帧 `uTilt` / `uRing` uniform，去掉逐像素 `atan` / `sin`；片段着色器对波带与屏幕边缘之外（且无重力阶段）的像素提前透明退出；高斯模糊改为对称采样并在 `±3σ` 处提前结束循环；边缘厚度用 512 点条纹纹理 `uRimTex` 采样代替逐像素累加 7 个 lump 的 `exp`。高分辨率（4K）屏幕上这四项是主要填充率开销。
- `dom-snapshot.ts` 保留性能扩展（像素一致）：未传 `found` 时按盒子先过滤视口外 / 无盒子的子节点，再读取样式；每个元素的 SVG 变体保留最近 4 份，并按 data URL 复用解码后的图片，减少反复切换主题时的重建与 `getImageData` 探针。
- `controls/glass` 沿用 [7780238 版本](https://github.com/bilalgursen/liquid-glass/tree/7780238992b64e7938f45a8273a42c84c7e68f1c/src/components/liquid-glass/controls/glass)，其中 `runtime.ts` 增加了上下文变化的 `contextChange` 通知。开关与复选框沿用 Base UI 的受控值、事件和焦点。
- `glass-slide-to-confirm.tsx` 自上游逐字复制（MIT — https://github.com/bilalgursen/liquid-glass），用于登录完成后的滑入控制台；不在本项目内修改。

## 接入与渲染

设备和辅助功能信号独立于 WebGL。控件先提供原生交互，符合条件时按需载入渲染器。偏好控件在悬停或聚焦时预热，登录按钮在请求授权地址时预热。分块加载失败或冷启动超过 120 ms 时直接执行操作。两个主题都使用 [Sweep](https://liquidglass.onemorethink.dev/docs/sweep) 和筛选值建议的 GlassPopup。其他控件通过 [useMoonshotGlass](../glass/use-moonshot-glass.ts) 在 Moonshot 下启用。按[布局指南](https://liquidglass.onemorethink.dev/docs/layout)为相邻控件留出间距，保持触发器周围可见。

动效档位和系统偏好共用一组监听。仅因触控进入轻量档时保留局部反馈。省流量、低配、减少动效、强制颜色、减少透明度或 WebGL2 不可用时关闭玻璃绘制，保留键盘、焦点与业务交互。页面转场还需要浏览器支持 View Transitions。

| 使用位置 | 组件 | 维护要点 |
| --- | --- | --- |
| 语言、主题 | Sweep | 在悬停或聚焦偏好控件时调用 `warmSweep`，由 [changePreference](../../lib/motion/preference-sweep.ts) 在 `change` 中同步提交新画面。无法启动转场时直接提交 |
| 筛选 | GlassPopup | 聚焦输入框时展开普通 Combobox 维度建议；仅在输入 `key:` 的值编辑态挂载不可见锚点与玻璃表面，锚点不绘制触发端玻璃，输入框始终保持普通样式；选择维度或关键词建议时不使用玻璃 |
| 门户主链接、登录、保存、创建分享 | GlassLayer、GlassSwap | 卸载时恢复宿主缩放与位移。只有增强后的主链接关闭原生拖放。成功反馈期间保持防重 |
| 登录完成滑入控制台 | GlassSlideToConfirm | 拖动确认后触发 sweepPage 进入控制台；Moonshot 玻璃、Anthropic 纸墨普通滑块 |
| 导航、刷新组合、消息跳转 | GlassLayer | 保持定位，手动刷新图标与频率菜单独立反馈 |
| 账户偏好、分段选择和时间预设 | GlassLens | 保留单选语义，拖动只提交一次。自定义日期独立于预设 |
| 门户四步引导、分享弹窗 | GlassLayer、GlassCard | 展开和收起复用表面。设置 data-glass-skip 避免把前景文字画入背景 |
| 昵称、模型过滤 | GlassLayer | 输入法组合期间隐藏清空键，清空后恢复焦点 |
| 计划任务、Demo 模块 | controls/glass | 专用渲染器只在画布绘制后隐藏原指示器 |
| 语言、刷新间隔、分页、思考强度、用户行、账户和安装命令 | GlassPopup | Base UI 等待根动画，glass-hold 的结束事件释放根动画。行菜单只在打开至退场期间挂载画布 |

运行[浏览器回归](../../../../test/e2e/web_glass/README.md)。复测时切换显示偏好，检查画布数量、当前焦点和业务状态。恢复后应只有一套选中提示，转场结束后不应残留遮罩。
