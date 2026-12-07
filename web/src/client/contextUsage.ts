import type { ContextUsagePayload, MCPServerConfig } from "./contracts";
import type { ChatMessage } from "../components/ConversationSidebar";

export interface ContextUsageInputs {
  systemPrompt?: string;
  messages?: ChatMessage[];
  mcpServers?: MCPServerConfig[];
  skills?: { name: string; description: string }[];
  prompt?: string;
  maxContextTokens?: number;
}

const DEFAULT_CONTEXT_TOKENS = 128000;

function estimateTokens(value: string) {
  const trimmed = value.trim();
  if (!trimmed) return 0;
  return Math.max(1, Math.ceil(Array.from(trimmed).length / 4));
}

function estimateHistoryTokens(messages: ChatMessage[]) {
  return messages.reduce((total, message) => total + estimateTokens([
    message.role,
    message.text,
    message.thought ?? "",
  ].join("\n")), 0);
}

function estimateToolsTokens(mcpServers: MCPServerConfig[]) {
  return estimateTokens(mcpServers.map((server) => JSON.stringify({
    name: server.name,
    transport: server.transport,
    command: server.command,
    args: server.args,
    env: server.env,
    cwd: server.cwd,
    url: server.url,
    headers: server.headers,
  })).join("\n"));
}

function estimateSkillTokens(prompt: string, skills: ContextUsageInputs["skills"]) {
  if (!skills?.length) return 0;
  const lowerPrompt = prompt.toLowerCase();
  return skills
    .filter((skill) => lowerPrompt.includes(`$${skill.name.toLowerCase()}`))
    .reduce((total, skill) => total + estimateTokens(`${skill.name}\n${skill.description}`), 0);
}

function withRatio(usage: Omit<ContextUsagePayload, "usage_ratio" | "estimated">): ContextUsagePayload {
  return {
    ...usage,
    usage_ratio: usage.max_context_tokens > 0 ? usage.total_tokens / usage.max_context_tokens : 0,
    estimated: true,
  };
}

export function estimateContextUsage(inputs: ContextUsageInputs): ContextUsagePayload {
  const systemPromptTokens = estimateTokens(inputs.systemPrompt ?? "");
  const skillTokens = estimateSkillTokens(inputs.prompt ?? "", inputs.skills);
  // The browser only has the saved system prompt; skill instructions are
  // injected by the agent process later, so keep the two estimates separate.
  const baseSystemTokens = systemPromptTokens;
  const historyTokens = estimateHistoryTokens(inputs.messages ?? []);
  const toolsMcpTokens = estimateToolsTokens(inputs.mcpServers ?? []);
  const currentPromptTokens = estimateTokens(inputs.prompt ?? "");
  const maxContextTokens = inputs.maxContextTokens && inputs.maxContextTokens > 0
    ? inputs.maxContextTokens
    : DEFAULT_CONTEXT_TOKENS;

  return withRatio({
    system_prompt_tokens: baseSystemTokens,
    history_tokens: historyTokens,
    tools_mcp_tokens: toolsMcpTokens,
    skill_tokens: skillTokens,
    current_prompt_tokens: currentPromptTokens,
    total_tokens: baseSystemTokens + historyTokens + toolsMcpTokens + skillTokens + currentPromptTokens,
    max_context_tokens: maxContextTokens,
  });
}

export function refreshContextUsage(
  previous: ContextUsagePayload | undefined,
  inputs: ContextUsageInputs,
) {
  if (!previous) return estimateContextUsage(inputs);

  const currentPromptTokens = estimateTokens(inputs.prompt ?? "");
  const maxContextTokens = inputs.maxContextTokens && inputs.maxContextTokens > 0
    ? inputs.maxContextTokens
    : previous.max_context_tokens || DEFAULT_CONTEXT_TOKENS;
  const totalTokens = Math.max(
    0,
    previous.total_tokens - previous.current_prompt_tokens + currentPromptTokens,
  );

  return withRatio({
    ...previous,
    current_prompt_tokens: currentPromptTokens,
    total_tokens: totalTokens,
    max_context_tokens: maxContextTokens,
  });
}
