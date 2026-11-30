// Package constant 客户端模型导出常量
package constant

import "github.com/hcd233/aris-mass/internal/common/enum"

// ClientModelDisplayNameBrands alias 分词 → 品牌惯例写法：只收录首字母大写无法还原的品牌
// （如 deepseek → DeepSeek、mimo → MiMo、gpt → GPT、glm → GLM），其余分词按首字母大写处理
var ClientModelDisplayNameBrands = map[string]string{
	"deepseek": "DeepSeek",
	"glm":      "GLM",
	"gpt":      "GPT",
	"mimo":     "MiMo",
}

// ClaudeCodeEnvKeys Claude Code tier → 环境变量名
const (
	ClaudeTierOpusKey   = "ANTHROPIC_DEFAULT_OPUS_MODEL"
	ClaudeTierSonnetKey = "ANTHROPIC_DEFAULT_SONNET_MODEL"
	ClaudeTierHaikuKey  = "ANTHROPIC_DEFAULT_HAIKU_MODEL"
)

// ClaudeTierOrder / ClaudeTierEnvKeys tier 顺序与对应环境变量
var ClaudeTierOrder = []string{"opus", "sonnet", "haiku"}

// ClientModelPiInputModalities Pi models.json 的 input 仅接受 text/image，其余模态导出时丢弃
var ClientModelPiInputModalities = []string{enum.InputModalityText, enum.InputModalityImage}

// ClientModelOpenCodeBuiltinVariants OpenCode 对 openai-compatible 推理模型自动生成的变体
// （low/medium/high，alias 含 deepseek-v4 时再加 max）；不在模型档位内的需显式 disabled
var ClientModelOpenCodeBuiltinVariants = []string{enum.ReasoningEffortLow, enum.ReasoningEffortMedium, enum.ReasoningEffortHigh, enum.ReasoningEffortMax}

// ClientModelAttachmentModalities 任一命中即开启 OpenCode attachment（附件上传入口）
var ClientModelAttachmentModalities = []string{enum.InputModalityImage, enum.InputModalityPDF}

var ClaudeTierEnvKeys = map[string]string{
	"opus":   ClaudeTierOpusKey,
	"sonnet": ClaudeTierSonnetKey,
	"haiku":  ClaudeTierHaikuKey,
}

// ClientModelExportMessages aris model export 交互文案
const (
	ClientModelExportNonInteractiveMessage = "aris model export requires an interactive terminal"
)
