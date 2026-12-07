package agentprompt

import (
	"strings"
	"testing"
)

// Config-file prompts must override the built-ins for both modes, and an empty
// override falls back to the built-in (including the anti-fabrication clauses).
func TestPromptForModeOverridePrecedence(t *testing.T) {
	overrides := map[string]string{ModeCode: "配置文件自定义 code 提示词", ModeWork: "配置文件自定义 work 提示词"}
	if got := PromptForMode(ModeCode, overrides); got != "配置文件自定义 code 提示词" {
		t.Fatalf("code override = %q", got)
	}
	if got := PromptForMode(ModeWork, overrides); got != "配置文件自定义 work 提示词" {
		t.Fatalf("work override = %q", got)
	}
	// Empty overrides fall back to built-ins.
	if got := PromptForMode(ModeCode, map[string]string{ModeCode: "  "}); got != codePrompt {
		t.Fatalf("blank override should fall back to built-in")
	}
}

// Both built-in prompts must carry the hard evidence constraints that stop the
// model from fabricating tool output in its final answer.
func TestBuiltInPromptsContainEvidenceConstraints(t *testing.T) {
	for _, mode := range []string{ModeCode, ModeWork} {
		prompt := PromptForMode(mode, nil)
		for _, marker := range []string{
			"证据与完成声明（硬约束）",
			"禁止凭记忆、推演或历史对话里的模式补写",
			"禁止仅通过更详细的叙述",
		} {
			if !strings.Contains(prompt, marker) {
				t.Fatalf("%s prompt missing constraint %q", mode, marker)
			}
		}
	}
}
