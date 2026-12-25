package hyperbrowser

// The constants below are the models each agent accepts. The types are strings,
// so a model released after this version of the SDK can be used by its name.

// HyperAgentLLM is a model for HyperAgent.
type HyperAgentLLM string

const (
	HyperAgentLLMGPT6_2Sol           HyperAgentLLM = "gpt-6.2-sol"
	HyperAgentLLMGPT6_1Terra         HyperAgentLLM = "gpt-6.1-terra"
	HyperAgentLLMGPT6Luna            HyperAgentLLM = "gpt-6-luna"
	HyperAgentLLMGPT5_6Luna          HyperAgentLLM = "gpt-5.6-luna"
	HyperAgentLLMGPT5_5              HyperAgentLLM = "gpt-5.5"
	HyperAgentLLMGPT5_2              HyperAgentLLM = "gpt-5.2"
	HyperAgentLLMGPT5_1              HyperAgentLLM = "gpt-5.1"
	HyperAgentLLMGPT5                HyperAgentLLM = "gpt-5"
	HyperAgentLLMGPT5Mini            HyperAgentLLM = "gpt-5-mini"
	HyperAgentLLMGPT4o               HyperAgentLLM = "gpt-4o"
	HyperAgentLLMGPT4oMini           HyperAgentLLM = "gpt-4o-mini"
	HyperAgentLLMGPT4_1              HyperAgentLLM = "gpt-4.1"
	HyperAgentLLMGPT4_1Mini          HyperAgentLLM = "gpt-4.1-mini"
	HyperAgentLLMClaudeSonnet5       HyperAgentLLM = "claude-sonnet-5"
	HyperAgentLLMClaudeSonnet4_6     HyperAgentLLM = "claude-sonnet-4-6"
	HyperAgentLLMClaudeHaiku5_5      HyperAgentLLM = "claude-haiku-5-5"
	HyperAgentLLMGemini2_5Flash      HyperAgentLLM = "gemini-2.5-flash"
	HyperAgentLLMGemini4Hydrogen     HyperAgentLLM = "gemini-4-hydrogen"
	HyperAgentLLMGemini3_8Flash      HyperAgentLLM = "gemini-3.8-flash"
	HyperAgentLLMGemini3_7Flash      HyperAgentLLM = "gemini-3.7-flash"
	HyperAgentLLMGemini3FlashPreview HyperAgentLLM = "gemini-3-flash-preview"
)

// BrowserUseLLM is a model for Browser Use.
type BrowserUseLLM string

const (
	BrowserUseLLMGPT6_1Terra         BrowserUseLLM = "gpt-6.1-terra"
	BrowserUseLLMGPT6Luna            BrowserUseLLM = "gpt-6-luna"
	BrowserUseLLMGPT5                BrowserUseLLM = "gpt-5"
	BrowserUseLLMGPT5Mini            BrowserUseLLM = "gpt-5-mini"
	BrowserUseLLMGPT4o               BrowserUseLLM = "gpt-4o"
	BrowserUseLLMGPT4oMini           BrowserUseLLM = "gpt-4o-mini"
	BrowserUseLLMGPT4_1              BrowserUseLLM = "gpt-4.1"
	BrowserUseLLMGPT4_1Mini          BrowserUseLLM = "gpt-4.1-mini"
	BrowserUseLLMClaudeSonnet5       BrowserUseLLM = "claude-sonnet-5"
	BrowserUseLLMClaudeSonnet4_6     BrowserUseLLM = "claude-sonnet-4-6"
	BrowserUseLLMClaudeHaiku5_5      BrowserUseLLM = "claude-haiku-5-5"
	BrowserUseLLMGemini4Hydrogen     BrowserUseLLM = "gemini-4-hydrogen"
	BrowserUseLLMGemini3_8Flash      BrowserUseLLM = "gemini-3.8-flash"
	BrowserUseLLMGemini3_5FlashLite  BrowserUseLLM = "gemini-3.5-flash-lite"
	BrowserUseLLMGemini3FlashPreview BrowserUseLLM = "gemini-3-flash-preview"
	BrowserUseLLMGemini2_0Flash      BrowserUseLLM = "gemini-2.0-flash"
	BrowserUseLLMGemini2_5Flash      BrowserUseLLM = "gemini-2.5-flash"
	BrowserUseLLMGemini2_5Pro        BrowserUseLLM = "gemini-2.5-pro"
)

// ClaudeComputerUseLLM is a model for Claude computer use.
type ClaudeComputerUseLLM string

const (
	ClaudeComputerUseLLMClaudeOpus5_6           ClaudeComputerUseLLM = "claude-opus-5-6"
	ClaudeComputerUseLLMClaudeOpus5_5           ClaudeComputerUseLLM = "claude-opus-5-5"
	ClaudeComputerUseLLMClaudeFable5_2          ClaudeComputerUseLLM = "claude-fable-5-2"
	ClaudeComputerUseLLMClaudeFable5_1          ClaudeComputerUseLLM = "claude-fable-5-1"
	ClaudeComputerUseLLMClaudeOpus5             ClaudeComputerUseLLM = "claude-opus-5"
	ClaudeComputerUseLLMClaudeOpus4_5           ClaudeComputerUseLLM = "claude-opus-4-5"
	ClaudeComputerUseLLMClaudeOpus4_6           ClaudeComputerUseLLM = "claude-opus-4-6"
	ClaudeComputerUseLLMClaudeOpus4_7           ClaudeComputerUseLLM = "claude-opus-4-7"
	ClaudeComputerUseLLMClaudeOpus4_8           ClaudeComputerUseLLM = "claude-opus-4-8"
	ClaudeComputerUseLLMClaudeHaiku5_5          ClaudeComputerUseLLM = "claude-haiku-5-5"
	ClaudeComputerUseLLMClaudeHaiku4_5_20251001 ClaudeComputerUseLLM = "claude-haiku-4-5-20251001"
	ClaudeComputerUseLLMClaudeSonnet5_6         ClaudeComputerUseLLM = "claude-sonnet-5-6"
	ClaudeComputerUseLLMClaudeSonnet5_5         ClaudeComputerUseLLM = "claude-sonnet-5-5"
	ClaudeComputerUseLLMClaudeSonnet5           ClaudeComputerUseLLM = "claude-sonnet-5"
	ClaudeComputerUseLLMClaudeSonnet4_6         ClaudeComputerUseLLM = "claude-sonnet-4-6"
)

// CUALLM is a model for OpenAI computer use.
type CUALLM string

const (
	CUALLMComputerUsePreview CUALLM = "computer-use-preview"
	CUALLMGPT6_3Astra        CUALLM = "gpt-6.3-astra"
	CUALLMGPT6_2Astra        CUALLM = "gpt-6.2-astra"
	CUALLMGPT6_2Sol          CUALLM = "gpt-6.2-sol"
	CUALLMGPT6Astra          CUALLM = "gpt-6-astra"
	CUALLMGPT6_1Sol          CUALLM = "gpt-6.1-sol"
	CUALLMGPT6_1Terra        CUALLM = "gpt-6.1-terra"
	CUALLMGPT6Sol            CUALLM = "gpt-6-sol"
	CUALLMGPT6Luna           CUALLM = "gpt-6-luna"
	CUALLMGPT5_6Sol          CUALLM = "gpt-5.6-sol"
	CUALLMGPT5_6Terra        CUALLM = "gpt-5.6-terra"
	CUALLMGPT5_6Luna         CUALLM = "gpt-5.6-luna"
	CUALLMGPT5_5             CUALLM = "gpt-5.5"
	CUALLMGPT5_4             CUALLM = "gpt-5.4"
	CUALLMGPT5_4Mini         CUALLM = "gpt-5.4-mini"
)

// GeminiComputerUseLLM is a model for Gemini computer use.
type GeminiComputerUseLLM string

const (
	GeminiComputerUseLLMGeminiHelium                       GeminiComputerUseLLM = "gemini-helium"
	GeminiComputerUseLLMGemini4Neon                        GeminiComputerUseLLM = "gemini-4-neon"
	GeminiComputerUseLLMGemini4Hydrogen                    GeminiComputerUseLLM = "gemini-4-hydrogen"
	GeminiComputerUseLLMGemini4Carbon                      GeminiComputerUseLLM = "gemini-4-carbon"
	GeminiComputerUseLLMGemini4Argon                       GeminiComputerUseLLM = "gemini-4-argon"
	GeminiComputerUseLLMGemini3_8Flash                     GeminiComputerUseLLM = "gemini-3.8-flash"
	GeminiComputerUseLLMGemini3_7Flash                     GeminiComputerUseLLM = "gemini-3.7-flash"
	GeminiComputerUseLLMGemini3_6Flash                     GeminiComputerUseLLM = "gemini-3.6-flash"
	GeminiComputerUseLLMGemini3_5Flash                     GeminiComputerUseLLM = "gemini-3.5-flash"
	GeminiComputerUseLLMGemini3_5FlashLite                 GeminiComputerUseLLM = "gemini-3.5-flash-lite"
	GeminiComputerUseLLMGemini3FlashPreview                GeminiComputerUseLLM = "gemini-3-flash-preview"
	GeminiComputerUseLLMGemini2_5ComputerUsePreview10_2025 GeminiComputerUseLLM = "gemini-2.5-computer-use-preview-10-2025"
)

// GrokComputerUseLLM is a model for Grok computer use.
type GrokComputerUseLLM string

const (
	GrokComputerUseLLMGrok4_7 GrokComputerUseLLM = "grok-4.7"
	GrokComputerUseLLMGrok4_6 GrokComputerUseLLM = "grok-4.6"
	GrokComputerUseLLMGrok4_5 GrokComputerUseLLM = "grok-4.5"
)

// MetaComputerUseLLM is a model for Meta computer use.
type MetaComputerUseLLM string

const (
	MetaComputerUseLLMMuseSpark1_1  MetaComputerUseLLM = "muse-spark-1.1"
	MetaComputerUseLLMMuseSpark1_2  MetaComputerUseLLM = "muse-spark-1.2"
	MetaComputerUseLLMMuseSpark1_3  MetaComputerUseLLM = "muse-spark-1.3"
	MetaComputerUseLLMMuseWonder1_0 MetaComputerUseLLM = "muse-wonder-1.0"
	MetaComputerUseLLMMuseEmber1_1  MetaComputerUseLLM = "muse-ember-1.1"
)

// JevComputerUseLLM is a model for Jev computer use.
type JevComputerUseLLM string

const (
	JevComputerUseLLMJev1_13_0 JevComputerUseLLM = "jev-1.13.0"
	JevComputerUseLLMJevLatest JevComputerUseLLM = "jev-latest"
)

// JevTextLLM is a model for the text steps of Jev computer use.
type JevTextLLM string

const (
	JevTextLLMGemini3_5FlashLite JevTextLLM = "gemini-3.5-flash-lite"
)
