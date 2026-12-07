import { FormEvent, useCallback, useEffect, useReducer, useRef, useState } from "react";
import type {
  AgentConfig,
  DraftAgentConfig,
  RealtimeEvent,
  TurnHandle,
	VoiceInputHandle,
	MCPServerConfig,
	ModelProviderSelection,
  PromptReference,
} from "../client/contracts";
import type { VoiceAgentClient } from "../client/VoiceAgentClient";
import type { AudioRecorderLike } from "../client/audioRecorder";
import { StreamingAudioPlayer } from "../client/streamingAudioPlayer";
import {
  initialRuntimeState,
  runtimeReducer,
  type RuntimeState,
} from "../state/runtimeReducer";

const defaultDraft: DraftAgentConfig = {
  name: "Clinic Intake",
  systemPrompt: "",
  systemPromptMode: "code",
  customInstructions: "",
  voice: "Warm studio",
  temperature: 0.4,
  primaryWorkingDir: "",
  additionalWorkingDirs: [],
  mcpServers: [],
  defaultProviderId: "",
  defaultModelId: "",
  reasoningEffort: "",
};

const defaultRecorderStartTimeoutMs = 10000;
const AGENT_DRAFT_STORAGE_KEY = "runtime.agent-draft";
// How many non-active conversations keep their last runtime state in memory.
const IDLE_RUNTIME_STATE_LIMIT = 6;

interface UseAgentRuntimeOptions {
  client: VoiceAgentClient;
  recorderFactory: () => AudioRecorderLike;
  recorderStartTimeoutMs?: number;
  activeConversationId?: string;
}

export function useAgentRuntime({
  client,
  recorderFactory,
  recorderStartTimeoutMs = defaultRecorderStartTimeoutMs,
  activeConversationId = "",
}: UseAgentRuntimeOptions) {
  const [draft, setDraft] = useState<DraftAgentConfig>(readStoredDraft);
  const [agent, setAgent] = useState<AgentConfig | null>(null);
  const agentRef = useRef<AgentConfig | null>(null);
  const ensureAgentPromiseRef = useRef<Promise<AgentConfig | null> | null>(null);
  const [runtime, dispatchRuntime] = useReducer(
    runtimeReducer,
    initialRuntimeState,
  );
  const runtimeByConversationRef = useRef<Record<string, RuntimeState>>({});
  const [isSaving, setIsSaving] = useState(false);
  const [activeTurnState, setActiveTurnState] = useState<Record<string, boolean>>({});
  const [runtimeStates, setRuntimeStates] = useState<Record<string, RuntimeState>>({});
  const [isRecording, setIsRecording] = useState(false);
  const [turnHandle, setTurnHandle] = useState<TurnHandle | null>(null);
  const [recorder, setRecorder] = useState<AudioRecorderLike | null>(null);
  const turnHandlesRef = useRef<Record<string, TurnHandle>>({});
  const voiceInputRef = useRef<VoiceInputHandle | null>(null);
  const voiceInputTimerRef = useRef<number | null>(null);
  const recorderRef = useRef<AudioRecorderLike | null>(null);
  const isMountedRef = useRef(true);
  const pendingStartRef = useRef<{ canceled: boolean } | null>(null);
  const audioPlayerRef = useRef<StreamingAudioPlayer | null>(null);
  const sessionGenerationRef = useRef(0);
  const activeConversationIdRef = useRef(activeConversationId);
  const selectedRuntimeConversationIdRef = useRef("");
  const runtimeConversationIdsRef = useRef<Record<string, string>>({});
  const activeTurnStateRef = useRef<Record<string, boolean>>({});
  const runtimeKey = (conversationId?: string) => conversationId || "draft";
  const dispatchRuntimeFor = useCallback((conversationId: string | undefined, action: Parameters<typeof runtimeReducer>[1]) => {
    const key = runtimeKey(conversationId);
    const current = runtimeByConversationRef.current[key] ?? initialRuntimeState;
    const next = runtimeReducer(current, action);
    runtimeByConversationRef.current[key] = next;
    setRuntimeStates((states) => ({ ...states, [key]: next }));
    if (key === runtimeKey(activeConversationIdRef.current)) {
      dispatchRuntime({ type: "restore", state: next });
    }
  }, []);
  const dispatchActiveRuntime = useCallback((action: Parameters<typeof runtimeReducer>[1]) => {
    dispatchRuntimeFor(activeConversationIdRef.current, action);
  }, [dispatchRuntimeFor]);
  const normalizeRuntimeState = useCallback((state: RuntimeState, conversationId: string) => {
    const key = runtimeKey(conversationId);
    if (!activeTurnStateRef.current[key]) return state;
    if (state.phase === "busy" && state.status !== "Ready") return state;
    return {
      ...state,
      status: state.status === "Ready" ? "Processing" : state.status,
      phase: "busy" as const,
    };
  }, []);
  useEffect(() => {
    activeConversationIdRef.current = activeConversationId;
    selectedRuntimeConversationIdRef.current = runtimeConversationIdsRef.current[activeConversationId] ?? selectedRuntimeConversationIdRef.current;
    setTurnHandle(turnHandlesRef.current[activeConversationId] ?? null);
    const key = runtimeKey(activeConversationId);
    evictIdleRuntimeStates(activeConversationId);
    const restored = normalizeRuntimeState(runtimeByConversationRef.current[key] ?? initialRuntimeState, activeConversationId);
    runtimeByConversationRef.current[key] = restored;
    dispatchRuntime({ type: "restore", state: restored });
  }, [activeConversationId, normalizeRuntimeState]);
  // Idle conversations keep their last runtime state — turn blocks with tool
  // outputs and streamed text — forever without this eviction. Long sessions
  // would then accumulate every conversation ever opened in memory. Keep a
  // small LRU window and reset the rest to the empty state; a turn running in
  // the background or recoverable from the server is never evicted.
  const evictIdleRuntimeStates = useCallback((keepConversationId?: string) => {
    const keepKey = runtimeKey(keepConversationId ?? activeConversationIdRef.current);
    const candidates = Object.keys(runtimeByConversationRef.current).filter((key) => key !== keepKey && !activeTurnStateRef.current[key]);
    if (candidates.length <= IDLE_RUNTIME_STATE_LIMIT) return;
    candidates.slice(0, candidates.length - IDLE_RUNTIME_STATE_LIMIT).forEach((key) => {
      runtimeByConversationRef.current[key] = initialRuntimeState;
    });
    setRuntimeStates((states) => {
      let changed = false;
      const next = { ...states };
      Object.keys(next).forEach((key) => {
        if (runtimeByConversationRef.current[key] === initialRuntimeState && next[key] !== initialRuntimeState) {
          next[key] = initialRuntimeState;
          changed = true;
        }
      });
      return changed ? next : states;
    });
  }, []);
  const setTurnActive = (conversationId: string, active: boolean) => {
    activeTurnStateRef.current = { ...activeTurnStateRef.current, [conversationId]: active };
    if (!active) delete activeTurnStateRef.current[conversationId];
    setActiveTurnState({ ...activeTurnStateRef.current });
    if (active) {
      const key = runtimeKey(conversationId);
      const current = runtimeByConversationRef.current[key] ?? initialRuntimeState;
      if (current.phase !== "busy") {
        dispatchRuntimeFor(conversationId, {
          type: "status",
          status: current.status === "Ready" ? "Processing" : current.status,
          phase: "busy",
        });
      }
    }
  };
  const isTurnActive = Boolean(activeTurnState[runtimeKey(activeConversationId)]);
  if (!audioPlayerRef.current) {
    audioPlayerRef.current = new StreamingAudioPlayer();
  }

  const storeTurnHandle = (conversationId: string, handle: TurnHandle | null) => {
    if (handle) turnHandlesRef.current[conversationId] = handle;
    else delete turnHandlesRef.current[conversationId];
    if (isMountedRef.current && conversationId === activeConversationIdRef.current) setTurnHandle(handle);
  };

  const storeRecorder = (nextRecorder: AudioRecorderLike | null) => {
    recorderRef.current = nextRecorder;
    if (isMountedRef.current) {
      setRecorder(nextRecorder);
    }
  };

  const cleanupTerminalTurn = (conversationId: string) => {
    setTurnActive(conversationId, false);
    const handle = turnHandlesRef.current[conversationId];
    delete turnHandlesRef.current[conversationId];
    handle?.close?.();
    if (conversationId !== activeConversationIdRef.current) return;
    recorderRef.current?.stop();
    recorderRef.current = null;
	if (isMountedRef.current) {
	  setRecorder(null);
	  setIsRecording(false);
	}
    if (isMountedRef.current) {
      setTurnHandle(null);
    }
  };

  const clearConversationContexts = () => {
    runtimeConversationIdsRef.current = {};
    selectedRuntimeConversationIdRef.current = "";
    runtimeByConversationRef.current = {};
    setRuntimeStates({});
    dispatchRuntime({ type: "restore", state: initialRuntimeState });
  };

  // Drop one conversation's runtime state. Deleting a conversation must not
  // leave its last turn — streamed text, tool outputs, events — resident.
  const forgetConversationRuntime = useCallback((conversationId: string) => {
    const key = runtimeKey(conversationId);
    delete runtimeByConversationRef.current[key];
    delete runtimeConversationIdsRef.current[conversationId];
    if (activeTurnStateRef.current[key]) {
      delete activeTurnStateRef.current[key];
      setActiveTurnState({ ...activeTurnStateRef.current });
    }
    setRuntimeStates((states) => {
      if (!(key in states)) return states;
      const next = { ...states };
      delete next[key];
      return next;
    });
    if (key === runtimeKey(activeConversationIdRef.current)) {
      dispatchRuntime({ type: "restore", state: initialRuntimeState });
    }
  }, []);

  useEffect(() => {
    isMountedRef.current = true;
    return () => {
      isMountedRef.current = false;
      if (pendingStartRef.current) {
        pendingStartRef.current.canceled = true;
      }
      recorderRef.current?.stop();
      recorderRef.current = null;
      Object.values(turnHandlesRef.current).forEach((handle) => handle.close?.());
      turnHandlesRef.current = {};
      audioPlayerRef.current?.dispose();
    };
  }, []);

  const saveAgent = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    return persistAgent("Saving agent", "Agent saved", "Could not save agent");
  };

  const saveDefaultModel = async () => {
    const sessionGeneration = sessionGenerationRef.current;
    setIsSaving(true);
    dispatchActiveRuntime({ type: "status", status: "Saving default model", phase: "busy" });
    try {
      const saved = await client.saveDefaultModel(draft);
      if (isMountedRef.current && sessionGeneration === sessionGenerationRef.current) {
        setAgent(saved);
        agentRef.current = saved;
        setDraft((current) => ({
          ...current,
          defaultProviderId: saved.defaultProviderId ?? current.defaultProviderId,
          defaultModelId: saved.defaultModelId ?? current.defaultModelId,
          reasoningEffort: saved.reasoningEffort ?? current.reasoningEffort,
        }));
        window.localStorage.setItem(AGENT_DRAFT_STORAGE_KEY, JSON.stringify(saved));
        dispatchActiveRuntime({ type: "status", status: "Default model saved", phase: "ready" });
      }
      return true;
    } catch (error) {
      if (isMountedRef.current && sessionGeneration === sessionGenerationRef.current) {
        dispatchActiveRuntime({
          type: "status",
          status: runtimeErrorMessage("Could not save default model", error),
          phase: "error",
          ttsState: "Failed",
        });
      }
      return false;
    } finally {
      if (isMountedRef.current && sessionGeneration === sessionGenerationRef.current) setIsSaving(false);
    }
  };

  const persistAgent = async (
    pendingStatus: string,
    successStatus: string,
    failureStatus: string,
  ) => {
    const sessionGeneration = sessionGenerationRef.current;
    setIsSaving(true);
    dispatchActiveRuntime({ type: "status", status: pendingStatus, phase: "busy" });

    try {
      const saved = agent
        ? await client.updateAgent(agent.id, draft)
        : await client.saveAgent(draft);
      if (isMountedRef.current && sessionGeneration === sessionGenerationRef.current) {
        setAgent(saved);
        agentRef.current = saved;
        window.localStorage.setItem(AGENT_DRAFT_STORAGE_KEY, JSON.stringify(saved));
        dispatchActiveRuntime({ type: "conversation", conversationId: undefined });
        dispatchActiveRuntime({ type: "status", status: successStatus, phase: "ready" });
      }
      return saved;
    } catch (error) {
      if (isMountedRef.current && sessionGeneration === sessionGenerationRef.current) {
        dispatchActiveRuntime({
          type: "status",
          status: runtimeErrorMessage(failureStatus, error),
          phase: "error",
          ttsState: "Failed",
        });
      }
      return null;
    } finally {
      if (isMountedRef.current && sessionGeneration === sessionGenerationRef.current) {
        setIsSaving(false);
      }
    }
  };

  const ensureAgent = () => {
    if (agentRef.current) return Promise.resolve(agentRef.current);
    if (!ensureAgentPromiseRef.current) {
      const generation = sessionGenerationRef.current;
      ensureAgentPromiseRef.current = client.loadAgent().then((saved) => {
        if (!isMountedRef.current || generation !== sessionGenerationRef.current) return null;
        if (agentRef.current) return agentRef.current;
        if (saved) {
          restoreAgent(saved);
          return saved;
        }
        return persistAgent("Preparing agent", "Ready", "Could not prepare agent");
      }).catch((error: unknown) => {
        if (isMountedRef.current && generation === sessionGenerationRef.current) {
          dispatchActiveRuntime({ type: "status", status: runtimeErrorMessage("Could not prepare agent", error), phase: "error" });
        }
        return null;
      })
        .finally(() => { ensureAgentPromiseRef.current = null; });
    }
    return ensureAgentPromiseRef.current;
  };

  const updateMCPServers = async (mcpServers: MCPServerConfig[]) => {
    const previous = draft;
    const next = { ...draft, mcpServers };
    setDraft(next);
    setIsSaving(true);
    dispatchActiveRuntime({ type: "status", status: "Applying MCP configuration", phase: "busy" });
    try {
      const saved = agent
        ? await client.updateAgent(agent.id, next)
        : await client.saveAgent(next);
      if (isMountedRef.current) {
        setAgent(saved);
        agentRef.current = saved;
        setDraft({ ...next, systemPrompt: saved.systemPrompt, systemPromptMode: saved.systemPromptMode });
        window.localStorage.setItem(AGENT_DRAFT_STORAGE_KEY, JSON.stringify(saved));
        dispatchActiveRuntime({ type: "status", status: "MCP configuration applied", phase: "ready" });
      }
    } catch (error) {
      if (isMountedRef.current) {
        setDraft(previous);
        dispatchActiveRuntime({ type: "status", status: runtimeErrorMessage("Could not apply MCP configuration", error), phase: "error" });
      }
      throw error;
    } finally {
      if (isMountedRef.current) setIsSaving(false);
    }
  };

  const restoreAgent = useCallback((saved: AgentConfig | null) => {
    if (!saved) return;
    const restored: DraftAgentConfig = {
      name: saved.name,
      systemPrompt: saved.systemPrompt,
      systemPromptMode: saved.systemPromptMode,
      customInstructions: saved.customInstructions ?? "",
      voice: saved.voice,
      temperature: saved.temperature,
      shellNetwork: saved.shellNetwork ?? "none",
      sshAccess: saved.sshAccess ?? "none",
      fileAccess: saved.fileAccess,
      primaryWorkingDir: saved.primaryWorkingDir ?? "",
      additionalWorkingDirs: saved.additionalWorkingDirs ?? [],
      mcpServers: saved.mcpServers ?? [],
      defaultProviderId: saved.defaultProviderId ?? "",
      defaultModelId: saved.defaultModelId ?? "",
      reasoningEffort: saved.reasoningEffort ?? "",
    };
    setDraft(restored);
    setAgent(saved);
    agentRef.current = saved;
    window.localStorage.setItem(AGENT_DRAFT_STORAGE_KEY, JSON.stringify(saved));
    dispatchActiveRuntime({ type: "status", status: "Agent restored", phase: "ready" });
  }, []);

  const handleRealtimeEvent = (event: RealtimeEvent, conversationId: string) => {
    dispatchRuntimeFor(conversationId, { type: "event", event });

    if (
      conversationId === activeConversationIdRef.current
      && event.type === "TTSChunk"
      && isTTSBoundaryPayload(event.payload)
      && event.data
    ) {
      audioPlayerRef.current?.enqueue(event.payload, event.data);
    }

    if (event.type === "ToolApprovalRequested" && event.payload && typeof event.payload === "object") {
      const payload = event.payload as { id?: string; name?: string; description?: string; arguments?: unknown };
      window.dispatchEvent(new CustomEvent("tools:approval-request", { detail: {
        requestId: payload.id ?? "",
        id: payload.id,
        name: payload.name,
        title: payload.description,
        arguments: payload.arguments,
        options: [{ optionId: "allow_once", kind: "allow_once" }, { optionId: "reject_once", kind: "reject_once" }],
      }}));
    }

    if (event.type === "VoiceInputStopped" || event.type === "VoiceInputFailed") {
      if (voiceInputTimerRef.current !== null) {
        window.clearTimeout(voiceInputTimerRef.current);
        voiceInputTimerRef.current = null;
      }
      recorderRef.current?.stop();
      recorderRef.current = null;
      voiceInputRef.current = null;
      if (conversationId === activeConversationIdRef.current && isMountedRef.current) {
        setRecorder(null);
        setIsRecording(false);
      }
    }

    if (isTerminalEvent(event)) {
      cleanupTerminalTurn(conversationId);
    }
  };

  const startRecording = async (_workspace?: { primaryWorkingDir?: string; additionalWorkingDirs?: string[]; mcpServers?: MCPServerConfig[]; providerId?: string; model?: string; provider?: ModelProviderSelection; shellNetwork?: "none" | "all"; sshAccess?: "none" | "agent" | "host" }, manualPrefix = "") => {
    const conversationId = activeConversationIdRef.current || runtime.conversationId || "draft";
    if (activeTurnStateRef.current[conversationId] || voiceInputRef.current) {
      return;
    }
    const sessionGeneration = sessionGenerationRef.current;

    dispatchRuntimeFor(conversationId, { type: "status", status: "Opening microphone", phase: "busy", ttsState: "Listening" });
    setIsRecording(true);

    let nextRecorder: AudioRecorderLike | null = null;
    let handle: VoiceInputHandle | null = null;
    const startState = { canceled: false };
    pendingStartRef.current = startState;
    const pendingChunks: Parameters<VoiceInputHandle["appendAudioChunk"]>[0][] = [];

    try {
      nextRecorder = recorderFactory();
      const activeRecorder = nextRecorder;
      const recorderStart = await withTimeout(
        () => activeRecorder.start((chunk) => {
          if (handle) {
            handle.appendAudioChunk(chunk);
            return;
          }
          pendingChunks.push(chunk);
        }),
        recorderStartTimeoutMs,
        "Microphone startup timed out",
      );
      if (!isMountedRef.current || startState.canceled) {
        nextRecorder.stop();
        return;
      }
      storeRecorder(nextRecorder);
      const sampleRate = recorderStart.sampleRate ?? nextRecorder.sampleRate;
      dispatchRuntimeFor(conversationId, {
        type: "status",
        status: "Opening realtime channel",
        phase: "busy",
        ttsState: "Listening",
      });

      handle = await client.startVoiceInput(
        {
          conversationId: runtimeConversationIdsRef.current[conversationId] || selectedRuntimeConversationIdRef.current || runtime.conversationId,
          manualPrefix,
          codec: "pcm",
          encoding: "pcm_s16le",
          sampleRate,
          channels: 1,
        },
        (event) => {
          if (
            !isMountedRef.current
            || startState.canceled
            || sessionGeneration !== sessionGenerationRef.current
          ) {
            return;
          }
          handleRealtimeEvent(event, conversationId);
        },
      );
      if (
        !isMountedRef.current
        || startState.canceled
        || sessionGeneration !== sessionGenerationRef.current
      ) {
        void handle.stop("user").catch(() => undefined);
        handle.close?.();
        return;
      }
      voiceInputRef.current = handle;
      voiceInputTimerRef.current = window.setTimeout(() => {
        const current = voiceInputRef.current;
        if (!current) return;
        recorderRef.current?.stop();
        recorderRef.current = null;
        setRecorder(null);
        setIsRecording(false);
        dispatchRuntimeFor(conversationId, { type: "status", status: "Finalizing transcript", phase: "busy", ttsState: "Processing" });
        void current.stop("max_duration").catch(() => undefined);
      }, 30 * 60 * 1000);
      dispatchRuntimeFor(conversationId, { type: "status", status: "Recording", phase: "busy", ttsState: "Listening" });
      pendingChunks.forEach((chunk) => handle?.appendAudioChunk(chunk));
    } catch (error) {
      nextRecorder?.stop();
      if (recorderRef.current === nextRecorder) {
        storeRecorder(null);
      }
      handle?.close?.();
      if (
        !isMountedRef.current
        || startState.canceled
        || sessionGeneration !== sessionGenerationRef.current
      ) {
        return;
      }
      dispatchRuntimeFor(conversationId, {
        type: "status",
        status: startRecordingErrorMessage(error),
        phase: "error",
        ttsState: "Failed",
      });
      setIsRecording(false);
      storeRecorder(null);
    } finally {
      if (pendingStartRef.current === startState) {
        pendingStartRef.current = null;
      }
    }
  };

  const stopRecording = () => {
    const conversationId = activeConversationIdRef.current || runtime.conversationId || "draft";
    const handle = voiceInputRef.current;
    if (!handle || !recorder) {
      if (pendingStartRef.current) {
        pendingStartRef.current.canceled = true;
        recorderRef.current?.stop();
        recorderRef.current = null;
        setRecorder(null);
        setIsRecording(false);
        dispatchRuntimeFor(conversationId, { type: "status", status: "Voice input canceled", phase: "ready", ttsState: "Canceled" });
      }
      return;
    }

    recorder.stop();
    storeRecorder(null);
    dispatchRuntimeFor(conversationId, {
      type: "status", status: "Finalizing transcript",
      phase: "busy",
      ttsState: "Processing",
    });
    if (voiceInputTimerRef.current !== null) {
      window.clearTimeout(voiceInputTimerRef.current);
      voiceInputTimerRef.current = null;
    }
    void handle.stop("user").catch((error: unknown) => {
      dispatchRuntimeFor(conversationId, { type: "status", status: startRecordingErrorMessage(error), phase: "error", ttsState: "Failed" });
      voiceInputRef.current = null;
      setIsRecording(false);
    });
  };

  const cancelTurn = () => {
    cancelTurnFor(activeConversationIdRef.current || runtime.conversationId || "draft");
  };

  const cancelTurnFor = (conversationId: string) => {
    if (voiceInputRef.current && conversationId === activeConversationIdRef.current) {
      void voiceInputRef.current.stop("user").catch(() => undefined);
      voiceInputRef.current = null;
      recorderRef.current?.stop();
      recorderRef.current = null;
      setRecorder(null);
      setIsRecording(false);
      dispatchRuntimeFor(conversationId, { type: "status", status: "Voice input canceled", phase: "ready", ttsState: "Canceled" });
      return;
    }
    if (pendingStartRef.current && conversationId === activeConversationIdRef.current) {
      pendingStartRef.current.canceled = true;
    }
    const handle = turnHandlesRef.current[conversationId];
    if (conversationId === activeConversationIdRef.current) {
      recorderRef.current?.stop();
      storeRecorder(null);
      setIsRecording(false);
    }
    setTurnActive(conversationId, false);
    storeTurnHandle(conversationId, null);
    if (!handle) {
      // The turn was not started by this browser (scheduled task /
      // interface automation). Ask the server to stop the in-flight run for
      // this conversation; without this the local-only dispatch below would
      // hide the UI state while the server keeps streaming events.
      const serverConversationId =
        runtimeConversationIdsRef.current[conversationId]
        || runtimeKey(conversationId) && runtimeByConversationRef.current[runtimeKey(conversationId)]?.conversationId;
      if (serverConversationId) {
        void client.cancelConversationTurn?.(serverConversationId).catch(() => undefined);
      }
    }
    // Preserve the output already received by the browser even when the
    // transport has not delivered the server's cancellation acknowledgement
    // yet. The server will persist the same snapshot before TurnCanceled.
    dispatchRuntimeFor(conversationId, {
      type: "event",
      event: {
        id: `local-canceled-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
        type: "TurnCanceled",
        conversation_id: runtimeByConversationRef.current[runtimeKey(conversationId)]?.conversationId,
        turn_id: runtimeByConversationRef.current[runtimeKey(conversationId)]?.turnId,
        created_at: new Date().toISOString(),
        payload: { reason: "user" },
      },
    });
    dispatchRuntimeFor(conversationId, {
      type: "status",
      status: "Turn canceled",
      phase: "ready",
      ttsState: "Canceled",
    });
    handle?.cancel();
    if (conversationId === activeConversationIdRef.current) audioPlayerRef.current?.reset();
  };

  const resetTurn = (conversationId = activeConversationIdRef.current) => {
    dispatchRuntimeFor(conversationId, {
      type: "reset_turn",
      status: "Ready",
      phase: "ready",
      ttsState: "Idle",
    });
  };

	const sendTextMessage = async (text: string, workspace?: { primaryWorkingDir?: string; additionalWorkingDirs?: string[]; mcpServers?: MCPServerConfig[]; providerId?: string; model?: string; provider?: ModelProviderSelection; toolPermissionMode?: "approval" | "full_access"; shellNetwork?: "none" | "all"; sshAccess?: "none" | "agent" | "host"; referenceContext?: PromptReference[]; images?: import("../client/contracts").ImageInput[] }, conversationId?: string) => {
    const message = text.trim();
    const turnConversationId = conversationId ?? activeConversationIdRef.current ?? runtime.conversationId ?? "draft";
    if (activeTurnStateRef.current[turnConversationId] || (!message && !workspace?.images?.length)) {
      return false;
    }
    const sessionGeneration = sessionGenerationRef.current;

    audioPlayerRef.current?.reset();
    audioPlayerRef.current?.prepare();
    dispatchRuntimeFor(turnConversationId, {
      type: "reset_turn",
      status: agent ? "Sending message" : "Preparing agent",
      phase: "busy",
      ttsState: "Processing",
    });
    setTurnActive(turnConversationId, true);

    const activeAgent = await ensureAgent();
    if (
      !activeAgent
      || !isMountedRef.current
      || sessionGeneration !== sessionGenerationRef.current
    ) {
      if (sessionGeneration === sessionGenerationRef.current) {
        setTurnActive(turnConversationId, false);
      }
      return false;
    }
    dispatchRuntimeFor(turnConversationId, {
      type: "status",
      status: "Sending message",
      phase: "busy",
      ttsState: "Processing",
    });

    let handle: TurnHandle | null = null;
    let terminalReceived = false;

    try {
      handle = await client.startTurn(
        {
          agentId: activeAgent.id,
          conversationId: conversationId ? (runtimeConversationIdsRef.current[conversationId] ?? conversationId) : (selectedRuntimeConversationIdRef.current || runtime.conversationId),
          text: message,
          capabilities: {
            codec: "pcm",
            encoding: "pcm_s16le",
            sample_rate: 16000,
            channels: 1,
            output_mode: "text",
            can_play_audio: false,
            can_show_text: true,
            duplex: false,
          },
          primaryWorkingDir: workspace?.primaryWorkingDir,
          additionalWorkingDirs: workspace?.additionalWorkingDirs,
          mcpServers: activeAgent.mcpServers ?? workspace?.mcpServers,
		  providerId: workspace?.providerId,
		  model: workspace?.model,
          provider: workspace?.provider,
          toolPermissionMode: workspace?.toolPermissionMode,
          shellNetwork: workspace?.shellNetwork,
          sshAccess: workspace?.sshAccess,
          fileAccess: activeAgent.fileAccess,
          referenceContext: workspace?.referenceContext,
          images: workspace?.images,
        },
        (event) => {
          if (isTerminalEvent(event)) {
            terminalReceived = true;
          }
          if (
            !isMountedRef.current
            || sessionGeneration !== sessionGenerationRef.current
          ) {
            return;
          }
          handleRealtimeEvent(event, turnConversationId);
        },
      );
      if (
        !isMountedRef.current
        || sessionGeneration !== sessionGenerationRef.current
      ) {
        handle.close?.();
        return false;
      }
      if (handle.conversationId) {
        runtimeConversationIdsRef.current[turnConversationId] = handle.conversationId;
        if (turnConversationId === activeConversationIdRef.current) selectedRuntimeConversationIdRef.current = handle.conversationId;
      }
      if (terminalReceived) {
        handle.close?.();
        return true;
      }
      storeTurnHandle(turnConversationId, handle);
      dispatchRuntimeFor(turnConversationId, {
        type: "status",
        status: "Processing text",
        phase: "busy",
        ttsState: "Processing",
      });
      if (handle.conversationId) {
        if (turnConversationId === activeConversationIdRef.current) selectedRuntimeConversationIdRef.current = handle.conversationId;
        dispatchRuntimeFor(turnConversationId, {
          type: "conversation",
          conversationId: handle.conversationId,
        });
      }
      return true;
    } catch (error) {
      handle?.close?.();
      if (
        !isMountedRef.current
        || sessionGeneration !== sessionGenerationRef.current
      ) {
        return false;
      }
      dispatchRuntimeFor(turnConversationId, {
        type: "status",
        status: textMessageErrorMessage(error),
        phase: "error",
        ttsState: "Failed",
      });
      setTurnActive(turnConversationId, false);
      storeTurnHandle(turnConversationId, null);
      return false;
    }
  };

  const switchConversation = (conversationId?: string, stateKey = activeConversationIdRef.current) => {
    if (voiceInputRef.current) {
      void voiceInputRef.current.stop("user").catch(() => undefined);
      voiceInputRef.current = null;
      recorderRef.current?.stop();
      recorderRef.current = null;
      setIsRecording(false);
      setRecorder(null);
    }
    const nextStateKey = runtimeKey(stateKey);
    activeConversationIdRef.current = stateKey;
    selectedRuntimeConversationIdRef.current = conversationId ?? "";
    if (conversationId) {
      runtimeConversationIdsRef.current[nextStateKey] = conversationId;
    } else if (nextStateKey === "draft") {
      delete runtimeConversationIdsRef.current[nextStateKey];
    }
    const restored = runtimeByConversationRef.current[nextStateKey] ?? initialRuntimeState;
    const state = normalizeRuntimeState(restored, stateKey);
    runtimeByConversationRef.current[nextStateKey] = state;
    dispatchRuntime({
      type: "restore",
      state,
    });
    setTurnHandle(turnHandlesRef.current[stateKey] ?? null);
    audioPlayerRef.current?.reset();
    return true;
  };

  const resetSession = () => {
    sessionGenerationRef.current += 1;
    if (pendingStartRef.current) {
      pendingStartRef.current.canceled = true;
    }
    recorderRef.current?.stop();
    recorderRef.current = null;
    if (voiceInputTimerRef.current !== null) {
      window.clearTimeout(voiceInputTimerRef.current);
      voiceInputTimerRef.current = null;
    }
    voiceInputRef.current?.close?.();
    voiceInputRef.current = null;
    Object.values(turnHandlesRef.current).forEach((handle) => handle.cancel?.());
    turnHandlesRef.current = {};
    clearConversationContexts();
    audioPlayerRef.current?.reset();
    setDraft(defaultDraft);
    setAgent(null);
    agentRef.current = null;
    ensureAgentPromiseRef.current = null;
    setIsSaving(false);
    setIsRecording(false);
    setActiveTurnState({ ...activeTurnStateRef.current });
    setTurnHandle(null);
    setRecorder(null);
    setRuntimeStates({});
  };

  return {
    draft,
    agent,
    runtime,
    runtimeStates,
    isSaving,
    isRecording,
    isTurnActive,
    activeTurnState,
    hasTurnHandle: turnHandle !== null,
    saveAgent,
    saveDefaultModel,
    startRecording,
    stopRecording,
    cancelTurn,
    cancelTurnFor,
    isTurnActiveFor: (conversationId: string) => Boolean(activeTurnState[conversationId]),
    resetTurn,
    sendTextMessage,
    getTurnIdFor: (id: string) => runtimeByConversationRef.current[runtimeKey(id)]?.turnId ?? turnHandlesRef.current[id]?.turnId,
    reportError: (message: string, id = activeConversationIdRef.current) => dispatchRuntimeFor(id, { type: "status", status: message, phase: "error" }),
    ensureAgent,
    switchConversation,
    clearConversationContexts,
    forgetConversationRuntime,
    resetSession,
    setDraft,
    updateMCPServers,
    restoreAgent,
  };
}

function readStoredDraft(): DraftAgentConfig {
  if (typeof window === "undefined") return defaultDraft;
  try {
    const saved = JSON.parse(window.localStorage.getItem(AGENT_DRAFT_STORAGE_KEY) ?? "null") as Partial<DraftAgentConfig> | null;
    if (!saved) return defaultDraft;
    return {
      ...defaultDraft,
      ...saved,
      mcpServers: saved.mcpServers ?? [],
      additionalWorkingDirs: saved.additionalWorkingDirs ?? [],
    };
  } catch {
    return defaultDraft;
  }
}

function startRecordingErrorMessage(error: unknown) {
  if (error instanceof DOMException) {
    if (error.name === "NotAllowedError" || error.name === "SecurityError") {
      return "Microphone permission denied";
    }
    if (error.name === "NotFoundError" || error.name === "DevicesNotFoundError") {
      return "No microphone found";
    }
  }

  if (error instanceof Error && error.message) {
    return error.message;
  }

  return "Could not start recording";
}

function textMessageErrorMessage(error: unknown) {
  if (error instanceof Error && error.message) {
    return error.message;
  }

  return "Could not send message";
}

function runtimeErrorMessage(fallback: string, error: unknown) {
  if (error instanceof Error && error.message.trim()) {
    return `${fallback}: ${error.message.trim()}`;
  }

  return fallback;
}

function withTimeout<T>(
  start: () => Promise<T>,
  timeoutMs: number,
  message: string,
): Promise<T> {
  return new Promise((resolve, reject) => {
    let settled = false;
    const timeout = window.setTimeout(() => {
      settled = true;
      reject(new Error(message));
    }, timeoutMs);

    start().then(
      (value) => {
        if (settled) {
          return;
        }
        settled = true;
        window.clearTimeout(timeout);
        resolve(value);
      },
      (error: unknown) => {
        if (settled) {
          return;
        }
        settled = true;
        window.clearTimeout(timeout);
        reject(error);
      },
    );
  });
}

function isTerminalEvent(event: RealtimeEvent) {
  return (
    event.type === "TurnCompleted" ||
    event.type === "TurnCanceled" ||
    event.type === "TurnFailed"
  );
}

function isTTSBoundaryPayload(payload: unknown): payload is import("../client/contracts").TTSBoundary {
  return Boolean(
    payload
      && typeof payload === "object"
      && "codec" in payload
      && payload.codec === "pcm"
      && "sequence" in payload
      && typeof (payload as { sequence: unknown }).sequence === "number",
  );
}
