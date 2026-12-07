package agent

import (
	"encoding/json"
	"fmt"
	"strings"

	"voice-agent-system/internal/provider"
)

func messageTokenTexts(messages []provider.Message) []string {
	texts := make([]string, 0, len(messages))
	for _, message := range messages {
		raw, _ := json.Marshal(message)
		texts = append(texts, string(raw))
	}
	return texts
}

// 只压缩已完成的旧轮次，保留最近两轮及所有调用/结果配对。
func compactMessages(messages []provider.Message, maxTokens int) ([]provider.Message, provider.ContextCompaction, bool) {
	starts := []int{}
	for index, message := range messages {
		if message.Role == "user" {
			starts = append(starts, index)
		}
	}
	if len(starts) <= 2 {
		return messages, provider.ContextCompaction{}, false
	}
	cut := starts[len(starts)-2]
	if cut == 0 {
		return messages, provider.ContextCompaction{}, false
	}
	if provider.ValidateMessages(messages[:cut]) != nil || provider.ValidateMessages(messages[cut:]) != nil {
		return messages, provider.ContextCompaction{}, false
	}
	parts := []string{}
	for _, message := range messages[:cut] {
		text := message.Role + ": " + message.Text
		if len(message.ToolCalls) > 0 {
			for _, call := range message.ToolCalls {
				text += " [tool " + call.Name + "]"
			}
		}
		if len([]rune(text)) > 240 {
			text = string([]rune(text)[:240]) + "..."
		}
		parts = append(parts, text)
	}
	summary := "Earlier conversation summary (reference only):\n" + strings.Join(parts, "\n")
	result := append([]provider.Message{{Role: "assistant", Text: summary}}, messages[cut:]...)
	before, after := estimateHistoryTokens(messageTokenTexts(messages)), estimateHistoryTokens(messageTokenTexts(result))
	if after >= before {
		return messages, provider.ContextCompaction{}, false
	}
	return result, provider.ContextCompaction{Status: "completed", BeforeTokens: before, AfterTokens: after, RemovedMessages: cut, Summary: summary, Reason: fmt.Sprintf("history reached the context threshold of %d tokens", maxTokens)}, true
}

const (
	defaultContextLimit = 128000
	contextWarnRatio    = 0.80
	contextCompactRatio = 0.95
)

func estimateTokens(value string) int {
	value = strings.TrimSpace(value)
	if value == "" {
		return 0
	}
	// This is intentionally conservative for mixed Chinese/English prompts:
	// four UTF-8 bytes per token is a useful provider-independent estimate.
	count := len([]rune(value))
	tokens := (count + 3) / 4
	if tokens < 1 {
		return 1
	}
	return tokens
}

func estimateHistoryTokens(history []string) int {
	total := 0
	for _, item := range history {
		total += estimateTokens(item)
	}
	return total
}

func estimateToolsTokens(tools []provider.ToolDefinition) int {
	total := 0
	for _, tool := range tools {
		total += estimateTokens(tool.Name)
		total += estimateTokens(tool.Description)
		total += estimateTokens(string(tool.InputSchema))
	}
	return total
}

func contextUsage(systemPrompt, skillInstructions, prompt string, history []string, tools []provider.ToolDefinition, maxTokens int) provider.ContextUsage {
	if maxTokens <= 0 {
		maxTokens = defaultContextLimit
	}
	systemTokens := estimateTokens(systemPrompt)
	skillTokens := estimateTokens(skillInstructions)
	// Skill instructions are embedded in the system prompt, so split them out
	// for display without double-counting them in the total.
	if skillTokens > systemTokens {
		skillTokens = systemTokens
	}
	baseSystemTokens := systemTokens - skillTokens
	historyTokens := estimateHistoryTokens(history)
	toolsTokens := estimateToolsTokens(tools)
	promptTokens := estimateTokens(prompt)
	return provider.ContextUsage{
		SystemPromptTokens:  baseSystemTokens,
		HistoryTokens:       historyTokens,
		ToolsMCPTokens:      toolsTokens,
		SkillTokens:         skillTokens,
		CurrentPromptTokens: promptTokens,
		TotalTokens:         baseSystemTokens + historyTokens + toolsTokens + skillTokens + promptTokens,
		MaxContextTokens:    maxTokens,
		Estimated:           true,
	}
}

func compactHistory(history []string, maxTokens int) ([]string, provider.ContextCompaction, bool) {
	before := estimateHistoryTokens(history)
	if len(history) < 4 || maxTokens <= 0 {
		return history, provider.ContextCompaction{}, false
	}

	// Preserve the latest exchange(s), while replacing older observations with
	// a deterministic summary. This never mutates persisted messages.
	keep := 4
	if len(history) <= keep {
		return history, provider.ContextCompaction{}, false
	}
	removed := len(history) - keep
	var summaryParts []string
	for _, item := range history[:removed] {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if len([]rune(item)) > 240 {
			item = string([]rune(item)[:240]) + "..."
		}
		summaryParts = append(summaryParts, item)
	}
	summary := strings.TrimSpace(strings.Join(summaryParts, "\n"))
	if summary == "" {
		return history, provider.ContextCompaction{}, false
	}
	compacted := append([]string{"conversation summary: " + summary}, history[removed:]...)
	after := estimateHistoryTokens(compacted)
	if after >= before {
		return history, provider.ContextCompaction{}, false
	}
	return compacted, provider.ContextCompaction{
		Status:          "completed",
		BeforeTokens:    before,
		AfterTokens:     after,
		RemovedMessages: removed,
		Summary:         summary,
		Reason:          fmt.Sprintf("history reached the context threshold of %d tokens", maxTokens),
	}, true
}
