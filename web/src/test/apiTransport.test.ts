import { afterEach, expect, test, vi } from "vitest";
import { ApiVoiceAgentTransport } from "../client/apiTransport";
import type { RealtimeEvent } from "../client/contracts";

test("api transport delegates to injected HTTP and realtime clients", async () => {
  const http = {
    login: vi.fn(async () => "token_1"),
    saveAgent: vi.fn(async () => ({
      id: "agent_1",
      name: "Coach",
      systemPrompt: "Help clearly.",
      voice: "Warm studio",
      temperature: 0.4,
    })),
  };
  const realtime = {
    startTurn: vi.fn(async () => ({
      turnId: "turn_1",
      appendAudioChunk: vi.fn(),
      commitAudio: vi.fn(),
      cancel: vi.fn(),
    })),
  };
  const transport = new ApiVoiceAgentTransport(http, realtime);

  await expect(transport.login("admin", "123456")).resolves.toBe("token_1");

  const draft = {
    name: "Coach",
    systemPrompt: "Help clearly.",
    voice: "Warm studio",
    temperature: 0.4,
  };
  await transport.saveAgent(draft);

  const onEvent = vi.fn();
  const request = {
    agentId: "agent_1",
    capabilities: {
      codec: "pcm" as const,
      encoding: "pcm_s16le" as const,
      sample_rate: 16000,
      channels: 1,
      output_mode: "audio_text" as const,
      can_play_audio: true,
      can_show_text: true,
      duplex: false,
    },
  };
  await transport.startTurn(request, onEvent);

  expect(http.login).toHaveBeenCalledWith("admin", "123456");
  expect(http.saveAgent).toHaveBeenCalledWith("token_1", draft);
  expect(realtime.startTurn).toHaveBeenCalledWith("token_1", request, onEvent);
});

afterEach(() => {
  vi.useRealTimers();
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("logs in and saves an agent through HTTP with bearer authorization", async () => {
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
    if (url === "https://api.example/auth/login") {
      expect(init?.method).toBe("POST");
      expect(init?.headers).toEqual(
        expect.objectContaining({ "Content-Type": "application/json" }),
      );
      expect(JSON.parse(String(init?.body))).toEqual({
        account: "admin",
        password: "123456",
      });
      return new Response(JSON.stringify({ access_token: "token_1" }), {
        status: 200,
      });
    }

    if (url === "https://api.example/agents") {
      expect(init?.method).toBe("POST");
      expect(init?.headers).toEqual(
        expect.objectContaining({
          Authorization: "Bearer token_1",
          "Content-Type": "application/json",
        }),
      );
      expect(JSON.parse(String(init?.body))).toEqual({
        name: "Coach",
        primary_working_dir: "",
        additional_working_dirs: [],
        mcp_servers: [],
        system_prompt_mode: "code",
      });
      return new Response(
        JSON.stringify({
          id: "agent_1",
          name: "Coach",
          description: "",
          system_prompt: "Help clearly.",
          created_at: "2026-06-20T00:00:00Z",
        }),
        { status: 200 },
      );
    }

    throw new Error(`unexpected url ${url}`);
  });
  vi.stubGlobal("fetch", fetchMock);

  const transport = new ApiVoiceAgentTransport({ baseURL: "https://api.example" });
  await expect(transport.login("admin", "123456")).resolves.toBe("token_1");

  await expect(
    transport.saveAgent({
      name: "Coach",
      systemPrompt: "Help clearly.",
      voice: "Warm studio",
      temperature: 0.4,
      systemPromptMode: "code",
    }),
  ).resolves.toEqual({
    id: "agent_1",
    name: "Coach",
    systemPrompt: "Help clearly.",
    voice: "Warm studio",
    temperature: 0.4,
    systemPromptMode: "code",
  });
});

test("reads skills through the authenticated HTTP API", async () => {
  const fetchMock = vi.fn(async (url: string, init?: RequestInit) => {
    expect(init?.headers).toEqual({ Authorization: "Bearer skill_token" });
    if (url === "https://api.example/v1/skills") {
      return new Response(JSON.stringify({
        items: [{ name: "review", description: "Review code" }],
      }), { status: 200 });
    }
    if (url === "https://api.example/v1/skills/review") {
      return new Response(JSON.stringify({
        name: "review",
        description: "Review code",
        content: "Review carefully.",
      }), { status: 200 });
    }
    throw new Error(`unexpected url ${url}`);
  });
  vi.stubGlobal("fetch", fetchMock);

  const transport = new ApiVoiceAgentTransport({ baseURL: "https://api.example" });
  transport.useAccessToken("skill_token");

  await expect(transport.listSkills()).resolves.toEqual([
    { name: "review", description: "Review code" },
  ]);
  await expect(transport.readSkill("review")).resolves.toEqual({
    name: "review",
    description: "Review code",
    content: "Review carefully.",
  });
});

test("opens websocket with access token and streams turn commands in order", async () => {
  const sockets: FakeWebSocket[] = [];
  vi.stubGlobal(
    "WebSocket",
    class extends FakeWebSocket {
      constructor(url: string) {
        super(url);
        sockets.push(this);
      }
    },
  );

  const transport = new ApiVoiceAgentTransport({ baseURL: "https://api.example" });
  await loginWithToken(transport, "ws_token");

  const events: RealtimeEvent[] = [];
  const handle = await transport.startTurn(
    {
      agentId: "agent_1",
      conversationId: "conv_1",
      capabilities: {
        codec: "pcm",
        encoding: "pcm_s16le",
        sample_rate: 16000,
        channels: 1,
        output_mode: "audio_text",
        can_play_audio: true,
        can_show_text: true,
        duplex: false,
      },
    },
    (event) => events.push(event),
  );

  expect(sockets).toHaveLength(1);
  expect(sockets[0].url).toBe("wss://api.example/ws?access_token=ws_token&speech_state=1");

  handle.appendAudioChunk({
    sequence: 1,
    codec: "pcm",
    encoding: "pcm_s16le",
    sample_rate: 16000,
    channels: 1,
    data: new Uint8Array([1, 2]),
  });
  handle.commitAudio();

  const commands = sockets[0].sent.map((message) => JSON.parse(message));
  expect(commands.map((command) => command.type)).toEqual([
    "StartTurn",
    "CommitAudio",
  ]);
  expect(commands.map((command) => command.turn_id)).toEqual([
    handle.turnId,
    handle.turnId,
  ]);
  // Audio rides one binary frame: [0xA1][seq:4 BE][raw bytes].
  expect(sockets[0].binarySent).toHaveLength(1);
  const frame = sockets[0].binarySent[0];
  expect(frame[0]).toBe(0xA1);
  expect(new DataView(frame.buffer, frame.byteOffset, frame.byteLength).getUint32(1, false)).toBe(1);
  expect(Array.from(frame.slice(5))).toEqual([1, 2]);
  expect(commands[0]).toMatchObject({
    type: "StartTurn",
    conversation_id: "conv_1",
    payload: {
      agent_id: "agent_1",
      codec: "pcm",
      encoding: "pcm_s16le",
      sample_rate: 16000,
      channels: 1,
    },
  });

  sockets[0].emitMessage({
    id: "evt_1",
    type: "TurnStarted",
    conversation_id: "conv_1",
    turn_id: handle.turnId,
    created_at: "2026-06-20T00:00:00Z",
    payload: null,
  });
  expect(events).toHaveLength(1);
  expect(events[0].type).toBe("TurnStarted");
});

test("routes server turn events back to the local turn after the first event", async () => {
  const sockets: FakeWebSocket[] = [];
  vi.stubGlobal(
    "WebSocket",
    class extends FakeWebSocket {
      constructor(url: string) {
        super(url);
        sockets.push(this);
      }
    },
  );

  const transport = new ApiVoiceAgentTransport({ baseURL: "https://api.example" });
  await loginWithToken(transport, "ws_token");
  const events: RealtimeEvent[] = [];
  const handle = await transport.startTurn(
    {
      agentId: "agent_1",
      conversationId: "conv_1",
      capabilities: {
        codec: "pcm",
        encoding: "pcm_s16le",
        sample_rate: 16000,
        channels: 1,
        output_mode: "audio_text",
        can_play_audio: false,
        can_show_text: true,
        duplex: false,
      },
    },
    (event) => events.push(event),
  );

  const startCommand = JSON.parse(sockets[0].sent[0]) as { id: string };
  sockets[0].emitMessage({
    id: "evt_started",
    type: "TurnStarted",
    correlation_id: startCommand.id,
    conversation_id: "conv_1",
    turn_id: "server_turn_1",
    created_at: "2026-06-20T00:00:00Z",
    payload: null,
  });
  sockets[0].emitMessage({
    id: "evt_delta",
    type: "LLMDelta",
    conversation_id: "conv_1",
    turn_id: "server_turn_1",
    created_at: "2026-06-20T00:00:01Z",
    payload: { text: "流式回答" },
  });

  expect(events.map((event) => event.type)).toEqual(["TurnStarted", "LLMDelta"]);
  expect(events[1].turn_id).toBe("server_turn_1");
  expect(handle.turnId).not.toBe("server_turn_1");
});

test("serializes typed text as audio_text in the start turn payload", async () => {
  const sockets: FakeWebSocket[] = [];
  vi.stubGlobal(
    "WebSocket",
    class extends FakeWebSocket {
      constructor(url: string) {
        super(url);
        sockets.push(this);
      }
    },
  );

  const transport = new ApiVoiceAgentTransport({ baseURL: "https://api.example" });
  await loginWithToken(transport, "ws_token");

  await transport.startTurn(
    {
      agentId: "agent_1",
      text: "请帮我预约明天上午",
      capabilities: {
        codec: "pcm",
        encoding: "pcm_s16le",
        sample_rate: 16000,
        channels: 1,
        output_mode: "audio_text",
        can_play_audio: false,
        can_show_text: true,
        duplex: false,
      },
    },
    () => undefined,
  );

  const startTurn = JSON.parse(sockets[0].sent[0]);
  expect(startTurn).toMatchObject({
    type: "StartTurn",
    payload: {
      agent_id: "agent_1",
      audio_text: "请帮我预约明天上午",
      codec: "pcm",
      encoding: "pcm_s16le",
      sample_rate: 16000,
      channels: 1,
      output_mode: "audio_text",
      can_play_audio: false,
      can_show_text: true,
      duplex: false,
    },
  });
});

test("emits TurnFailed when websocket closes unexpectedly after opening", async () => {
  const sockets: FakeWebSocket[] = [];
  vi.stubGlobal(
    "WebSocket",
    class extends FakeWebSocket {
      constructor(url: string) {
        super(url);
        sockets.push(this);
      }
    },
  );

  const transport = new ApiVoiceAgentTransport({
    baseURL: "https://api.example",
  });
  await loginWithToken(transport, "ws_token");

  const events: RealtimeEvent[] = [];
  const handle = await transport.startTurn(
    {
      agentId: "agent_1",
      capabilities: {
        codec: "pcm",
        encoding: "pcm_s16le",
        sample_rate: 48000,
        channels: 1,
        output_mode: "audio_text",
        can_play_audio: true,
        can_show_text: true,
        duplex: false,
      },
    },
    (event) => events.push(event),
  );

  sockets[0].emitClose();

  expect(events).toHaveLength(1);
  expect(events[0]).toMatchObject({
    type: "TurnFailed",
    turn_id: handle.turnId,
    payload: {
      stage: "transport",
      retryable: true,
      user_message: "Realtime connection closed",
    },
  });
});

test("does not fabricate a conversation id before server confirmation", async () => {
  const sockets: FakeWebSocket[] = [];
  vi.stubGlobal(
    "WebSocket",
    class extends FakeWebSocket {
      constructor(url: string) {
        super(url);
        sockets.push(this);
      }
    },
  );

  const transport = new ApiVoiceAgentTransport({ baseURL: "https://api.example" });
  await loginWithToken(transport, "ws_token");

  const handle = await transport.startTurn(
    {
      agentId: "agent_1",
      capabilities: {
        codec: "pcm",
        encoding: "pcm_s16le",
        sample_rate: 48000,
        channels: 1,
        output_mode: "audio_text",
        can_play_audio: true,
        can_show_text: true,
        duplex: false,
      },
    },
    () => undefined,
  );

  expect(handle.conversationId).toBeUndefined();
  const startTurn = JSON.parse(sockets[0].sent[0]);
  expect(startTurn.conversation_id).toBeUndefined();
});

test("closes websocket when opening a turn fails", async () => {
  const sockets: ErroringWebSocket[] = [];
  vi.stubGlobal(
    "WebSocket",
    class extends ErroringWebSocket {
      constructor(url: string) {
        super(url);
        sockets.push(this);
      }
    },
  );

  const transport = new ApiVoiceAgentTransport({ baseURL: "https://api.example" });
  await loginWithToken(transport, "ws_token");

  await expect(
    transport.startTurn(
      {
        agentId: "agent_1",
        capabilities: {
          codec: "pcm",
          encoding: "pcm_s16le",
          sample_rate: 48000,
          channels: 1,
          output_mode: "audio_text",
          can_play_audio: true,
          can_show_text: true,
          duplex: false,
        },
      },
      () => undefined,
    ),
  ).rejects.toThrow("WebSocket connection failed");

  expect(sockets).toHaveLength(1);
  expect(sockets[0].closed).toBe(true);
  expect(sockets[0].readyState).toBe(3);
});

test("rejects when websocket closes before opening", async () => {
  const sockets: ClosingWebSocket[] = [];
  vi.stubGlobal(
    "WebSocket",
    class extends ClosingWebSocket {
      constructor(url: string) {
        super(url);
        sockets.push(this);
      }
    },
  );

  const transport = new ApiVoiceAgentTransport({ baseURL: "https://api.example" });
  await loginWithToken(transport, "ws_token");

  await expect(
    transport.startTurn(
      {
        agentId: "agent_1",
        capabilities: {
          codec: "pcm",
          encoding: "pcm_s16le",
          sample_rate: 48000,
          channels: 1,
          output_mode: "audio_text",
          can_play_audio: true,
          can_show_text: true,
          duplex: false,
        },
      },
      () => undefined,
    ),
  ).rejects.toThrow("WebSocket connection closed before opening");

  expect(sockets).toHaveLength(1);
  expect(sockets[0].closed).toBe(true);
  expect(sockets[0].readyState).toBe(3);
});

test("times out when websocket never opens", async () => {
  vi.useFakeTimers();
  const sockets: NeverOpeningWebSocket[] = [];
  vi.stubGlobal(
    "WebSocket",
    class extends NeverOpeningWebSocket {
      constructor(url: string) {
        super(url);
        sockets.push(this);
      }
    },
  );

  const transport = new ApiVoiceAgentTransport({
    baseURL: "https://api.example",
    openTimeoutMs: 25,
  });
  await loginWithToken(transport, "ws_token");

  const promise = transport.startTurn(
    {
      agentId: "agent_1",
      capabilities: {
        codec: "pcm",
        encoding: "pcm_s16le",
        sample_rate: 48000,
        channels: 1,
        output_mode: "audio_text",
        can_play_audio: true,
        can_show_text: true,
        duplex: false,
      },
    },
    () => undefined,
  );

  const assertion = expect(promise).rejects.toThrow(
    "WebSocket connection timed out",
  );
  await vi.advanceTimersByTimeAsync(25);
  await assertion;
  expect(sockets).toHaveLength(1);
  expect(sockets[0].closed).toBe(true);
  vi.useRealTimers();
});

async function loginWithToken(transport: ApiVoiceAgentTransport, token: string) {
  vi.stubGlobal(
    "fetch",
    vi.fn(async () => new Response(JSON.stringify({ access_token: token }))),
  );
  await transport.login("admin", "123456");
}

test("delivers speech status and reconnects only after the product socket closes", async () => {
  vi.useFakeTimers();
  try {
    const sockets: FakeWebSocket[] = [];
    vi.stubGlobal("WebSocket", class extends FakeWebSocket {
      constructor(url: string) {
        super(url);
        sockets.push(this);
      }
    });
    const transport = new ApiVoiceAgentTransport({ baseURL: "https://api.example" });
    transport.useAccessToken("test-token");
    const onEvent = vi.fn();
    const onDisconnect = vi.fn();
    await transport.connectRealtime(onEvent, onDisconnect);

    const disabled = { enabled: false, ready: false, checking: false };
    const event = {
      id: "speech-1", type: "SpeechAvailabilityChanged", created_at: new Date().toISOString(),
      payload: { asr: { ...disabled, enabled: true, ready: true }, tts: disabled },
    };
    sockets[0].emitMessage(event);
    expect(onEvent).toHaveBeenLastCalledWith(event);
    await vi.advanceTimersByTimeAsync(10000);
    expect(sockets).toHaveLength(1);

    sockets[0].emitClose();
    expect(onDisconnect).toHaveBeenCalledOnce();
    await vi.advanceTimersByTimeAsync(1000);
    expect(sockets).toHaveLength(2);
    const newSnapshot = { ...event, id: "speech-2", payload: { asr: disabled, tts: disabled } };
    sockets[1].emitMessage(newSnapshot);
    expect(onEvent).toHaveBeenLastCalledWith(newSnapshot);
    transport.disconnectRealtime();
    await vi.advanceTimersByTimeAsync(10000);
    expect(sockets).toHaveLength(2);
  } finally {
    vi.useRealTimers();
  }
});

class FakeWebSocket extends EventTarget {
  static readonly CONNECTING = 0;
  static readonly OPEN = 1;
  static readonly CLOSED = 3;
  readonly OPEN = 1;
  readyState = FakeWebSocket.OPEN;
  sent: string[] = [];
  onmessage: ((event: MessageEvent<string>) => void) | null = null;
  onopen: ((event: Event) => void) | null = null;
  onclose: ((event: CloseEvent) => void) | null = null;
  onerror: ((event: Event) => void) | null = null;

  constructor(
    readonly url: string,
    autoOpen = true,
  ) {
    super();
    if (autoOpen) {
      queueMicrotask(() => {
        this.onopen?.(new Event("open"));
      });
    }
  }

  binarySent: Uint8Array[] = [];

  send(message: string | ArrayBuffer | Uint8Array) {
    if (typeof message === "string") {
      this.sent.push(message);
      return;
    }
    this.binarySent.push(message instanceof ArrayBuffer ? new Uint8Array(message) : message);
  }

  close() {
    this.readyState = FakeWebSocket.CLOSED;
  }

  emitClose() {
    this.readyState = FakeWebSocket.CLOSED;
    this.onclose?.(new CloseEvent("close"));
  }

  emitMessage(data: unknown) {
    this.onmessage?.(new MessageEvent("message", { data: JSON.stringify(data) }));
  }
}

class ErroringWebSocket extends FakeWebSocket {
  closed = false;

  constructor(url: string) {
    super(url, false);
    this.readyState = FakeWebSocket.CONNECTING;
    queueMicrotask(() => {
      this.onerror?.(new Event("error"));
    });
  }

  override close() {
    this.closed = true;
    super.close();
  }
}

class ClosingWebSocket extends FakeWebSocket {
  closed = false;

  constructor(url: string) {
    super(url, false);
    this.readyState = FakeWebSocket.CONNECTING;
    queueMicrotask(() => {
      this.onclose?.(new CloseEvent("close"));
    });
  }

  override close() {
    this.closed = true;
    super.close();
  }
}

class NeverOpeningWebSocket extends FakeWebSocket {
  closed = false;

  constructor(url: string) {
    super(url, false);
    this.readyState = FakeWebSocket.CONNECTING;
  }

  override close() {
    this.closed = true;
    super.close();
  }
}
