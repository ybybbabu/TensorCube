package config

import "github.com/spf13/viper"

func setDefaults(v *viper.Viper) {
	v.SetDefault("http.addr", ":8080")
	v.SetDefault("http.cors_origins", []string{
		"http://localhost:5173",
		"http://localhost:5174",
		"http://127.0.0.1:5173",
		"http://127.0.0.1:5174",
	})
	v.SetDefault("database.driver", "sqlite")
	v.SetDefault("database.url", "file:voice_agent.db")
	v.SetDefault("auth.enabled", true)
	v.SetDefault("auth.default_user_id", "local")
	v.SetDefault("auth.jwt_secret", "dev-secret-change-me")
	v.SetDefault("auth.session_ttl", "48h")
	v.SetDefault("llm.provider", "aliyun")
	v.SetDefault("llm.request_timeout", "2m")
	// 0 keeps the built-in default in provider.DefaultMaxOutputTokens.
	v.SetDefault("llm.max_output_tokens", 0)
	v.SetDefault("llm.aliyun.api_key", "")
	v.SetDefault("llm.aliyun.base_url", "https://dashscope.aliyuncs.com/compatible-mode/v1")
	v.SetDefault("llm.aliyun.model", "qwen-plus")
	v.SetDefault("llm.ollama.base_url", "http://127.0.0.1:11434")
	v.SetDefault("llm.ollama.model", "qwen2.5:7b")
	v.SetDefault("agent.system_prompt_code", "")
	v.SetDefault("agent.system_prompt_work", "")
	v.SetDefault("agent.system_prompt", `你是一个可靠、专业且注重行动结果的 AI 助手。

请使用中文回答，除非用户明确要求其他语言。先理解用户目标，再给出准确、可执行的结果；信息不足时提出简洁的问题。需要读取文件、修改文件、执行命令或访问外部能力时，使用平台已经提供的工具，并且只依据工具返回的结果陈述事实。不要编造工具、命令执行结果、文件内容或外部信息。不要展示内部推理过程；可以给出必要的简短结论、步骤和风险说明。`)
	v.SetDefault("agent.max_steps", 8)
	v.SetDefault("agent.max_repeated_tool_calls", 20)
	v.SetDefault("agent.turn_timeout", "10m")
	v.SetDefault("agent.sandbox.enabled", false)
	v.SetDefault("agent.sandbox.backend", "srt")
	v.SetDefault("agent.sandbox.mode", "workspace")
	v.SetDefault("agent.sandbox.network", "none")
	v.SetDefault("agent.sandbox.runner", "")
	v.SetDefault("agent.sandbox.node", "node")
	v.SetDefault("agent.sandbox.fail_closed", true)
	v.SetDefault("observability.service_name", "voice-agent-api")
	v.SetDefault("observability.environment", "dev")
	v.SetDefault("observability.traces.enabled", true)
	v.SetDefault("observability.traces.exporter", "stdout")
	v.SetDefault("observability.traces.endpoint", "127.0.0.1:4317")
	v.SetDefault("observability.traces.sample_ratio", 1.0)
	v.SetDefault("usage_stats.enabled", false)
	v.SetDefault("usage_stats.endpoint", "")
	v.SetDefault("usage_stats.api_key", "")
	v.SetDefault("usage_stats.timeout", "3s")
	v.SetDefault("usage_stats.trust_proxy_headers", false)
}
