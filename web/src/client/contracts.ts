export type EventType =
  | "SessionAccepted"
  | "SpeechAvailabilityChanged"
  | "TurnStarted"
  | "AudioAccepted"
  | "VoiceInputStarted"
  | "VoiceTranscriptUpdated"
  | "VoiceInputStopping"
  | "VoiceInputStopped"
  | "VoiceInputFailed"
  | "ASRPartial"
  | "ASRFinal"
  | "UserMessageCommitted"
  | "LLMDelta"
  | "LLMThoughtDelta"
  | "LLMRetryStatus"
  | "ToolCall"
  | "ToolApprovalRequested"
  | "ToolResult"
  | "ContextUsageUpdated"
  | "ContextCompactionStarted"
  | "ContextCompactionCompleted"
  | "ContextCompactionFailed"
  | "PlanUpdated"
  | "AssistantMessageCommitted"
  | "TTSChunk"
  | "TurnCompleted"
  | "TurnFailed"
  | "TurnCanceled";

export type CommandType =
  | "CreateAgent"
  | "UpdateAgent"
  | "StartConversation"
  | "StartTurn"
  | "StartVoiceInput"
  | "StopVoiceInput"
  | "CommitAudio"
  | "CancelTurn"
  | "ToolApprovalResponse";

export type AudioCodec = "pcm" | "mp3" | "aac";

export interface EventEnvelope<TPayload = unknown> {
  /** Raw audio bytes for TTSChunk events; the server sends them as a binary frame paired with the boundary event. */
  data?: Uint8Array;
  id: string;
  correlation_id?: string;
  type: EventType;
  conversation_id?: string;
  turn_id?: string;
  trace_id?: string;
  payload?: TPayload;
  created_at: string;
}

export interface CommandEnvelope<TPayload = unknown> {
  id: string;
  /** Protocol version; the server handshake reports supported versions. */
  v?: number;
  type: CommandType;
  conversation_id?: string;
  turn_id?: string;
  device_id?: string;
  payload?: TPayload;
  sent_at: string;
}

export interface TranscriptPayload {
  text: string;
  stability?: number;
}

export interface LLMDeltaPayload {
  text: string;
}

export interface LLMRetryStatusPayload {
  attempt: number;
  max_attempts: number;
  message: string;
  reset_output?: boolean;
}

export interface ToolCallPayload {
  id: string;
  name: string;
  arguments?: unknown;
  description?: string;
}

export interface ToolApprovalPayload {
  id: string;
  name: string;
  description?: string;
  arguments?: unknown;
}

export interface ToolResultPayload {
  id: string;
  name: string;
  arguments?: unknown;
  content: string;
  is_error?: boolean;
}

export interface ContextUsagePayload {
  system_prompt_tokens: number;
  history_tokens: number;
  tools_mcp_tokens: number;
  skill_tokens: number;
  current_prompt_tokens: number;
  total_tokens: number;
  max_context_tokens: number;
  usage_ratio: number;
  estimated: boolean;
}

export interface ContextCompactionPayload {
  status: "started" | "completed" | "failed";
  before_tokens: number;
  after_tokens: number;
  removed_messages: number;
  summary?: string;
  reason?: string;
}

export interface PlanStepPayload {
  id: string;
  title: string;
  status: "pending" | "in_progress" | "completed" | "failed" | "skipped" | string;
  detail?: string;
}

export interface PlanUpdatedPayload {
  steps: PlanStepPayload[];
  current_step_id?: string;
  note?: string;
  revision: number;
}

export interface TTSBoundary {
  sequence: number;
  codec: AudioCodec;
  sample_rate: number;
  channels: number;
}

export interface AudioChunkPayload {
  sequence: number;
  codec: AudioCodec;
  encoding?: "pcm_s16le";
  sample_rate: number;
  channels: number;
  /** Raw audio bytes; sent as a WS binary frame, never base64-in-JSON. */
  data: Uint8Array;
}

export interface VoiceTranscriptPayload {
  voice_session_id: string;
  revision: number;
  text: string;
  is_final?: boolean;
  reason?: string;
  error?: string;
  max_duration_seconds?: number;
  manual_prefix?: string;
  finalized?: boolean;
}

export interface VoiceInputRequest {
  conversationId?: string;
  manualPrefix: string;
  codec: AudioCodec;
  encoding: "pcm_s16le";
  sampleRate: number;
  channels: number;
}

export interface TurnFailedPayload {
  stage: string;
  retryable: boolean;
  user_message: string;
  provider_code?: string;
  trace_id: string;
}

export interface TurnCanceledPayload {
  reason: string;
}

export interface StartTurnPayload {
  agent_id: string;
  audio_text?: string;
  codec: AudioCodec;
  encoding?: "pcm_s16le";
  sample_rate: number;
  channels: number;
  output_mode: "text" | "audio" | "audio_text";
  can_play_audio: boolean;
  can_show_text: boolean;
  duplex: boolean;
  provider_id?: string;
  model?: string;
  provider?: ModelProviderSelection | SerializedModelProviderSelection;
  tool_permission_mode?: "approval" | "full_access";
  reference_context?: PromptReference[];
  images?: ImageInput[];
}

export interface ImageInput {
  name?: string;
  mime_type: string;
  data_base64: string;
}

export interface PromptReference {
  source: "conversation" | "file" | "diff";
  text: string;
  path?: string;
}

export interface ModelProviderSelection {
  id: string;
  name?: string;
  protocol: "openai-chat" | "openai-responses" | "anthropic";
  baseUrl: string;
  apiKey: string;
  model: string;
  reasoningEffort?: string;
  maxContextTokens?: number;
  maxOutputTokens?: number;
}

export interface SerializedModelProviderSelection {
  id: string;
  name?: string;
  protocol: "openai-chat" | "openai-responses" | "anthropic";
  base_url: string;
  api_key: string;
  model: string;
  reasoning_effort?: string;
  max_context_tokens?: number;
  max_output_tokens?: number;
}

export function serializeModelProviderSelection(provider?: ModelProviderSelection): SerializedModelProviderSelection | undefined {
  if (!provider) return undefined;
  return {
    id: provider.id,
    name: provider.name,
    protocol: provider.protocol,
    base_url: provider.baseUrl,
    api_key: provider.apiKey,
    model: provider.model,
    reasoning_effort: provider.reasoningEffort,
    max_context_tokens: provider.maxContextTokens,
    max_output_tokens: provider.maxOutputTokens,
  };
}

export interface FileAccessPolicy {
  mode: "workspace" | "custom" | "all";
  directories?: string[];
  allow_sensitive: boolean;
}

export interface AgentConfig {
  id: string;
  name: string;
  systemPrompt: string;
  systemPromptMode?: "code" | "work";
  customInstructions?: string;
  voice: string;
  temperature: number;
  shellNetwork?: "none" | "all";
  sshAccess?: "none" | "agent" | "host";
  fileAccess?: FileAccessPolicy;
  primaryWorkingDir?: string;
  additionalWorkingDirs?: string[];
  mcpServers?: MCPServerConfig[];
  /** 用户级默认模型（任务/界面指令/新对话继承）。 */
  defaultProviderId?: string;
  defaultModelId?: string;
  reasoningEffort?: string;
}

export interface DraftAgentConfig {
  name: string;
  systemPrompt: string;
  systemPromptMode?: "code" | "work";
  customInstructions?: string;
  voice: string;
  temperature: number;
  shellNetwork?: "none" | "all";
  sshAccess?: "none" | "agent" | "host";
  fileAccess?: FileAccessPolicy;
  primaryWorkingDir?: string;
  additionalWorkingDirs?: string[];
  mcpServers?: MCPServerConfig[];
  /** 用户级默认模型（任务/界面指令/新对话继承）。 */
  defaultProviderId?: string;
  defaultModelId?: string;
  reasoningEffort?: string;
}

export interface MCPServerConfig {
  name: string;
  /** Missing means enabled for compatibility with older saved agents. */
  enabled?: boolean;
  transport?: "stdio" | "streamable_http";
  command: string;
  args?: string[];
  env?: Record<string, string>;
  cwd?: string;
  url?: string;
  headers?: Record<string, string>;
}

export interface MCPServerStatus {
  index: number;
  name: string;
  state: "starting" | "ready" | "unavailable" | "disabled";
  reason?: string;
}

export interface TurnRequest {
  agentId: string;
  conversationId?: string;
  text?: string;
  capabilities: Omit<StartTurnPayload, "agent_id">;
  primaryWorkingDir?: string;
  additionalWorkingDirs?: string[];
  mcpServers?: MCPServerConfig[];
  providerId?: string;
  model?: string;
  provider?: ModelProviderSelection;
  toolPermissionMode?: "approval" | "full_access";
  shellNetwork?: "none" | "all";
  sshAccess?: "none" | "agent" | "host";
  fileAccess?: FileAccessPolicy;
  referenceContext?: PromptReference[];
  images?: ImageInput[];
}

export interface InputAttachment {
  name: string;
  mime_type: string;
  size: number;
  data_base64: string;
  text_content?: string;
}

export interface TurnHandle {
  conversationId?: string;
  turnId: string;
  appendAudioChunk: (chunk: AudioChunkPayload) => void;
  commitAudio: () => void;
  cancel: () => void;
  close?: () => void;
}

export interface VoiceInputHandle {
  voiceSessionId: string;
  appendAudioChunk: (chunk: AudioChunkPayload) => void;
  stop: (reason?: "user" | "max_duration") => Promise<void>;
  close?: () => void;
}

export interface SpeechAvailability {
  asr: SpeechServiceAvailability;
  tts: SpeechServiceAvailability;
}

export interface SpeechServiceAvailability {
  enabled: boolean;
  ready: boolean;
  checking: boolean;
}

export type RealtimeEvent =
  | EventEnvelope<null>
  | EventEnvelope<TranscriptPayload>
  | EventEnvelope<VoiceTranscriptPayload>
  | EventEnvelope<LLMDeltaPayload>
  | EventEnvelope<LLMDeltaPayload>
  | EventEnvelope<LLMRetryStatusPayload>
  | EventEnvelope<TTSBoundary>
  | EventEnvelope<TurnFailedPayload>
  | EventEnvelope<ContextUsagePayload>
  | EventEnvelope<ContextCompactionPayload>
  | EventEnvelope<SpeechAvailability>
  | EventEnvelope<TurnCanceledPayload>;

export interface VoiceAgentTransport {
  saveAgent: (draft: DraftAgentConfig) => Promise<AgentConfig>;
  saveDefaultModel?: (draft: DraftAgentConfig) => Promise<AgentConfig>;
  updateAgent?: (id: string, draft: DraftAgentConfig) => Promise<AgentConfig>;
  loadAgent?: () => Promise<AgentConfig | null>;
  startTurn: (
    request: TurnRequest,
    onEvent: (event: RealtimeEvent) => void,
  ) => Promise<TurnHandle>;
  startVoiceInput?: (
    request: VoiceInputRequest,
    onEvent: (event: RealtimeEvent) => void,
  ) => Promise<VoiceInputHandle>;
  // Stops a turn this browser never started (scheduled task / interface
  // automation run). Optional: transports without the channel no-op.
  cancelConversationTurn?: (conversationId: string) => Promise<void>;
  connectRealtime?: (
    onEvent: (event: RealtimeEvent) => void,
    onDisconnect?: () => void,
  ) => Promise<void>;
  disconnectRealtime?: () => void;
  listSkills?: () => Promise<SkillSummary[]>;
  readSkill?: (name: string) => Promise<SkillDetails>;
  createSkill?: (input: SkillCreateInput) => Promise<SkillSummary>;
}

export interface SkillSummary {
  name: string;
  description: string;
}

export interface SkillDetails extends SkillSummary {
  content: string;
}

export interface SkillCreateInput {
  name: string;
  description: string;
  content: string;
}
