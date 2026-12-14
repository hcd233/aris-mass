# Liquid Glass 源码

取自 [bilalgursen/liquid-glass 的 7780238 版本](https://github.com/bilalgursen/liquid-glass/tree/7780238992b64e7938f45a8273a42c84c7e68f1c/src/components/liquid-glass)，使用 MIT 许可，见同目录 LICENSE。

渲染器、DOM 快照、GlassLayer、GlassLens、GlassCard、GlassPopup 及 controls/glass 下的四个渲染文件按上游原样保留（controls/glass/runtime.ts 仅为上下文丢失回退增加了 `contextChange` 通知）。升级时一起替换并保留许可。上一级 glass 目录维护按需加载、主题适配和 Base UI 对接。开关与复选框的绘制适配自同版本 Switch 和 Checkbox，沿用现有控件的受控值、事件和焦点。

## 接入与回退

业务组件通过 [useMoonshotGlass](../glass/use-moonshot-glass.ts) 按需加载。只增强 Moonshot 沉浸档和仅因触控进入轻量档的活动控件。省流量、低配、减少动效、强制颜色、减少透明度、模块加载失败或 WebGL2 不可用时保留普通控件。切换偏好时只卸载装饰层。

| 使用位置 | 组件 | 维护要点 |
| --- | --- | --- |
| 门户主链接、登录、保存、创建分享 | GlassLayer、GlassSwap | 卸载时恢复宿主缩放与位移。只有增强后的主链接关闭原生拖放。成功反馈期间保持防重 |
| 导航、刷新组合、消息跳转 | GlassLayer | 保持定位，手动刷新图标与频率菜单独立反馈 |
| 账户偏好、分段选择和时间预设 | GlassLens | 保留单选语义，拖动只提交一次。自定义日期独立于预设 |
| 门户四步引导、分享弹窗 | GlassLayer、GlassCard | 展开和收起复用表面。设置 data-glass-skip 避免把前景文字画入背景 |
| 昵称、模型过滤 | GlassLayer | 输入法组合期间隐藏清空键，清空后恢复焦点 |
| 计划任务、Demo 模块 | controls/glass | 独立按需加载专用渲染器，只在画布绘制后隐藏原指示器 |
| 语言、刷新间隔、分页、思考强度、用户行、账户和安装命令 | GlassPopup | Base UI 等待根动画，glass-hold 的结束事件释放根动画。行菜单只在打开至退场期间挂载画布 |

运行[浏览器回归](../../../../test/e2e/web_glass/README.md)。复测时在模块加载前、加载中和加载后分别切换显示偏好。观察渲染模块请求、画布数量、当前焦点及业务状态。恢复后应只有一套选中提示。
