# Agent 连接联合验收

本目录验证协议 v2 下的本机原生会话、v1 兼容和在线读取边界。所有自动化用例都使用合成数据。浏览器持测试账号的 JWT，设备凭据和 API Key 只交给临时 CLI。无需登录 OAuth、配置模型密钥或准备个人会话。

## 复跑

从仓库根目录执行。需要 Go、SQLite 所需的 CGO 工具链、可执行的临时目录、POSIX sh 和 Python 3 标准库。Go 用例在进程内启动隔离的 miniredis，无需安装或启动 Redis 服务。

只跑非浏览器用例时，不必构建网页。Go 编译需要可嵌入的 `internal/web/dist`，下面的占位文件仅供缺少构建产物的测试环境使用。

```sh
if ! rtk proxy test -e internal/web/dist/index.html; then
  rtk mkdir -p internal/web/dist
  rtk touch internal/web/dist/index.html
fi
rtk proxy go test -count=1 -v -timeout=240s -skip '^TestAgentBrowser(Resume|Models)$' ./test/e2e/agent_connection/
```

浏览器用例还需要 Node.js、已安装依赖的 `web/`、Playwright 和浏览器。若 Node 已能解析 `playwright`，直接使用现有环境。否则可以在独立临时目录安装，避免更改项目依赖。已有系统 Chrome 时可省略最后一行。

```sh
browser_deps="$(rtk proxy mktemp -d)"
rtk proxy npm install --prefix "$browser_deps" --no-save playwright@1.60.0
export NODE_PATH="$browser_deps/node_modules"
rtk proxy "$browser_deps/node_modules/.bin/playwright" install chromium
```

准备好上述 Go 编译环境后，导出同源页面并运行完整验收：

```sh
rtk proxy env -u NEXT_PUBLIC_API_BASE_URL npm --prefix web run build -- --webpack
rtk proxy go test -v -count=1 -timeout=360s ./test/e2e/agent_connection
rtk proxy node --test test/e2e/agent_connection/web.cjs
```

两条验收命令串行执行，检查各目标用例的 `PASS` 和实际执行日志。缺少连接页导出、Node、Playwright 或浏览器时，`TestAgentBrowserResume` 和 `TestAgentBrowserModels` 会打印原因并跳过。缺少 Python 3、浏览器启动异常或页面断言失败都会报错。独立的 `web.cjs` 直接依赖 Playwright。专项验收必须实跑，包级 `ok` 可能包含跳过的用例。

PR 的 `go-lint` 运行本包所有非浏览器用例，逐项核对 HTTP、清单、调度、追加、回放、跨实例恢复和模型往返测试；缺失任一组或跳过任一子用例都会使检查失败。浏览器用例保留为本地专项。

## 测试覆盖

| 入口 | 验证方式 |
| --- | --- |
| [协议样例](fixtures/requests/resume.json) 与 `TestAgentHTTP` | 合成请求配合真实 Fiber 路由、鉴权和隔离的 miniredis，核对账号、设备、输入约束、流式响应与 JWT 到期。 |
| [web.cjs](web.cjs) | Playwright 操作导出页面，本机提供受控 API 响应。覆盖六种宽度、三种语言、两套主题、菜单、滚动、跨断点阅读和双标签页下的账号切换及同账号凭据更新。 |
| [TestAgentResumeAcrossReplicas](resume_test.go) | 两个独立 Fiber 实例各用独立的测试 SQLite，共享一个仅监听回环的 miniredis。实际构建并运行 `aris`，由 [native.py](fixtures/native.py) 在隔离 HOME 内模拟 Codex app-server 与 Pi RPC。故意丢弃提交、领取及第 4 条事件的成功回执，分别及组合验证跨实例续读和原生调用次数。另测归档时仍有读者、同名目标、换批次、撤销密钥、下线和存储故障。 |
| [TestAgentBrowserResume](browser_test.go) 与 [browser.cjs](browser.cjs) | 在上面的双实例环境中提供同源 `/web/agent/connections/`。浏览器向 A 提交，向 B 查询和读流。用管道控制 CLI 和受控工具，逐项比对请求、页面、守护进程状态、两种工具的调用记录和文件。 |
| [TestAgentModelRoundTrip](models_test.go) | 两种工具先明确返回不支持枚举，再切换隔离 HOME 中的模型夹具。新建时同时丢三类成功回执；续聊在两次同名工具开始后断流，比对跨实例续读、完整回放和原生历史。执行进程撤回 high 时返回 `target_changed`，不发起第四次推理。检查 API、日志及 CLI 状态无合成敏感标记。 |
| [TestAgentBrowserModels](browser_test.go) | 真实导出页选 A/low 新建，切 B/high 续聊；检查实时工具、公开思考、离线本地展开和刷新零内容请求。过回放期后上线只读原生历史，再次发送沿用 B/high。两种工具各三次实际调用，始终落在同一原生会话。 |

### 模型与有序消息

- 复用[请求语料](fixtures/requests/models.json)和[原生消息](fixtures/parts.json)。Codex 的 `turn/start` 使用原生模型标识而非目录 ID，第二轮改派到 C 只影响展示。Pi 的同名同 ID 模型分别属于 `stub` 和 `other`，以 `prompt` 时的实际模型和 `thinkingLevel` 核对。测试不修改全局设置。
- 第二轮依次出现正文、Codex 公开摘要或 Pi 公开思考、两次 `read`。第二次先完成，输入和结果分别留在 `first.txt`、`second.txt` 的原位置。合成内部推理、签名、配置、工具私有字段不应进入展示。独立页面测试另在 320、390、768、1280 宽度覆盖中英日、明暗主题、触屏、键盘、搜索重置及长模型名和长工具输出。

### 断网、关页和停机

1. 工具在第 3 条事件后暂停。关页时守护进程仍在运行，放行后任务完成。重开页没有原来的消息内存，从 `after=0` 回放。同页短断网时保留已应用的前三条，恢复连接后从 `after=3` 补读。两条路径都只提交一次原生提问，完整回答为“重连时跳过了离线期间的消息。”。
2. 设备明确停机或满 60 秒没有心跳后，页面只查机器状态，冻结现有内容。重开即使记有旧任务 ID，也不读清单、摘要、回放或历史。已知 ID 查询、重复提交和新订阅返回 `10009`；已打开的流停止新增读取。原设备上线且完成目录同步后，才按完整目标恢复另一浏览器的最新生成。生成终态保留 24 小时，历史任务保留 10 分钟。测试删除 miniredis 中的任务和事件模拟过期，上线后重读本机，不回退到更旧的生成任务。
3. 新建成功后，若已绑定的同一会话仍显示空操作权限，页面等待 1 秒再核对一次在线清单，之后由常规 15 秒刷新接管。同一启动批次重扫失败时保留已完整发布的清单并限制写入；新批次首扫失败时不可读取上一批次清单。其他工具仍可用。浏览器只保存当前账号的定位字段，切换账号后忽略旧请求迟到的结果。
4. 手动停止正在生成的设备，停机重载只显示离线提示；重启后才能核实中断状态并显示核对本机结果的提示。停机重载、重启重载均不重发。测试也核对离线后旧批次轮询收到业务码 `10009`，关闭共享的 miniredis 后两个副本均返回 `10000`。

### 并行会话与账号切换

- Codex 和 Pi 各暂停会话 A 的首段回复，在同一工具中新建 B，等清单复核后给 B 改名，再恢复 A 并从另一实例续读。写入中的会话在重扫期间不获得新权限，Pi 的后续操作只接受原文件经回读验证的更新。
- 另一标签切换账号时，即使本页尚未选设备，也先暂停读写并复核身份。同账号更新凭据时保留草稿。发送后切换会话会独立核实原任务，只清除原会话中尚未改动的已受理文本。首次读取历史若明确被限流，手动刷新可重试。受理结果未知时继续按原任务 ID 核实。
- Codex 成功终态要求本轮有已落盘、可显示且能可靠关联的回复。公开摘要或工具调用也可以独立构成回复；只有提问或隐藏内容不算成功。

## 本机操作与恢复

在可信账号下通过 `aris init` 配置服务，从允许工具操作的目录运行 `aris agent start`。先核对目标服务地址和本机工具权限。关闭终端或网页后守护进程继续运行，使用 `aris agent status` 查看状态，使用 `aris agent stop` 主动停止。网页可选择启动目录或原生工具发现的工作目录，首条提问会创建会话。工具仍按本机权限执行，可能修改文件。

同一账号下的同一任务在有效期内幂等受理，同一启动批次内避免重复执行。若原生进程异常退出、设备停机或共享存储丢失，最终写入结果可能无法确认。先检查本机会话及工作目录，再决定是否重新发起。其他终端或程序可能不遵守本机锁，请避免同时写入。

删除确认会把会话移至本机归档，取消不会改动文件。测试还会在当前会话生成期间归档另一会话，检查草稿不变、旧任务不可读，停机后恢复夹具再重读历史。

- **Codex** 使用工具自己的归档与恢复功能。注意关联子线程可能一起受影响。受控工具中的 `.archived` 文件仅用于测试。
- **Pi** 将普通 JSONL 文件按原相对路径移至同级私有目录 `<sessionRoot>.aris-archive`，目录权限为 `0700`，只允许同文件系统内移动且不覆盖已有文件。会话根依次取 `PI_CODING_AGENT_SESSION_DIR`、`$PI_CODING_AGENT_DIR/sessions`、`~/.pi/agent/sessions`。恢复前停止守护进程和相关 Pi 进程，核对原路径为空，按原相对路径将文件移回活动目录，再启动守护进程核对历史。

## 兼容范围与实测记录

2026 年 12 月 25 日的 v2 联合验收使用 macOS arm64、Go 1.25.1、Redis 7.2.17、Python 3.12.7、Node 22.24.0、Playwright 1.60.0 和 Chrome 159.0.8154.113。CLI、API、Redis 和静态导出页面为实际运行，Codex 与 Pi 为协议模拟进程，不调用付费模型。

以下为 2026 年 12 月 24 日的原有兼容记录，不代表 v2 实机验证。当时在 macOS arm64 上使用 Go 1.25.1、Redis 8.12.2、Python 3.9.6、Node 26.13.1、Playwright 1.66.1 和 Chrome 159.0.8154.113。实机工具只连接本机回环的合成模型，使用独立 HOME、项目和配置。实机验证单独执行，仓库自动化默认使用受控工具。

| 环境 | 实际验证结果 |
| --- | --- |
| macOS arm64，真实 Chrome 与受控工具 | 上述双实例流程均通过。两种工具各收到 6 次预期提问。覆盖生成中关页、断网、停机、取消删除、归档及恢复，另测扫描失败与跨账号迟到结果。 |
| macOS arm64，Codex `0.180.0-alpha.5` | 真实 app-server 配合回环 Responses 接口。适配器新建、历史 2 条、续写、历史 4 条、改名和归档通过。 |
| macOS arm64，Pi `1.6.1` | 真实 RPC 和 v3 JSONL 配合回环 Chat 接口。适配器新建、续写、切分支后仅展示当前分支、改名、归档及原路径恢复通过。另测收到部分回复后 429 重试，前后两次尝试使用不同消息 ID，仅一次成功终态。 |
| macOS arm64，Codex `0.180.0-alpha.5.1` 和 Pi `1.6.1` | 真实 Chrome、两个 API 实例和真实守护进程联调通过。两种工具各从空目录新建、读历史、完成后关页重开、续写、改名、归档。各两次回环模型调用，分别从本机归档读回第二问与完整回答。 |
| macOS amd64、Linux amd64 和 arm64 | 仅验证 `CGO_ENABLED=0` 交叉编译客户端。未在这些平台运行浏览器或原生工具。 |

Codex 写能力要求 0.x 系列次版本至少为 180，且能识别配置。读取历史需要分页及完整条目接口。0.179 与 0.181 的兼容行为只用协议夹具验证。实时增量可能先于原生可见性决定到达，迟到的隐藏标记会终止转发，已交付片段无法撤回。

Pi 在 1.6.1 及同一 1.6 系列的后续补丁版本探测写能力。未选择模型时不提供新建及发送。其他可识别版本只读兼容的 v3 历史。跨文件系统拒绝移动用注入的 `EXDEV` 验证。以本机探测出的可用操作为准，未覆盖所有版本、外部并发写入和真实模型服务。
