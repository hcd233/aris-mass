# Liquid Glass 交互回归

在仓库根目录运行。需要 Node.js、Chrome 和已按锁文件安装的 web 依赖。Playwright 仅用于浏览器回归，可安装到独立临时目录。

```sh
rtk env -u NEXT_PUBLIC_API_BASE_URL npm --prefix web run build -- --webpack
browser_deps="$(rtk mktemp -d)"
rtk npm install --prefix "$browser_deps" --no-save --no-package-lock playwright@1.60.0
rtk env NODE_PATH="$browser_deps/node_modules" node --test test/e2e/web_glass/interactions.cjs
```

用 Chrome 的 SwiftShader 运行真实 WebGL2 渲染。页面静态文件来自 web/out，API 请求只走脚本内的模拟数据。触控、显示偏好和 WebGL 禁用由浏览器模拟，未连接真实账户或服务。

用例覆盖两套主题的语言和主题切换、Sweep 遮罩清理、输入框聚焦展开维度建议与选完维度后的值建议液态玻璃下拉、键盘和触控操作、隐藏字段与远程搜索，以及 Moonshot 控件在系统偏好变化时的绘制和清理。登录链路覆盖门户 CTA 的 Sweep 自然导航、登录页离站交接封面、回调页返回揭幕与“滑入控制台”拖动条（含 Anthropic 普通滑块与减少动效降级）。修改布局后还需在 320px、375px 和 768px 宽度检查输入空间与长标签删除按钮。

回归还包括旧账号响应乱序、授权拒绝与残缺回调、资料失败后单独重试、后退缓存恢复、禁用会话存储、快速换肤、确认导航期间的偏好切换、鼠标与模拟触屏拖动、失焦释放、动效限制和脚本加载失败。

首屏体积检查读取六个静态页面直接引用的 JS，按文件去重后分别 gzip 求和，不计按需加载的脚本。阈值按上面的 Webpack 构建设置，更新依赖或调整阈值时请在相同条件下比较改动前后体积。
