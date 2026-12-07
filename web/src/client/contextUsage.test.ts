import { describe, expect, test } from "vitest";
import { estimateContextUsage, refreshContextUsage } from "./contextUsage";

describe("context usage estimation", () => {
  test("在没有后端事件时也能计算上下文组成", () => {
    const usage = estimateContextUsage({
      systemPrompt: "这是用于指导当前 agent 行为的系统提示词",
      messages: [{ id: "1", role: "user", text: "历史消息", createdAt: 1 }],
      mcpServers: [{ name: "filesystem", command: "npx", args: ["-y", "server"], transport: "stdio" }],
      skills: [{ name: "review", description: "检查代码" }],
      prompt: "$review 请检查",
      maxContextTokens: 1000,
    });

    expect(usage.system_prompt_tokens).toBeGreaterThan(0);
    expect(usage.history_tokens).toBeGreaterThan(0);
    expect(usage.tools_mcp_tokens).toBeGreaterThan(0);
    expect(usage.skill_tokens).toBeGreaterThan(0);
    expect(usage.current_prompt_tokens).toBeGreaterThan(0);
    expect(usage.total_tokens).toBe(
      usage.system_prompt_tokens
      + usage.history_tokens
      + usage.tools_mcp_tokens
      + usage.skill_tokens
      + usage.current_prompt_tokens,
    );
    expect(usage.usage_ratio).toBe(usage.total_tokens / 1000);
  });

  test("输入变化只替换当前输入部分，保留上次上下文基准", () => {
    const previous = estimateContextUsage({
      systemPrompt: "系统提示词",
      messages: [{ id: "1", role: "user", text: "历史消息", createdAt: 1 }],
      prompt: "短输入",
      maxContextTokens: 1000,
    });
    const next = refreshContextUsage(previous, {
      systemPrompt: "不会重新计算的系统提示词",
      prompt: "一段更长的当前输入",
      maxContextTokens: 1000,
    });

    expect(next.system_prompt_tokens).toBe(previous.system_prompt_tokens);
    expect(next.history_tokens).toBe(previous.history_tokens);
    expect(next.current_prompt_tokens).toBeGreaterThan(previous.current_prompt_tokens);
    expect(next.total_tokens).toBe(
      previous.total_tokens
      - previous.current_prompt_tokens
      + next.current_prompt_tokens,
    );
  });
});
