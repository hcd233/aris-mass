# aris model export：按连接选择协议与行内向导

日期：2026-12-24。产品方向和交互稿已在对话中确认。范围只涉及 `aris model export`。下文的写入边界、错误处理与测试细节是基于现有实现的工程约束。

## 用户目标

首次导出只需选模型、选客户端、接受默认协议。下次补一个模型或刷新规格时，直接确认不能把原连接从 Responses 改回 Chat。用户主动切换时，在写入前看到影响范围，并能无损返回。

协议指 **harness → Aris** 的请求格式，不绑定具体上游。使用已有模型列表和本地配置，不按名称猜协议、不在 `~/.aris/config.json` 保存第二份偏好、不自动拆出多个 provider、不提供逐模型协议控件。不改服务端、Web、`aris status` 或新增命令。

## 交互与视觉

1. 保留 `TerminalIO`、`/dev/tty` 回退、无终端错误与拉取阶段的可取消反馈。表单在当前终端原地更新，不用全屏，不逐行回显已选模型。英文文案，沿用 Aris 陶土橙、成功绿、风险琥珀色与 `◆ ✓ ❯ !`；明暗自适应，`NO_COLOR` 下符号与文字仍能区分状态。
2. **Models**：默认未勾选，方向键移动，空格切换，至少选一项。别名、上下文、输出上限对齐；焦点下方固定一行显示真实上游名和模态，不在宽屏列表常驻上游名。`/` 按别名或真实名搜索，忽略大小写；过滤不改变勾选，空结果提示清除，Esc 先退出搜索再清除过滤。Enter 结束搜索，列表态 Enter 继续。结果按服务器原顺序交付。窄屏优先保留勾选和别名，短屏滚动跟随焦点；按终端显示列宽截断，服务端或文件中的控制字符不可影响终端。始终显示本步键位与选中总数。
3. **Harness**：保持七个目标原顺序。已完成步骤折成一行。选中目标后只读检查它实际会更新的路径和连接。Esc 返回且保留搜索、焦点与勾选；写入前 Ctrl+C 退出不改磁盘。Codex 固定 OpenAI Responses，Claude Code 固定 Anthropic Messages，跳过协议页，沿用原写入语义。
4. **Protocol**：OpenCode、Pi、DSH、Qoder、MiniMax Code 目标为 OpenAI Chat Completions、OpenAI Responses、Anthropic Messages。新连接预选 Chat 标 `Default`；能识别的存量连接预选实际协议标 `Current`，移动光标不改变标记。显示生效请求路径和配置文件，不展示密钥。无风险时 Enter 直接导出。Esc 返回目标页。未知协议、无法明确归属的连接或模型级协议/地址覆盖冲突要点明原因，允许返回，不能猜值覆盖。
5. **Review**：主动切换即确认，即使没影响其他模型。显示目标、连接、文件、`− 原协议 / + 新协议`、已选数、仍保留但受影响的未选模型数和名称。DSH 原有替换清单语义不变；另列将被移除的模型，哪怕协议没变也确认。长列表可滚动，不隐藏确认键。`[y/N]`：只有独立的 y/Y 键执行，Enter、n/N 或 Esc 回协议页，不撤销模型选择，不触发写入。切回原协议重新计算风险。
6. **提交**：确认完成前不创建目录、不更新凭据、不创建备份。预先检查所有路径，失败不得先写其他文件。写入前重新检查目标，发现预览后变化时停止，要求重新选择。通过 `RunCommit` 写入，开始后不再显示可取消；保留 `.bak`、私有权限和单文件原子替换。成功时 `.bak` 为本轮写入前的原件。若替换原文件失败，恢复该文件原先的 `.bak`（此前没有则清理本轮临时备份）；恢复失败须明确报告失败路径和保留的恢复副本，不声称已还原。多文件不宣称事务性，失败须区分已写和未写文件，不回滚其他已成功文件。完成只留简短摘要：客户端、连接、实际协议、已选数、无敏感参数的基地址、配置路径、实际产生的备份。只报告配置写入，不宣称客户端已加载。

## 配置契约

- 目标请求路径为 `/api/openai/v1/chat/completions`、`/api/openai/v1/responses`、`/api/anthropic/v1/messages`。基地址要按目标 SDK 的追加规则生成，不能把最终路径当基地址。协议、适配器、鉴权和地址必须配套改变，不能只换一个字符串。
- Pi：`providers.aris-mass` 的 `api`、`baseUrl`；DSH：`llm-pi-ai` 的 `providers.aris` 下 `api`、`baseURL`，保留 `apiKeyEnv` 和独立凭据文件；MiniMax Code：`custom_provider` 下 `api`、`options.baseURL`，保持 `configuration_source: manual`、手写字段和默认模型。三种协议对应 `openai-completions`、`openai-responses`、`anthropic-messages`。同一网关下非标准 ID 的连接不得因切换而在重导出时被意外接管或复制；不能可靠识别时拒绝覆盖。保持 MiniMax 现有非 Aris Responses 隔离和 YAML 键安全校验。
- OpenCode：保留已识别配置代际，区分 `provider/npm/options` 与 `providers/package/settings`，不双写。核实目标版本的运行时适配器、地址和鉴权后再开放对应选择。保留 `aris-proxy` 迁移和用户手写项。Pi 同样保留旧键迁移。
- Qoder：国际版和国内版路径同时存在时均纳入预检与结果；保留原 provider ID、默认模型和其他配置。不能只靠 OpenAI 的共用地址取遍历首项。多个合法候选先按路径与 ID 明确选择，无法唯一确认时停止。两个文件各自是一条连接。若原协议不同，首项默认 `Keep each connection`：分别沿用文件内原协议，空连接按 Chat 新建。显式选择同一新协议才统一，并按文件列出变化、合并一次确认。厂商 UI 支持不等于本地持久化结构已验证，不能猜测 `type/protocol/authType` 或隐含字段；取得可核对的脱敏样例或等效官方契约后再启用。未证实的组合必须列为未完成，不能静默写 Chat。
- 同一连接的非协议字段沿用既有各目标合并语义，保留价格、模态、推理档位、名称和其他实例。可识别的旧版 Aris 缺省配置按对应旧格式处理，未知显式值不视为空配置。无关连接与手工覆盖不得被误写。

## 验收

测试只用隔离目录、模拟模型服务和非真实密钥。覆盖七个目标、每个可选协议的首次导出和重导出、手工切换后的沿用、同地址多候选、模型级冲突、DSH 删除与凭据、Qoder 两份配置、终端过滤/回退/小窗口/无色、拒绝写入与故障恢复。验证原文件和既有 `.bak` 字节未变及新文件未创建。用实际二进制和伪终端覆盖关键路径。外部客户端加载和网络协议互通须另有实测证据，不能以文件测试代替。

配置依据：[Pi](https://pi.dev/docs/latest/models-configuration)、[DSH](https://raw.githubusercontent.com/deepseek-ai/deepseek-harness/master/packages/llm/llm-pi-ai/README.zh.md)、[OpenCode](https://opencode.ai/docs/providers/)、[Qoder](https://docs.qoder.com/zh/qoder/custom-models)、[MiniMax Code](https://code.minimax.cn/docs/code/account/byok-agent-setup)。

### 配置核对记录

[Pi 的模型 schema](https://pi.dev/schemas/models.schema.json) 与 [OpenCode schema](https://opencode.ai/config.json) 用于验证 CLI 实际导出的三协议文件结构。OpenCode 旧版 Responses 使用 [AI SDK 5 起默认走 Responses 的 OpenAI 适配器](https://ai-sdk.dev/providers/ai-sdk-providers/openai)，旧版 Messages 使用 [Anthropic 适配器](https://ai-sdk.dev/providers/ai-sdk-providers/anthropic)。

Qoder 官方说明只描述界面选项。本次采用[公开的桌面配置记录](https://raw.githubusercontent.com/Scoheart/arca/main/docs/qoder-desktop-models.md)和[实现中的三协议往返用例](https://raw.githubusercontent.com/Scoheart/arca/main/packages/core/src/resources/model/adapters/qoder.rs)核对字段：`type: openai-compatible`，`protocol` 分别为 `openai`、`openai-responses`、`anthropic`，对应 `authType` 为 `bearer`、`bearer`、`api-key`。未用用户本机配置做实测，文件契约不等同于桌面端实际加载和请求互通。
