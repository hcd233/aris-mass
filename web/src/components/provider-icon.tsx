"use client";

// 只引各品牌的 Mono 组件：`@lobehub/icons` 的命名导出是复合组件（Mono 上挂着
// Avatar / Combine / Text，后者依赖 antd-style），从包入口导入会把整套变体打进首屏
// （约 110 KB gzip）。各品牌 index.js 的默认导出就是 Mono，渲染结果不变。
import OpenAI from "@lobehub/icons/es/OpenAI/components/Mono";
import DeepSeek from "@lobehub/icons/es/DeepSeek/components/Mono";
import Google from "@lobehub/icons/es/Google/components/Mono";
import Anthropic from "@lobehub/icons/es/Anthropic/components/Mono";
import Claude from "@lobehub/icons/es/Claude/components/Mono";
import ClaudeCode from "@lobehub/icons/es/ClaudeCode/components/Mono";
import Codex from "@lobehub/icons/es/Codex/components/Mono";
import OpenCode from "@lobehub/icons/es/OpenCode/components/Mono";
import Qoder from "@lobehub/icons/es/Qoder/components/Mono";
import Pi from "@lobehub/icons/es/Pi/components/Mono";
import Azure from "@lobehub/icons/es/Azure/components/Mono";
import Aws from "@lobehub/icons/es/Aws/components/Mono";
import Bedrock from "@lobehub/icons/es/Bedrock/components/Mono";
import Zhipu from "@lobehub/icons/es/Zhipu/components/Mono";
import ZAI from "@lobehub/icons/es/ZAI/components/Mono";
import Minimax from "@lobehub/icons/es/Minimax/components/Mono";
import Moonshot from "@lobehub/icons/es/Moonshot/components/Mono";
import Meta from "@lobehub/icons/es/Meta/components/Mono";
import Mistral from "@lobehub/icons/es/Mistral/components/Mono";
import Cohere from "@lobehub/icons/es/Cohere/components/Mono";
import Perplexity from "@lobehub/icons/es/Perplexity/components/Mono";
import Grok from "@lobehub/icons/es/Grok/components/Mono";
import XAI from "@lobehub/icons/es/XAI/components/Mono";
import Qwen from "@lobehub/icons/es/Qwen/components/Mono";
import Yi from "@lobehub/icons/es/Yi/components/Mono";
import Baidu from "@lobehub/icons/es/Baidu/components/Mono";
import Tencent from "@lobehub/icons/es/Tencent/components/Mono";
import ByteDance from "@lobehub/icons/es/ByteDance/components/Mono";
import Doubao from "@lobehub/icons/es/Doubao/components/Mono";
import HuggingFace from "@lobehub/icons/es/HuggingFace/components/Mono";
import Ollama from "@lobehub/icons/es/Ollama/components/Mono";
import Github from "@lobehub/icons/es/Github/components/Mono";
import OpenRouter from "@lobehub/icons/es/OpenRouter/components/Mono";
import SiliconCloud from "@lobehub/icons/es/SiliconCloud/components/Mono";
import Hunyuan from "@lobehub/icons/es/Hunyuan/components/Mono";
import Volcengine from "@lobehub/icons/es/Volcengine/components/Mono";
import Stepfun from "@lobehub/icons/es/Stepfun/components/Mono";
import Infinigence from "@lobehub/icons/es/Infinigence/components/Mono";
import ZeroOne from "@lobehub/icons/es/ZeroOne/components/Mono";
import Spark from "@lobehub/icons/es/Spark/components/Mono";
import Wenxin from "@lobehub/icons/es/Wenxin/components/Mono";
import Baichuan from "@lobehub/icons/es/Baichuan/components/Mono";
import InternLM from "@lobehub/icons/es/InternLM/components/Mono";
import XiaomiMiMo from "@lobehub/icons/es/XiaomiMiMo/components/Mono";
import Nvidia from "@lobehub/icons/es/Nvidia/components/Mono";
import { findProviderKey, type ProviderKey } from "@/lib/provider-key";
import { cn } from "@/lib/utils";

type IconComponent = React.ComponentType<{
  size?: number | string;
  className?: string;
  style?: React.CSSProperties;
  "aria-hidden"?: boolean;
}>;

const providerMap: Record<ProviderKey, IconComponent> = {
  openai: OpenAI,
  anthropic: Anthropic,
  claudecode: ClaudeCode,
  claude: Claude,
  codex: Codex,
  opencode: OpenCode,
  qoder: Qoder,
  pi: Pi,
  deepseek: DeepSeek,
  google: Google,
  gemini: Google,
  azure: Azure,
  aws: Aws,
  bedrock: Bedrock,
  zhipu: Zhipu,
  chatglm: ZAI,
  zai: ZAI,
  glm: ZAI,
  minimax: Minimax,
  moonshot: Moonshot,
  kimi: Moonshot,
  meta: Meta,
  mistral: Mistral,
  cohere: Cohere,
  perplexity: Perplexity,
  grok: Grok,
  xai: XAI,
  qwen: Qwen,
  yi: Yi,
  baidu: Baidu,
  tencent: Tencent,
  bytedance: ByteDance,
  doubao: Doubao,
  huggingface: HuggingFace,
  ollama: Ollama,
  github: Github,
  openrouter: OpenRouter,
  siliconcloud: SiliconCloud,
  silicon: SiliconCloud,
  hunyuan: Hunyuan,
  hy: Hunyuan,
  volcengine: Volcengine,
  stepfun: Stepfun,
  infinigence: Infinigence,
  zeroone: ZeroOne,
  spark: Spark,
  wenxin: Wenxin,
  baichuan: Baichuan,
  internlm: InternLM,
  nvidia: Nvidia,
  xiaomimimo: XiaomiMiMo,
  mimo: XiaomiMiMo,
  gpt: OpenAI,
  o1: OpenAI,
  o3: OpenAI,
  dall: OpenAI,
  tts: OpenAI,
  whisper: OpenAI,
  gemma: Google,
  palm: Google,
  command: Cohere,
};

export function ProviderIcon({
  protocol,
  size = 14,
  className,
  decorative,
}: {
  protocol: string;
  size?: number;
  className?: string;
  /** 旁边已有可见文字时传入：对读屏器隐藏图标内置的 <title>，避免重复朗读。 */
  decorative?: boolean;
}) {
  const providerKey = findProviderKey(protocol);
  const Icon = providerKey ? providerMap[providerKey] : HuggingFace;
  return (
    <Icon size={size} className={cn("shrink-0", className)} aria-hidden={decorative || undefined} />
  );
}
