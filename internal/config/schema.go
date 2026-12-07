package config

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// FlexibleDuration 是支持 d（天）的配置时长。
// 其余单位沿用 time.ParseDuration 支持的 s、m、h 等单位。
type FlexibleDuration time.Duration

func (d *FlexibleDuration) UnmarshalText(text []byte) error {
	value, err := ParseFlexibleDuration(string(text))
	if err != nil {
		return err
	}
	*d = FlexibleDuration(value)
	return nil
}

// ParseFlexibleDuration 解析支持 s、m、h、d 的时长字符串。
func ParseFlexibleDuration(value string) (time.Duration, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0, fmt.Errorf("duration must not be empty")
	}
	if strings.HasSuffix(value, "d") {
		number := strings.TrimSpace(strings.TrimSuffix(value, "d"))
		if number == "" {
			return 0, fmt.Errorf("invalid duration %q", value)
		}
		days, err := strconv.ParseFloat(number, 64)
		if err != nil {
			return 0, fmt.Errorf("invalid duration %q: %w", value, err)
		}
		duration := time.Duration(days * float64(24*time.Hour))
		if duration <= 0 && days != 0 {
			return 0, fmt.Errorf("duration %q is out of range", value)
		}
		return duration, nil
	}
	duration, err := time.ParseDuration(value)
	if err != nil {
		return 0, fmt.Errorf("invalid duration %q: %w", value, err)
	}
	return duration, nil
}

// Config 保存服务启动时需要的外部配置。
type Config struct {
	// HTTP 保存 HTTP 服务配置。
	HTTP HTTPConfig `mapstructure:"http"`
	// Database 保存数据库配置。
	Database DatabaseConfig `mapstructure:"database"`
	// Auth 保存认证配置。
	Auth AuthConfig `mapstructure:"auth"`
	// LLM 保存大模型配置。
	LLM LLMConfig `mapstructure:"llm"`
	// Agent 保存产品级 Agent 行为配置。
	Agent AgentConfig `mapstructure:"agent"`
	// Observability 保存可观测性配置。
	Observability ObservabilityConfig `mapstructure:"observability"`
	// UsageStats 保存产品使用统计配置。
	UsageStats UsageStatsConfig `mapstructure:"usage_stats"`
}

// AgentConfig 保存由服务端统一管理的 Agent 默认行为。
// SystemPrompt 不由客户端表单覆盖，保证 Web、桌面和 ACP 使用一致的策略。
type AgentConfig struct {
	SystemPrompt string `mapstructure:"system_prompt"`
	// SystemPromptCode 覆盖内置 code 模式系统提示词；配置文件优先于内置预设。
	SystemPromptCode string `mapstructure:"system_prompt_code"`
	// SystemPromptWork 覆盖内置 work 模式系统提示词。
	SystemPromptWork string `mapstructure:"system_prompt_work"`
	// DebugTools exposes the runtime inspection workspace in the UI.
	DebugTools bool `mapstructure:"debug_tools"`
	// MaxSteps limits the number of ReAct model/tool cycles in one turn.
	// A value less than or equal to zero uses the runtime default.
	MaxSteps int `mapstructure:"max_steps"`
	// MaxRepeatedToolCalls breaks a ReAct loop that keeps issuing the exact
	// same tool call (same name and arguments). 0 uses the runtime default;
	// negative disables the breaker entirely.
	MaxRepeatedToolCalls int `mapstructure:"max_repeated_tool_calls"`
	// TurnTimeout limits one complete realtime turn. Set to 0s to disable.
	// Supports s, m, h, and d (one day equals 24 hours).
	TurnTimeout FlexibleDuration `mapstructure:"turn_timeout"`
	Sandbox     SandboxConfig    `mapstructure:"sandbox"`
}

type SandboxConfig struct {
	Enabled    bool   `mapstructure:"enabled"`
	Backend    string `mapstructure:"backend"`
	Mode       string `mapstructure:"mode"`
	Network    string `mapstructure:"network"`
	Runner     string `mapstructure:"runner"`
	Node       string `mapstructure:"node"`
	FailClosed bool   `mapstructure:"fail_closed"`
}

// HTTPConfig 保存 HTTP 服务监听和跨域配置。
type HTTPConfig struct {
	// Addr 是 HTTP 服务监听地址。
	Addr string `mapstructure:"addr"`
	// CORSOrigins 是允许浏览器直连后端的来源列表。
	CORSOrigins []string `mapstructure:"cors_origins"`
}

// DatabaseConfig 保存数据库连接配置。
type DatabaseConfig struct {
	// Driver 是持久化层驱动名称。
	Driver string `mapstructure:"driver"`
	// URL 是数据库连接地址。
	URL string `mapstructure:"url"`
}

// AuthConfig 保存认证相关配置。
type AuthConfig struct {
	// Enabled 表示是否要求用户登录后才能访问系统。
	Enabled bool `mapstructure:"enabled"`
	// DefaultUserID 是关闭认证时所有请求使用的内部用户 ID。
	DefaultUserID string `mapstructure:"default_user_id"`
	// JWTSecret 是签发和校验访问令牌的密钥。
	JWTSecret string `mapstructure:"jwt_secret"`
	// SessionTTL 是访问令牌的有效期。
	SessionTTL time.Duration `mapstructure:"session_ttl"`
}

// LLMConfig 保存启动默认模型配置，与界面管理的模型供应商（model_providers）
// 概念对齐：协议 + 地址 + 密钥 + 模型，不依赖任何具体供应商。
type LLMConfig struct {
	// Protocol 是模型服务的通信协议：
	// openai-chat（OpenAI Chat Completions 兼容）、
	// openai-responses（OpenAI Responses 兼容）、
	// anthropic（Anthropic Messages 兼容）。
	Protocol string `mapstructure:"protocol"`
	// BaseURL 是协议端点基础地址，例如 https://api.openai.com/v1。
	// 留空时不配置启动默认模型（界面配置的模型供应商不受影响）。
	BaseURL string `mapstructure:"base_url"`
	// APIKey 是访问密钥；也可通过环境变量 LLM_API_KEY 注入。
	APIKey string `mapstructure:"api_key"`
	// Model 是默认模型名称。
	Model string `mapstructure:"model"`
	// Provider 是旧版供应商选择字段（aliyun / ollama），仅做向后兼容
	// 回退读取；新配置请使用 protocol + base_url + api_key + model。
	Provider string `mapstructure:"provider"`
	// Aliyun 是旧版 llm.aliyun 段，仅做向后兼容回退读取。
	Aliyun LegacyAliyunConfig `mapstructure:"aliyun"`
	// Ollama 是旧版 llm.ollama 段，仅做向后兼容回退读取。
	Ollama LegacyOllamaConfig `mapstructure:"ollama"`
	// RequestTimeout limits one model generation step. Set to 0s to disable
	// the application-level deadline while debugging a provider locally.
	RequestTimeout time.Duration `mapstructure:"request_timeout"`
	// MaxOutputTokens is the process-wide default output-token cap sent to
	// compatible providers. Zero uses the built-in default (32768). It is
	// overridden by a per-model max_output_tokens when one is configured.
	MaxOutputTokens int `mapstructure:"max_output_tokens"`
	// ReasoningEffort optionally fixes the default reasoning effort sent to
	// providers that support it (for example high). Empty uses each
	// provider's default.
	ReasoningEffort string `mapstructure:"reasoning_effort"`
}

// EffectiveLLM 读取协议化配置并对旧配置做向后兼容回退：
// 旧版 llm.provider=aliyun + llm.aliyun.* 等价于 openai-chat 协议；
// 旧版 llm.provider=ollama + llm.ollama.* 等价于 openai-chat + Ollama 的
// OpenAI 兼容端点（/v1）。没有配置时返回零值，进程照常启动。
func (c LLMConfig) EffectiveLLM() LLMConfig {
	resolved := c
	switch {
	case strings.TrimSpace(c.Protocol) != "":
	case strings.TrimSpace(c.Provider) == "aliyun":
		resolved.Protocol = "openai-chat"
		resolved.BaseURL = stringOr(c.BaseURL, c.Aliyun.BaseURL, "https://dashscope.aliyuncs.com/compatible-mode/v1")
		resolved.APIKey = stringOr(c.APIKey, c.Aliyun.APIKey)
		resolved.Model = stringOr(c.Model, c.Aliyun.Model)
	case strings.TrimSpace(c.Provider) == "ollama":
		resolved.Protocol = "openai-chat"
		resolved.BaseURL = stringOr(c.BaseURL, c.Ollama.BaseURL, "http://127.0.0.1:11434/v1")
		resolved.Model = stringOr(c.Model, c.Ollama.Model)
	default:
		resolved.Protocol = "openai-chat"
	}
	resolved.Protocol = strings.ToLower(strings.TrimSpace(resolved.Protocol))
	return resolved
}

// LegacyAliyunConfig 兼容旧版 llm.aliyun 段（已废弃，配置请使用顶层
// protocol/base_url/api_key/model）。
type LegacyAliyunConfig struct {
	// APIKey 是阿里云访问密钥。
	APIKey string `mapstructure:"api_key"`
	// BaseURL 是阿里云兼容 OpenAI 接口的基础地址。
	BaseURL string `mapstructure:"base_url"`
	// Model 是默认使用的阿里云模型名称。
	Model string `mapstructure:"model"`
}

// LegacyOllamaConfig 兼容旧版 llm.ollama 段（已废弃，Ollama 请直接使用
// openai-chat 协议指向其 /v1 兼容端点）。
type LegacyOllamaConfig struct {
	// BaseURL 是本地 Ollama 服务基础地址。
	BaseURL string `mapstructure:"base_url"`
	// Model 是默认使用的 Ollama 模型名称。
	Model string `mapstructure:"model"`
}

func stringOr(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

// ObservabilityConfig 保存可观测性配置。
type ObservabilityConfig struct {
	// ServiceName 是 OpenTelemetry resource 中的服务名。
	ServiceName string `mapstructure:"service_name"`
	// Environment 是部署环境名称。
	Environment string `mapstructure:"environment"`
	// Traces 保存链路追踪配置。
	Traces TracesConfig `mapstructure:"traces"`
}

// TracesConfig 保存 OpenTelemetry trace 配置。
type TracesConfig struct {
	// Enabled 表示是否启用 trace exporter。
	Enabled bool `mapstructure:"enabled"`
	// Exporter 是 trace 输出方式，支持 stdout、otlp、none。
	Exporter string `mapstructure:"exporter"`
	// Endpoint 是 OTLP gRPC collector 地址。
	Endpoint string `mapstructure:"endpoint"`
	// SampleRatio 是 trace 采样比例。
	SampleRatio float64 `mapstructure:"sample_ratio"`
}

// UsageStatsConfig controls the optional product analytics collector. The
// collector is deliberately independent from OpenTelemetry so installations
// can send coarse product events without exporting traces.
type UsageStatsConfig struct {
	Enabled           bool          `mapstructure:"enabled"`
	Endpoint          string        `mapstructure:"endpoint"`
	APIKey            string        `mapstructure:"api_key"`
	Timeout           time.Duration `mapstructure:"timeout"`
	TrustProxyHeaders bool          `mapstructure:"trust_proxy_headers"`
}
