import type {
  AudioChunkPayload,
  CommandEnvelope,
  RealtimeEvent,
  StartTurnPayload,
  TurnHandle,
  TurnRequest,
  VoiceInputHandle,
  VoiceInputRequest,
  VoiceTranscriptPayload,
} from "./contracts";
import { serializeModelProviderSelection } from "./contracts";
import { getBackendURL } from "./backendConfig";

export interface RealtimeSessionOptions {
  baseURL?: string;
  openTimeoutMs?: number;
}

let idCounter = 1;
// Keep in sync with maxCommandMessageBytes in the WebSocket handler.
const maxCommandMessageBytes = 16 * 1024 * 1024;
const messageTooLarge = "消息与附件体积超限，请减少附件数量或压缩图片后重试。";

export class RealtimeSessionClient {
  private readonly baseURL: string;
  private readonly openTimeoutMs: number;
  private socket: WebSocket | null = null;
  private socketToken = "";
  private socketPromise: Promise<WebSocket> | null = null;
  private readonly turns = new Map<string, { conversationId: string; onEvent: (event: RealtimeEvent) => void; cleanup: () => void }>();
  private readonly commandTurns = new Map<string, string>();
  private readonly serverTurns = new Map<string, string>();
  private readonly voiceInputs = new Map<string, {
    conversationId: string;
    onEvent: (event: RealtimeEvent) => void;
    stopWaiter?: () => void;
  }>();
  private readonly pendingVoiceStarts = new Map<string, { resolve: (handle: VoiceInputHandle) => void; reject: (error: unknown) => void; onEvent: (event: RealtimeEvent) => void }>();
  private accessToken = "";
  private subscription: { accessToken: string; onEvent: (event: RealtimeEvent) => void; onDisconnect?: () => void } | null = null;
  private speechSnapshot: RealtimeEvent | null = null;
  private reconnectTimer: number | undefined;
  private reconnectDelay = 1000;

  constructor(options: RealtimeSessionOptions = {}) {
    this.baseURL = options.baseURL ?? getBackendURL();
    this.openTimeoutMs = options.openTimeoutMs ?? 10000;
  }

  async startTurn(
    accessToken: string,
    request: TurnRequest,
    onEvent: (event: RealtimeEvent) => void,
  ): Promise<TurnHandle> {
    assertAccessToken(accessToken);

    const socket = await this.ensureSocket(accessToken);
    const conversationId = request.conversationId ?? "";
    const turnId = nextId("turn");

    const sendCommand = <TPayload>(
      type: CommandEnvelope<TPayload>["type"],
      payload?: TPayload,
    ) => {
      const command: CommandEnvelope<TPayload> = {
        id: nextId("cmd"),
        type,
        turn_id: turnId,
        payload,
        sent_at: new Date().toISOString(),
      };
      if (conversationId) {
        command.conversation_id = conversationId;
      }
      const message = JSON.stringify(command);
      if (type === "StartTurn" && new TextEncoder().encode(message).byteLength > maxCommandMessageBytes) {
        throw new Error(messageTooLarge);
      }
      this.commandTurns.set(command.id, turnId);
      socket.send(message);
    };

    const approvalResponse = (event: Event) => {
      const detail = (event as CustomEvent<{ requestId?: string; optionId?: string }>).detail;
      if (!detail?.requestId || !detail.optionId || this.approvalTurn(detail.requestId) !== turnId) return;
      sendCommand("ToolApprovalResponse", { id: detail.requestId, decision: detail.optionId });
    };
    window.addEventListener("tools:approval-response", approvalResponse);

    const cleanup = () => {
      window.removeEventListener("tools:approval-response", approvalResponse);
    };
    const close = () => {
      cleanup();
      this.detachTurn(turnId);
    };
    this.turns.set(turnId, { conversationId, onEvent, cleanup });

    try {
      sendCommand("StartTurn", normalizeStartTurnPayload(request));
    } catch (error) {
      close();
      throw error;
    }

    return {
      conversationId: conversationId || undefined,
      turnId,
      appendAudioChunk: (chunk: AudioChunkPayload) => {
        // Binary frame: [0xA1][sequence:4 BE][raw audio bytes].
        const frame = new Uint8Array(5 + chunk.data.byteLength);
        frame[0] = 0xA1;
        new DataView(frame.buffer).setUint32(1, chunk.sequence, false);
        frame.set(chunk.data, 5);
        socket.send(frame);
      },
      commitAudio: () => {
        sendCommand("CommitAudio");
      },
      cancel: () => {
        sendCommand("CancelTurn");
        // Keep the turn subscribed until the server sends TurnCanceled. The
        // recorder persists the partial assistant snapshot before that event;
        // detaching here loses the acknowledgement and leaves the UI unable
        // to reconcile the durable partial message.
        window.setTimeout(() => {
          if (this.turns.has(turnId)) this.detachTurn(turnId);
        }, 10000);
      },
      close,
    };
  }

  async connectRealtime(
    accessToken: string,
    onEvent: (event: RealtimeEvent) => void,
    onDisconnect?: () => void,
  ) {
    assertAccessToken(accessToken);
    this.subscription = { accessToken, onEvent, onDisconnect };
    if (this.speechSnapshot && this.socketToken === accessToken && this.socket?.readyState === WebSocket.OPEN) {
      onEvent(this.speechSnapshot);
    }
    await this.openSubscription();
  }

  private async openSubscription() {
    const subscription = this.subscription;
    if (!subscription) return;
    try {
      await this.ensureSocket(subscription.accessToken);
      if (this.subscription === subscription) this.reconnectDelay = 1000;
    } catch {
      if (this.subscription === subscription) this.scheduleReconnect();
    }
  }

  private scheduleReconnect() {
    if (!this.subscription || this.reconnectTimer !== undefined) return;
    this.reconnectTimer = window.setTimeout(() => {
      this.reconnectTimer = undefined;
      void this.openSubscription();
    }, this.reconnectDelay);
    this.reconnectDelay = Math.min(this.reconnectDelay * 2, 15000);
  }

  async startVoiceInput(
    accessToken: string,
    request: VoiceInputRequest,
    onEvent: (event: RealtimeEvent) => void,
  ): Promise<VoiceInputHandle> {
    assertAccessToken(accessToken);
    this.accessToken = accessToken;
    const socket = await this.ensureSocket(accessToken);
    const commandID = nextId("cmd");
    const conversationId = request.conversationId ?? "";
    const payload = {
      codec: request.codec,
      encoding: request.encoding,
      sample_rate: request.sampleRate,
      channels: request.channels,
      manual_prefix: request.manualPrefix,
    };
    return new Promise<VoiceInputHandle>((resolve, reject) => {
      this.pendingVoiceStarts.set(commandID, { resolve, reject, onEvent });
      const command: CommandEnvelope<typeof payload> = {
        id: commandID,
        type: "StartVoiceInput",
        conversation_id: conversationId || undefined,
        payload,
        sent_at: new Date().toISOString(),
      };
      try {
        socket.send(JSON.stringify(command));
      } catch (error) {
        this.pendingVoiceStarts.delete(commandID);
        reject(error);
      }
    }).then((handle) => {
      const record = this.voiceInputs.get(handle.voiceSessionId);
      if (record) record.onEvent = onEvent;
      return handle;
    });
  }

  // Cancels whatever is producing events for a conversation when the local
  // browser never started the turn (scheduled task runs, interface
  // automations). The server routes this to the in-flight task run when no
  // streaming turn matches.
  async cancelConversationTurn(accessToken: string, conversationId: string) {
    assertAccessToken(accessToken);
    if (!conversationId) return;
    const socket = await this.ensureSocket(accessToken);
    socket.send(JSON.stringify({
      id: nextId("cmd"),
      type: "CancelTurn",
      conversation_id: conversationId,
      sent_at: new Date().toISOString(),
    }));
  }

  close() {
    this.subscription = null;
    window.clearTimeout(this.reconnectTimer);
    this.reconnectTimer = undefined;
    this.reconnectDelay = 1000;
    this.closeSocket();
  }

  private closeSocket() {
    for (const turn of this.turns.values()) turn.cleanup();
    this.turns.clear();
    this.commandTurns.clear();
    this.serverTurns.clear();
    this.approvalTurns.clear();
    this.voiceInputs.clear();
    this.pendingVoiceStarts.forEach(({ reject }) => reject(new Error("Realtime connection closed")));
    this.pendingVoiceStarts.clear();
    this.speechSnapshot = null;
    const socket = this.socket;
    this.socket = null;
    this.socketToken = "";
    this.socketPromise = null;
    socket?.close();
  }

  private async ensureSocket(accessToken: string) {
    if (this.socket && this.socketToken === accessToken && this.socket.readyState === WebSocket.OPEN) {
      return this.socket;
    }
    if (this.socketPromise && this.socketToken === accessToken) {
      return this.socketPromise;
    }
    this.closeSocket();
    this.socketToken = accessToken;
    const socket = new WebSocket(makeWebSocketURL(this.baseURL, accessToken));
    this.socket = socket;
    this.socketPromise = waitForOpen(socket, this.openTimeoutMs).then(() => {
      if (this.socket !== socket) throw new Error("Realtime connection was replaced");
      socket.onmessage = (message) => {
        if (message.data instanceof ArrayBuffer || message.data instanceof Blob) {
          void this.handleBinaryMessage(message.data);
          return;
        }
        this.handleMessage(socket, message);
      };
      socket.onclose = (event) => this.handleSocketClose(socket, event?.code);
      return socket;
    }).catch((error) => {
      if (this.socket === socket) this.closeSocket();
      throw error;
    });
    return this.socketPromise;
  }

  // Server TTS audio arrives as binary frames ([0xA2][seq:4 BE][bytes])
  // preceded by a TTSChunk boundary text event. Pair them so consumers get
  // one event carrying both the metadata payload and raw audio.
  private lastTTSBoundary: { payload: Record<string, unknown>; turnId: string } | null = null;

  private async handleBinaryMessage(data: ArrayBuffer | Blob) {
    const bytes = data instanceof Blob ? new Uint8Array(await data.arrayBuffer()) : new Uint8Array(data);
    if (bytes.byteLength < 5) return;
    const frameType = bytes[0];
    if (frameType !== 0xA2) return;
    const sequence = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength).getUint32(1, false);
    const audio = bytes.slice(5);
    const boundary = this.lastTTSBoundary;
    if (!boundary) return;
    this.lastTTSBoundary = null;
    const synthesized = {
      ...boundary,
      type: "TTSChunk",
      payload: { ...boundary.payload, sequence },
      data: audio,
    } as unknown as RealtimeEvent;
    const turn = this.turns.get(boundary.turnId);
    if (turn) {
      turn.onEvent(synthesized);
    } else {
      this.subscription?.onEvent(synthesized);
    }
  }

  private handleMessage(socket: WebSocket, message: MessageEvent) {
    if (this.socket !== socket) return;
    let event: RealtimeEvent;
    try {
      event = JSON.parse(String(message.data)) as RealtimeEvent;
    } catch {
      return;
    }
    if (event.type === "SpeechAvailabilityChanged") {
      this.speechSnapshot = event;
      this.subscription?.onEvent(event);
      return;
    }
    const voicePayload = readVoicePayload(event);
    if (event.type === "VoiceInputStarted" && event.correlation_id && voicePayload?.voice_session_id) {
      const pending = this.pendingVoiceStarts.get(event.correlation_id);
      if (pending) {
        this.pendingVoiceStarts.delete(event.correlation_id);
        const voiceSessionId = voicePayload.voice_session_id;
        const record: { conversationId: string; onEvent: (event: RealtimeEvent) => void; stopWaiter?: () => void } = {
          conversationId: event.conversation_id ?? "",
          onEvent: pending.onEvent,
        };
        this.voiceInputs.set(voiceSessionId, record);
        const handle: VoiceInputHandle = {
          voiceSessionId,
          appendAudioChunk: (chunk) => {
            const frame = new Uint8Array(5 + chunk.data.byteLength);
            frame[0] = 0xA1;
            new DataView(frame.buffer).setUint32(1, chunk.sequence, false);
            frame.set(chunk.data, 5);
            socket.send(frame);
          },
          stop: (reason = "user") => this.stopVoiceInput(socket, voiceSessionId, reason),
          close: () => {
            this.voiceInputs.delete(voiceSessionId);
          },
        };
        pending.resolve(handle);
        record.onEvent(event);
        return;
      }
    }
    if (event.correlation_id && (event.type === "TurnFailed" || event.type === "VoiceInputFailed")) {
      const pending = this.pendingVoiceStarts.get(event.correlation_id);
      if (pending) {
        this.pendingVoiceStarts.delete(event.correlation_id);
        const payload = event.payload as { user_message?: string; error?: string } | undefined;
        pending.reject(new Error(payload?.user_message ?? payload?.error ?? "Voice input failed"));
        return;
      }
    }
    if (voicePayload?.voice_session_id) {
      const record = this.voiceInputs.get(voicePayload.voice_session_id);
      if (record) {
        record.onEvent(event);
        if (event.type === "VoiceInputStopped" || event.type === "VoiceInputFailed") {
          record.stopWaiter?.();
          this.voiceInputs.delete(voicePayload.voice_session_id);
        }
        return;
      }
    }
    // The browser creates a local turn ID, while Conversation Host assigns a
    // different persistent turn ID. Correlation IDs are present on most
    // events, but the server turn mapping also keeps routing robust for
    // events emitted without one.
    const correlatedTurnId = event.correlation_id ? this.commandTurns.get(event.correlation_id) : undefined;
    const turnId = correlatedTurnId
      ?? (event.turn_id ? this.serverTurns.get(event.turn_id) : undefined)
      ?? (event.turn_id && this.turns.has(event.turn_id) ? event.turn_id : undefined);
    if (!turnId) {
      if (event.conversation_id) {
        this.subscription?.onEvent(event);
      }
      return;
    }
    if (event.turn_id && event.turn_id !== turnId) {
      this.serverTurns.set(event.turn_id, turnId);
    }
    const turn = this.turns.get(turnId);
    if (!turn) {
      this.subscription?.onEvent(event);
      return;
    }
    if (event.type === "ToolApprovalRequested" && event.payload && typeof event.payload === "object" && "id" in event.payload && typeof event.payload.id === "string") {
      this.approvalTurns.set(event.payload.id, turnId);
    }
    if (event.type === "TTSChunk") {
      // Hold the boundary; the binary audio frame follows immediately and
      // completes the event before it reaches consumers.
      this.lastTTSBoundary = { payload: (event.payload ?? {}) as Record<string, unknown>, turnId };
      return;
    }
    turn.onEvent(event);
    if (isTerminalEvent(event)) this.detachTurn(turnId);
  }

  private readonly approvalTurns = new Map<string, string>();

  private approvalTurn(requestId: string) {
    return this.approvalTurns.get(requestId);
  }

  private detachTurn(turnId: string) {
    this.turns.get(turnId)?.cleanup();
    this.turns.delete(turnId);
    for (const [commandId, mappedTurnId] of this.commandTurns) {
      if (mappedTurnId === turnId) this.commandTurns.delete(commandId);
    }
    for (const [serverTurnId, mappedTurnId] of this.serverTurns) {
      if (mappedTurnId === turnId) this.serverTurns.delete(serverTurnId);
    }
    for (const [requestId, mappedTurnId] of this.approvalTurns) {
      if (mappedTurnId === turnId) this.approvalTurns.delete(requestId);
    }
  }

  private handleSocketClose(socket: WebSocket, code?: number) {
    if (this.socket !== socket) return;
    this.socket = null;
    this.socketPromise = null;
    this.speechSnapshot = null;
    this.subscription?.onDisconnect?.();
    this.scheduleReconnect();
    const active = [...this.turns.entries()];
    this.turns.clear();
    this.commandTurns.clear();
    this.serverTurns.clear();
    this.approvalTurns.clear();
    this.pendingVoiceStarts.forEach(({ reject }) => reject(new Error("Realtime connection closed")));
    this.pendingVoiceStarts.clear();
    const voiceInputs = [...this.voiceInputs.entries()];
    this.voiceInputs.clear();
    voiceInputs.forEach(([voiceSessionId, input]) => input.onEvent({
      id: nextId("evt"), type: "VoiceInputFailed", conversation_id: input.conversationId,
      created_at: new Date().toISOString(), payload: { voice_session_id: voiceSessionId, revision: 0, text: "", error: "Realtime connection closed" },
    } as RealtimeEvent));
    active.forEach(([turnId, turn]) => {
      turn.cleanup();
      turn.onEvent(makeTransportFailedEvent(turnId, turn.conversationId, code === 1009 ? messageTooLarge : undefined));
    });
  }

  private stopVoiceInput(socket: WebSocket, voiceSessionId: string, reason: "user" | "max_duration") {
    const record = this.voiceInputs.get(voiceSessionId);
    if (!record) return Promise.resolve();
    return new Promise<void>((resolve) => {
      record.stopWaiter = resolve;
      socket.send(JSON.stringify({
        id: nextId("cmd"),
        type: "StopVoiceInput",
        payload: { voice_session_id: voiceSessionId, reason },
        sent_at: new Date().toISOString(),
      }));
    });
  }

}

function isTerminalEvent(event: RealtimeEvent) {
  return event.type === "TurnCompleted" || event.type === "TurnCanceled" || event.type === "TurnFailed";
}

function readVoicePayload(event: RealtimeEvent): VoiceTranscriptPayload | undefined {
  if (!event.payload || typeof event.payload !== "object") return undefined;
  const payload = event.payload as Partial<VoiceTranscriptPayload>;
  return typeof payload.voice_session_id === "string" ? payload as VoiceTranscriptPayload : undefined;
}

function nextId(prefix: string) {
  const value = `${prefix}_${idCounter.toString(36)}`;
  idCounter += 1;
  return value;
}

function makeWebSocketURL(baseURL: string, accessToken: string) {
  const origin =
    baseURL ||
    (typeof window === "undefined"
      ? "http://localhost"
      : window.location.origin);
  const url = new URL("/ws", origin);
  url.protocol = url.protocol === "https:" ? "wss:" : "ws:";
  url.searchParams.set("access_token", accessToken);
  url.searchParams.set("speech_state", "1");
  return url.toString();
}

function normalizeStartTurnPayload(request: TurnRequest): StartTurnPayload {
  const payload: StartTurnPayload = {
    agent_id: request.agentId,
    ...request.capabilities,
  };

  if (request.text) {
    payload.audio_text = request.text;
  }
  if (request.providerId) payload.provider_id = request.providerId;
  if (request.model) payload.model = request.model;
  if (request.provider) payload.provider = serializeModelProviderSelection(request.provider);
  if (request.toolPermissionMode) payload.tool_permission_mode = request.toolPermissionMode;
  if (request.referenceContext?.length) payload.reference_context = request.referenceContext;
  if (request.images?.length) payload.images = request.images;

  return payload;
}


function assertAccessToken(accessToken: string) {
  if (!accessToken) {
    throw new Error("Not logged in");
  }
}

function makeTransportFailedEvent(
  turnId: string,
  conversationId: string,
  message = "Realtime connection closed",
): RealtimeEvent {
  return {
    id: nextId("evt"),
    type: "TurnFailed",
    conversation_id: conversationId || undefined,
    turn_id: turnId,
    trace_id: nextId("trace"),
    created_at: new Date().toISOString(),
    payload: {
      stage: "transport",
      retryable: true,
      user_message: message,
      trace_id: nextId("trace"),
    },
  };
}

function waitForOpen(socket: WebSocket, timeoutMs: number) {
  if (socket.readyState === WebSocket.OPEN) {
    return Promise.resolve();
  }

  return new Promise<void>((resolve, reject) => {
    const timeout = window.setTimeout(() => {
      cleanup();
      reject(new Error("WebSocket connection timed out"));
    }, timeoutMs);

    const cleanup = () => {
      window.clearTimeout(timeout);
      socket.onopen = null;
      socket.onerror = null;
      socket.onclose = null;
    };

    socket.onopen = () => {
      cleanup();
      resolve();
    };
    socket.onerror = () => {
      cleanup();
      reject(new Error("WebSocket connection failed"));
    };
    socket.onclose = () => {
      cleanup();
      reject(new Error("WebSocket connection closed before opening"));
    };
  });
}
