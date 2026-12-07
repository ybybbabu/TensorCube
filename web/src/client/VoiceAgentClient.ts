import type {
  AgentConfig,
  DraftAgentConfig,
  RealtimeEvent,
  TurnHandle,
  TurnRequest,
  VoiceInputHandle,
  VoiceInputRequest,
  VoiceAgentTransport,
} from "./contracts";

export class VoiceAgentClient {
  private transport: VoiceAgentTransport;

  constructor(transport: VoiceAgentTransport) {
    this.transport = transport;
  }

  saveAgent(draft: DraftAgentConfig): Promise<AgentConfig> {
    return this.transport.saveAgent({
      ...draft,
      name: draft.name.trim() || "Agent",
      systemPrompt: draft.systemPrompt.trim(),
      systemPromptMode: draft.systemPromptMode ?? "code",
    });
  }

  saveDefaultModel(draft: DraftAgentConfig): Promise<AgentConfig> {
    const normalized = {
      ...draft,
      name: draft.name.trim() || "Agent",
      systemPrompt: draft.systemPrompt.trim(),
      systemPromptMode: draft.systemPromptMode ?? "code",
    };
    return this.transport.saveDefaultModel?.(normalized) ?? this.transport.saveAgent(normalized);
  }

  updateAgent(id: string, draft: DraftAgentConfig): Promise<AgentConfig> {
    const normalized = { ...draft, name: draft.name.trim() || "Agent", systemPrompt: draft.systemPrompt.trim(), systemPromptMode: draft.systemPromptMode ?? "code" };
    return this.transport.updateAgent?.(id, normalized) ?? this.transport.saveAgent(normalized);
  }

  loadAgent(): Promise<AgentConfig | null> {
    return this.transport.loadAgent?.() ?? Promise.resolve(null);
  }

  startTurn(
    request: TurnRequest,
    onEvent: (event: RealtimeEvent) => void,
  ): Promise<TurnHandle> {
    return this.transport.startTurn(request, onEvent);
  }

  startVoiceInput(
    request: VoiceInputRequest,
    onEvent: (event: RealtimeEvent) => void,
  ): Promise<VoiceInputHandle> {
    if (!this.transport.startVoiceInput) {
      return Promise.reject(new Error("Voice input is unavailable for the selected runtime"));
    }
    return this.transport.startVoiceInput(request, onEvent);
  }

  // Stops a turn this browser never started (scheduled task / interface
  // automation). Transports without the channel resolve without effect.
  cancelConversationTurn(conversationId: string): Promise<void> {
    return this.transport.cancelConversationTurn?.(conversationId) ?? Promise.resolve();
  }
}
