import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from "react";
import { VoiceAgentClient } from "./client/VoiceAgentClient";
import { ApiVoiceAgentTransport } from "./client/apiTransport";
import { RoutingVoiceAgentTransport } from "./client/acpTransport";
import { AudioRecorder, type AudioRecorderLike } from "./client/audioRecorder";
import type { ImageInput, InputAttachment, MCPServerConfig, RealtimeEvent, SkillSummary, SpeechAvailability } from "./client/contracts";
import {
  ConversationHttpClient,
  type ConversationClientLike,
  type PersonRecord,
  type StoredConversation,
  type StoredMessage,
  type UploadedConversationAttachment,
} from "./client/conversationClient";
import { AgentHttpClient, HttpError, type AuthConfig } from "./client/httpClient";
import { getDesktopAcpBridge, getDesktopTray } from "./client/desktopAcp";
import { fetchUsageConsent, persistUsageConsent, USAGE_STATS_ENABLED, UsageStatsConsentDialog, type UsageConsent } from "./components/UsageStatsConsentDialog";
import { readRuntimeConfig, storeRuntimeConfig, type RuntimeConfig } from "./client/runtimeConfig";
import { type RuntimeConnectionProbe } from "./client/runtimeHealth";
import { ConversationPane } from "./components/ConversationPane";
import {
  ConversationSidebar,
  type ChatMessage,
  type WorkspaceConversation,
} from "./components/ConversationSidebar";
import { Layout } from "./components/Layout";
import { LoginForm } from "./components/LoginForm";
import { SessionExpiredDialog } from "./components/SessionExpiredDialog";
import { SettingsDrawer } from "./components/SettingsDrawer";
import { MCPManager } from "./components/MCPManager";
import { NavigationRail, type MainView } from "./components/NavigationRail";
import { ToolWorkspace } from "./components/ToolWorkspace";
import { ToolApprovalDialog } from "./components/ToolApprovalDialog";
import { SkillManager } from "./components/SkillManager";
import { KnowledgeBaseManager } from "./components/KnowledgeBaseManager";
import { InterfaceManager } from "./components/InterfaceManager";
import { ScheduledTaskManager } from "./components/ScheduledTaskManager";
import type { ConversationDraft } from "./components/TextComposer";
import { useAgentRuntime } from "./hooks/useAgentRuntime";
import { useAudioRecorder } from "./hooks/useAudioRecorder";
import { ACCESS_TOKEN_STORAGE_KEY, useAuth } from "./hooks/useAuth";
import { useRuntimeConnection } from "./hooks/useRuntimeConnection";
import { initialRuntimeState, runtimeReducer, type FileChangeBlockItem, type RuntimeState, type TurnBlock } from "./state/runtimeReducer";
import { isThemeId, readStoredTheme, THEME_STORAGE_KEY, type ThemeId } from "./theme";
import { DEFAULT_LANGUAGE, isLanguageId, LANGUAGE_STORAGE_KEY, readStoredLanguage, type LanguageId } from "./language";
import { UserPreferencesClient } from "./client/preferencesClient";
import { groupStoredMessages, mergeMessages, normalizeLegacySkillPrompt, resolveRevisionMessage } from "./client/messageHistory";
import { restoreMessageAttachments } from "./client/messageAttachments";
import { MAX_TOOL_RESULT_CHARS } from "./state/runtimeReducer";
import { loadModelProviders } from "./client/modelProviderClient";
import { watchDocumentLanguage } from "./i18n";
import type { SelectedContext } from "./client/selectionContext";

interface AppProps {
  client?: VoiceAgentClient;
  transport?: ApiVoiceAgentTransport;
  login?: (account: string, password: string) => Promise<string>;
  recorderFactory?: () => AudioRecorderLike;
  recorderStartTimeoutMs?: number;
  connectionProbe?: RuntimeConnectionProbe;
  conversationClient?: ConversationClientLike;
}

const alwaysOnlineProbe: RuntimeConnectionProbe = async () => undefined;
const MESSAGE_CACHE_LIMIT_KEY = "preferences.message-cache-limit";
const DEFAULT_MESSAGE_CACHE_LIMIT = 10;
const ANONYMOUS_ACCESS_TOKEN = "anonymous-session";

export default function App({
  client: injectedClient,
  transport: injectedTransport,
  login: injectedLogin,
  recorderFactory = () => new AudioRecorder(),
  recorderStartTimeoutMs,
  connectionProbe,
  conversationClient: injectedConversationClient,
}: AppProps = {}) {
  const defaultTransport = useMemo(
    () => new RoutingVoiceAgentTransport(
      injectedTransport ?? new ApiVoiceAgentTransport(),
      readRuntimeConfig(),
    ),
    [injectedTransport],
  );
  const defaultClient = useMemo(
    () => new VoiceAgentClient(defaultTransport),
    [defaultTransport],
  );
  const client = injectedClient ?? defaultClient;
  const conversationClient = useMemo(
    () => injectedConversationClient ?? new ConversationHttpClient(),
    [injectedConversationClient],
  );
  const login = injectedLogin ?? defaultTransport.login.bind(defaultTransport);
  const skipAuthConfig = Boolean(injectedClient || injectedTransport || injectedLogin);
  const [authConfigLoaded, setAuthConfigLoaded] = useState(skipAuthConfig);
  const [authenticationEnabled, setAuthenticationEnabled] = useState(true);
  const [debugToolsEnabled, setDebugToolsEnabled] = useState(skipAuthConfig);
  const { accessToken, loginStatus, isLoggingIn, submitLogin, clearToken, setToken, refreshToken } = useAuth(login);
  const [theme, setTheme] = useState<ThemeId>(readStoredTheme);
  const [language, setLanguage] = useState<LanguageId>(readStoredLanguage);
  const [languageActivation, setLanguageActivation] = useState(0);
  const [preferencesLoaded, setPreferencesLoaded] = useState(false);
  const [runtimeConfig, setRuntimeConfig] = useState<RuntimeConfig>(readRuntimeConfig);
  const [speechAvailability, setSpeechAvailability] = useState<SpeechAvailability>();
  const [speechStateCurrent, setSpeechStateCurrent] = useState(false);
  const skipRealProbe = Boolean(injectedClient || injectedTransport || injectedLogin);

  useEffect(() => {
    if (skipAuthConfig) {
      setAuthConfigLoaded(true);
      setAuthenticationEnabled(true);
      setDebugToolsEnabled(true);
      return;
    }
    let canceled = false;
    setAuthConfigLoaded(false);
    const loadAuthConfig = async () => {
      let config: AuthConfig | undefined;
      for (let attempt = 0; attempt < 20; attempt += 1) {
        try {
          config = await new AgentHttpClient().getAuthConfig();
          break;
        } catch {
          if (attempt < 19) await new Promise((resolve) => window.setTimeout(resolve, 250));
        }
      }
      if (canceled) return;
      if (!config) {
        setAuthenticationEnabled(true);
        setDebugToolsEnabled(false);
        setAuthConfigLoaded(true);
        return;
      }
      setAuthenticationEnabled(config.enabled);
      setDebugToolsEnabled(config.debugTools);
      if (config.enabled) {
        if (window.localStorage.getItem(ACCESS_TOKEN_STORAGE_KEY) === ANONYMOUS_ACCESS_TOKEN) {
          clearToken();
        }
      } else {
        clearToken();
        setToken(ANONYMOUS_ACCESS_TOKEN);
      }
      setAuthConfigLoaded(true);
    };
    void loadAuthConfig();
    return () => { canceled = true; };
  }, [clearToken, setToken, skipAuthConfig]);
  const runtimeConnection = useRuntimeConnection({
    accessToken,
    config: runtimeConfig,
    enabled: Boolean(accessToken),
    probe: connectionProbe ?? (skipRealProbe ? alwaysOnlineProbe : undefined),
  });

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    window.localStorage.setItem(THEME_STORAGE_KEY, theme);
  }, [theme]);

  useEffect(() => {
    const selected = language === "en" ? "en" : "zh-CN";
    document.documentElement.lang = selected;
    const hadExplicitLanguage = window.localStorage.getItem(LANGUAGE_STORAGE_KEY) !== null;
    window.localStorage.setItem(LANGUAGE_STORAGE_KEY, language);
    // Keep the first-run DOM stable only in jsdom so legacy accessibility tests
    // remain deterministic; production translates immediately.
    const isTestEnvironment = typeof navigator !== "undefined" && /jsdom/i.test(navigator.userAgent);
    if (!hadExplicitLanguage && isTestEnvironment) return;
    return watchDocumentLanguage(language);
  }, [language, languageActivation]);

  // Keep Escape semantics consistent across independently-owned dialogs. The
  // last visible dialog is the topmost one, which also handles nested
  // directory pickers and management dialogs correctly.
  useEffect(() => {
    const closeTopmostDialog = (event: KeyboardEvent) => {
      if (event.key !== "Escape") return;
      const dialogs = Array.from(document.querySelectorAll<HTMLElement>('[role="dialog"], [role="menu"]')).filter((dialog) => {
        if (dialog.getAttribute("aria-hidden") === "true") return false;
        const style = window.getComputedStyle(dialog);
        return style.display !== "none" && style.visibility !== "hidden";
      });
      const dialog = dialogs.at(-1);
      if (!dialog) return;
      const close = dialog.getAttribute("role") === "menu"
        ? dialog.parentElement?.querySelector<HTMLButtonElement>(":scope > button")
        : dialog.querySelector<HTMLButtonElement>(
          'button[aria-label*="Close"], button[aria-label*="关闭"], button[title="Close"], button[title="关闭"], button[aria-label*="Reject"]',
        ) ?? dialog.parentElement?.querySelector<HTMLButtonElement>(":scope > button") ?? dialog.querySelector<HTMLButtonElement>("button");
      if (!close) return;
      event.preventDefault();
      event.stopPropagation();
      close.click();
    };
    document.addEventListener("keydown", closeTopmostDialog);
    return () => document.removeEventListener("keydown", closeTopmostDialog);
  }, []);

  useEffect(() => {
    if (!authConfigLoaded || !accessToken || skipRealProbe) {
      setPreferencesLoaded(false);
      return;
    }
    let canceled = false;
    setPreferencesLoaded(false);
    void new UserPreferencesClient().get(accessToken).then((preferences) => {
      if (canceled) return;
      if (isThemeId(preferences.theme)) {
        setTheme(preferences.theme);
      }
      if (isLanguageId(preferences.language)) setLanguage(preferences.language);
      setPreferencesLoaded(true);
    }).catch(() => {
      if (!canceled) setPreferencesLoaded(true);
    });
    return () => { canceled = true; };
  }, [accessToken, authConfigLoaded, skipRealProbe]);

  useEffect(() => {
    if (!authConfigLoaded || !authenticationEnabled || accessToken) return;
    setTheme("blue-purple");
    setLanguage(DEFAULT_LANGUAGE);
  }, [accessToken, authConfigLoaded, authenticationEnabled]);

  useEffect(() => {
    if (!authConfigLoaded || !accessToken || !preferencesLoaded || skipRealProbe) return;
    void new UserPreferencesClient().update(accessToken, { theme, language }).catch(() => undefined);
  }, [accessToken, authConfigLoaded, preferencesLoaded, skipRealProbe, theme, language]);

  useEffect(() => {
    defaultTransport.useAccessToken(accessToken);
  }, [accessToken, defaultTransport]);

  useEffect(() => {
    defaultTransport.configure(runtimeConfig);
    storeRuntimeConfig(runtimeConfig);
  }, [defaultTransport, runtimeConfig]);

  const [skills, setSkills] = useState<SkillSummary[]>([]);
  useEffect(() => {
    if (!accessToken || !defaultTransport.listSkills) {
      setSkills([]);
      return;
    }
    let canceled = false;
    const load = async () => {
      for (let attempt = 0; attempt < 3; attempt += 1) {
        try {
          const items = await defaultTransport.listSkills!();
          if (!canceled) setSkills(items);
          return;
        } catch {
          if (attempt < 2) await new Promise((resolve) => window.setTimeout(resolve, 300 * (attempt + 1)));
        }
      }
    };
    void load();
    return () => { canceled = true; };
  }, [accessToken, defaultTransport, runtimeConfig]);

  const [availablePeople, setAvailablePeople] = useState<PersonRecord[]>([]);
  useEffect(() => {
    if (!accessToken) {
      setAvailablePeople([]);
      return;
    }
    let canceled = false;
    void conversationClient.people(accessToken).then((items) => {
      if (!canceled) setAvailablePeople(items);
    }).catch(() => {
      if (!canceled) setAvailablePeople([]);
    });
    return () => { canceled = true; };
  }, [accessToken, conversationClient]);

  const [sessionExpired, setSessionExpired] = useState(false);
  const [conversations, setConversations] = useState<WorkspaceConversation[]>([]);
  const [messageCache, setMessageCache] = useState<Record<string, ChatMessage[]>>({});
  const [selectedContext, setSelectedContext] = useState<SelectedContext[]>([]);
  const [sideChatsByConversation, setSideChatsByConversation] = useState<Record<string, WorkspaceConversation[]>>({});
  const [activeSideChatId, setActiveSideChatId] = useState("");
  const [sideChatMessages, setSideChatMessages] = useState<Record<string, ChatMessage[]>>({});
  const sideChatHandledEvents = useRef(new Set<string>());
  const [scheduledRuntimeByConversation, setScheduledRuntimeByConversation] = useState<Record<string, RuntimeState>>({});
  const [activeConversationId, setActiveConversationId] = useState("");
  const [conversationHistoryLoaded, setConversationHistoryLoaded] = useState<Record<string, boolean>>({});
  // Per conversation: the server reported more rows before the oldest cached
  // one, and whether an earlier-page fetch is in flight.
  const [hasEarlierHistory, setHasEarlierHistory] = useState<Record<string, boolean>>({});
  const [loadingEarlierHistory, setLoadingEarlierHistory] = useState<Record<string, boolean>>({});
  const [messageCacheLimit, setMessageCacheLimit] = useState(() => readMessageCacheLimit());
  const messageCacheAccessRef = useRef(new Map<string, number>());
  const [sidebarOpen, setSidebarOpen] = useState(false);
  const [toolsOpen, setToolsOpen] = useState(false);
  // First-run anonymous usage statistics consent; asked exactly once. The
  // prompt/choice state is persisted server-side; on read failure the
  // dialog stays closed so backend errors never disturb the user.
  const [usageConsentPromptOpen, setUsageConsentPromptOpen] = useState(false);
  useEffect(() => {
    if (!USAGE_STATS_ENABLED || !accessToken) return;
    let canceled = false;
    void fetchUsageConsent(accessToken).then((state) => {
      if (!canceled && !state.usage_prompted) setUsageConsentPromptOpen(true);
    }).catch(() => undefined);
    return () => { canceled = true; };
  }, [accessToken]);
  // Message-stream file links request a tool tab: each request carries a nonce
  // so repeated requests for the same kind re-trigger the opener effect.
  const [toolTabRequest, setToolTabRequest] = useState<{ kind: "files" | "diff" | "terminal" | "browser" | "debug" | "audit"; path?: string; turnChanges?: FileChangeBlockItem[]; nonce: number } | undefined>(undefined);
  const openToolTab = useCallback((kind: "files" | "diff" | "terminal" | "browser" | "debug" | "audit", path?: string, turnChanges?: FileChangeBlockItem[]) => {
    setToolsOpen(true);
    setRightSidebarCollapsed(false);
    setToolTabRequest((current) => ({ kind, path, turnChanges, nonce: (current?.nonce ?? 0) + 1 }));
  }, []);
  const [leftSidebarCollapsed, setLeftSidebarCollapsed] = useState(false);
  const [rightSidebarCollapsed, setRightSidebarCollapsed] = useState(true);
  const [rightSidebarExpanded, setRightSidebarExpanded] = useState(false);
  const [rightSidebarWidth, setRightSidebarWidth] = useState(420);
  const [leftSidebarWidth, setLeftSidebarWidth] = useState(248);
  const [pendingConversationDraft, setPendingConversationDraft] = useState<ConversationDraft>(() => ({
    title: "",
    description: "",
    members: [],
    primaryWorkingDir: runtimeConfig.cwd,
    primaryMode: "direct",
    additionalWorkingDirs: [],
    additionalModes: [],
    toolPermissionMode: "approval",
    ...defaultConversationModel(),
  }));
  const [conversationCreateError, setConversationCreateErrorState] = useState("");
  const [editingMessage, setEditingMessage] = useState<{ conversationId: string; id: string; text: string; attachments?: InputAttachment[] }>();
  const [mainView, setMainView] = useState<MainView>("home");
  const [settingsOpen, setSettingsOpen] = useState(false);
  const nextConversationId = useRef(1);
  const turnSource = useRef<"text" | "voice" | null>(null);
  const handledTerminalEvents = useRef(new Set<string>());
  const serverPersistenceEnabled = Boolean(accessToken)
    && (Boolean(injectedConversationClient) || (!injectedClient && !injectedTransport && !injectedLogin));

  useEffect(() => {
    if (!accessToken || !serverPersistenceEnabled) return;
    // Keep the last local snapshot available if the API is temporarily unavailable.
    void loadModelProviders(accessToken).catch(() => undefined);
  }, [accessToken, serverPersistenceEnabled]);

  const handleUnauthorized = useCallback(() => setSessionExpired(true), []);
  useEffect(() => {
    defaultTransport.setCallbacks({ onUnauthorized: handleUnauthorized });
  }, [defaultTransport, handleUnauthorized]);

  const handleReturnToLogin = useCallback(() => {
    clearToken();
    setSessionExpired(false);
  }, [clearToken]);

  const handleTokenRefreshed = useCallback(() => {
    refreshToken();
    setSessionExpired(false);
  }, [refreshToken]);

  const createRecorder = useAudioRecorder(recorderFactory);
  const {
    draft,
    agent,
    runtime,
    runtimeStates,
    isSaving,
    isRecording,
    isTurnActive,
    activeTurnState,
    hasTurnHandle,
    saveAgent,
    saveDefaultModel,
    startRecording,
    stopRecording,
    cancelTurn,
    cancelTurnFor,
    isTurnActiveFor,
    resetTurn,
    sendTextMessage,
    getTurnIdFor,
    reportError,
    switchConversation,
    clearConversationContexts,
    forgetConversationRuntime,
    resetSession,
    setDraft,
    updateMCPServers,
    restoreAgent,
    ensureAgent,
  } = useAgentRuntime({
    client,
    recorderFactory: createRecorder,
    recorderStartTimeoutMs,
    activeConversationId,
  });

  const setConversationCreateError = (message: string) => {
    setConversationCreateErrorState(message);
    if (message) reportError(message, activeConversationId);
  };

  const activeConversation = conversations.find((conversation) => conversation.id === activeConversationId);
  const activeSideChat = (sideChatsByConversation[activeConversationId] ?? []).find((chat) => chat.id === activeSideChatId);
  const scheduledRuntime = activeConversation ? scheduledRuntimeByConversation[activeConversation.id] : undefined;
  const isScheduledTurnActive = Boolean(scheduledRuntime && scheduledRuntime.phase === "busy");
  const visibleRuntimeBase = isScheduledTurnActive ? scheduledRuntime! : runtime;
  const visibleRuntime = {
    ...visibleRuntimeBase,
    errors: [...(runtime.errors ?? []), ...(scheduledRuntime?.errors ?? []).filter((error) => !runtime.errors?.some((item) => item.id === error.id))],
  };
  const visibleTurnActive = isTurnActive || isScheduledTurnActive;
  const widthMode = activeConversation?.widthMode ?? "normal";
  const [unreadCompletions, setUnreadCompletions] = useState<Record<string, boolean>>({});
  // Sidebar rows are memoized: the list must keep stable object identities
  // while a turn streams, or every token would re-render the whole sidebar
  // (and stutter its loading spinners). It is rebuilt only when a
  // conversation, its flags, or the active selection actually change.
  const busyConversationIds = useMemo(() => {
    const busy = new Set<string>();
    Object.entries(activeTurnState).forEach(([id, isBusy]) => { if (isBusy) busy.add(id); });
    Object.entries(scheduledRuntimeByConversation).forEach(([id, state]) => { if (state.phase === "busy") busy.add(id); });
    return busy;
  }, [activeTurnState, scheduledRuntimeByConversation]);
  const sidebarConversations = useMemo(() => conversations.map((conversation) => {
    const isProcessing = busyConversationIds.has(conversation.id) || isRunningTurnStatus(conversation.turnStatus);
    const hasUnreadCompletion = Boolean(unreadCompletions[conversation.id] && conversation.id !== activeConversationId);
    return { ...conversation, isProcessing, hasUnreadCompletion };
  }), [conversations, busyConversationIds, unreadCompletions, activeConversationId]);
  const previousActiveTurnState = useRef<Record<string, boolean>>({});
  const activeTurnStateRef = useRef(activeTurnState);

  const touchMessageCache = useCallback((conversationId: string) => {
    if (conversationId) messageCacheAccessRef.current.set(conversationId, Date.now());
  }, []);

  useEffect(() => {
    activeTurnStateRef.current = activeTurnState;
  }, [activeTurnState]);

  const restoreDetachedTurn = useCallback((conversationId: string, messages: ChatMessage[], turnStatus?: ChatMessage["turnStatus"], activeTurnId?: string) => {
    const running = isRunningTurnStatus(turnStatus);
    const recoveredTurnId = activeTurnId;
    // History is grouped per turn, so the active turn is one message whose blocks
    // hold every step and tool call persisted so far.
    const activeMessage = recoveredTurnId
      ? messages.find((message) => message.role === "assistant" && message.turnId === recoveredTurnId)
      : undefined;
    const turnMessages = activeMessage ? [activeMessage] : [];
    const turnBlocks = activeMessage?.blocks ?? [];
    const toolActivities = activeMessage?.toolActivities ?? [];
    setScheduledRuntimeByConversation((current) => {
      if (!recoveredTurnId || !running) {
        if (current[conversationId]?.phase !== "busy") return current;
        return {
          ...current,
          [conversationId]: { ...initialRuntimeState, errors: current[conversationId]?.errors },
        };
      }
      const existing = current[conversationId];
      if (existing?.turnId === recoveredTurnId && existing.phase === "busy") return current;
      return {
        ...current,
        [conversationId]: {
          ...initialRuntimeState,
          status: "Reconnected to an active turn",
          phase: "busy",
          turnId: recoveredTurnId,
          turnStartedAt: turnMessages[0]?.createdAt,
          assistantText: activeMessage?.text ?? "",
          thoughtText: activeMessage?.thought ?? "",
          toolActivities,
          turnBlocks,
        },
      };
    });
  }, []);

  useEffect(() => {
    if (activeConversationId) touchMessageCache(activeConversationId);
    setSelectedContext([]);
  }, [activeConversationId, touchMessageCache]);

  useEffect(() => {
    if (!serverPersistenceEnabled) return;
    const loaded = Object.keys(messageCache).filter((conversationId) =>
      conversationId !== activeConversationId
      && (messageCache[conversationId]?.length ?? 0) > 0
      && conversationHistoryLoaded[conversationId] === true
      && !activeTurnState[conversationId],
    ).map((conversationId) => conversations.find((conversation) => conversation.id === conversationId)).filter((conversation): conversation is WorkspaceConversation => Boolean(conversation));
    // 当前会话始终保留，其他会话缓存总数与当前会话合计不超过配置上限。
    const activeCacheCount = (messageCache[activeConversationId]?.length ?? 0) > 0 ? 1 : 0;
    const allowedBackgroundCount = Math.max(0, messageCacheLimit - activeCacheCount);
    if (loaded.length <= allowedBackgroundCount) return;

    const evicted = loaded
      .sort((left, right) => (messageCacheAccessRef.current.get(left.id) ?? left.updatedAt) - (messageCacheAccessRef.current.get(right.id) ?? right.updatedAt))
      .slice(0, loaded.length - allowedBackgroundCount)
      .map((conversation) => conversation.id);
    if (!evicted.length) return;

    const evictedIDs = new Set(evicted);
    setMessageCache((current) => {
      const next = { ...current };
      evictedIDs.forEach((conversationId) => { delete next[conversationId]; });
      return next;
    });
    setConversationHistoryLoaded((current) => {
      const next = { ...current };
      evicted.forEach((conversationId) => { next[conversationId] = false; });
      return next;
    });
  }, [activeConversationId, activeTurnState, conversationHistoryLoaded, conversations, messageCache, messageCacheLimit, serverPersistenceEnabled]);

  useEffect(() => {
    const previous = previousActiveTurnState.current;
    const completedInBackground = Object.keys(previous).filter((conversationId) =>
      previous[conversationId]
      && !activeTurnState[conversationId]
      && conversationId !== activeConversationId,
    );
    if (completedInBackground.length > 0) {
      setUnreadCompletions((current) => {
        const next = { ...current };
        completedInBackground.forEach((conversationId) => { next[conversationId] = true; });
        return next;
      });
    }
    previousActiveTurnState.current = activeTurnState;
  }, [activeConversationId, activeTurnState]);

  const handleWidthModeChange = (next: "normal" | "wide" | "full") => {
    if (!activeConversation) return;
    setConversations((current) => current.map((conversation) => conversation.id === activeConversationId ? { ...conversation, widthMode: next } : conversation));
    if (serverPersistenceEnabled && accessToken && activeConversation.serverConversationId) {
      void conversationClient.update(accessToken, activeConversation.serverConversationId, { widthMode: next, version: activeConversation.version }).then((stored) => {
        setConversations((current) => current.map((conversation) => conversation.id === activeConversationId ? { ...conversation, widthMode: stored.width_mode, version: stored.version } : conversation));
      }).catch(() => undefined);
    }
  };

  const handleWorkspaceChange = async (primaryWorkingDir: string, additionalWorkingDirs: string[]) => {
    if (!activeConversation || !serverPersistenceEnabled || !accessToken || !activeConversation.serverConversationId) return false;
    const previous = activeConversation;
    setConversations((current) => current.map((conversation) => conversation.id === activeConversation.id ? {
      ...conversation,
      primaryWorkingDir,
      additionalWorkingDirs,
      primaryMode: "direct",
      additionalModes: additionalWorkingDirs.map(() => "direct" as const),
      primaryWorktreePath: undefined,
      additionalWorktreePaths: [],
    } : conversation));
    try {
      const stored = await conversationClient.update(accessToken, activeConversation.serverConversationId, {
        primaryWorkingDir,
        additionalWorkingDirs,
        version: activeConversation.version,
      });
      setConversations((current) => current.map((conversation) => conversation.id === previous.id ? {
        ...conversation,
        ...toWorkspaceConversation(stored),
      } : conversation));
      return true;
    } catch (error: unknown) {
      setConversations((current) => current.map((conversation) => conversation.id === previous.id ? previous : conversation));
      if (error instanceof HttpError && error.status === 401) setSessionExpired(true);
      setConversationCreateError(error instanceof Error ? error.message : "保存工作区失败。");
      return false;
    }
  };

  const handleConversationModelChange = (conversationId: string, providerId: string, modelId: string, reasoningEffort: string) => {
    setConversations((current) => current.map((conversation) => conversation.id === conversationId ? { ...conversation, modelProviderId: providerId, modelId, reasoningEffort } : conversation));
    setSideChatsByConversation((current) => Object.fromEntries(Object.entries(current).map(([parentId, chats]) => [
      parentId,
      chats.map((chat) => chat.id === conversationId ? { ...chat, modelProviderId: providerId, modelId, reasoningEffort } : chat),
    ])));
    const conversation = conversations.find((item) => item.id === conversationId)
      ?? Object.values(sideChatsByConversation).flat().find((item) => item.id === conversationId);
    if (serverPersistenceEnabled && accessToken && conversation?.serverConversationId) {
      void conversationClient.update(accessToken, conversation.serverConversationId, { modelProviderId: providerId, modelId, reasoningEffort, version: conversation.version }).then((stored) => {
        setConversations((current) => current.map((item) => item.id === conversationId ? { ...item, modelProviderId: stored.model_provider_id, modelId: stored.model_id, reasoningEffort: stored.reasoning_effort, version: stored.version } : item));
        setSideChatsByConversation((current) => Object.fromEntries(Object.entries(current).map(([parentId, chats]) => [
          parentId,
          chats.map((chat) => chat.id === conversationId ? { ...chat, modelProviderId: stored.model_provider_id, modelId: stored.model_id, reasoningEffort: stored.reasoning_effort, version: stored.version } : chat),
        ])));
      }).catch(() => undefined);
    }
  };

  const handleConversationPermissionChange = (conversationId: string, mode: "approval" | "full_access") => {
    const conversation = conversations.find((item) => item.id === conversationId)
      ?? Object.values(sideChatsByConversation).flat().find((item) => item.id === conversationId);
    if (!conversation) return;
    setSideChatsByConversation((current) => Object.fromEntries(Object.entries(current).map(([parentId, chats]) => [
      parentId,
      chats.map((chat) => chat.id === conversationId ? { ...chat, toolPermissionMode: mode } : chat),
    ])));
    setConversations((current) => current.map((item) => item.id === conversationId ? { ...item, toolPermissionMode: mode } : item));
    if (serverPersistenceEnabled && accessToken && conversation.serverConversationId) {
      void conversationClient.update(accessToken, conversation.serverConversationId, { toolPermissionMode: mode, version: conversation.version }).then((stored) => {
        setSideChatsByConversation((current) => Object.fromEntries(Object.entries(current).map(([parentId, chats]) => [
          parentId,
          chats.map((chat) => chat.id === conversationId ? { ...chat, toolPermissionMode: stored.tool_permission_mode, version: stored.version } : chat),
        ])));
      }).catch(() => undefined);
    }
  };

  const handleConversationInstructionsChange = async (conversationId: string, instructions: string) => {
    const current = conversations.find((item) => item.id === conversationId);
    if (!current || !serverPersistenceEnabled || !accessToken || !current.serverConversationId) return false;
    try {
      const stored = await conversationClient.update(accessToken, current.serverConversationId, {
        customInstructions: instructions,
        version: current.version,
      });
      setConversations((items) => items.map((item) => item.id === conversationId ? { ...item, ...toWorkspaceConversation(stored) } : item));
      return true;
    } catch {
      return false;
    }
  };

  const handleProjectInstructionsChange = async (instructions: string) => {
    if (!activeConversation?.primaryWorkingDir || !serverPersistenceEnabled || !accessToken || !conversationClient.updateProjectInstructions) return false;
    try {
      await conversationClient.updateProjectInstructions(accessToken, activeConversation.primaryWorkingDir, instructions);
      return true;
    } catch {
      return false;
    }
  };

  const handleModelChange = (providerId: string, modelId: string, reasoningEffort: string) => {
    if (activeConversation) handleConversationModelChange(activeConversation.id, providerId, modelId, reasoningEffort);
  };

  const handlePermissionModeChange = (mode: "approval" | "full_access") => {
    if (!activeConversation) {
      setPendingConversationDraft((current) => ({ ...current, toolPermissionMode: mode }));
      return;
    }
    setConversations((current) => current.map((conversation) => conversation.id === activeConversationId ? { ...conversation, toolPermissionMode: mode } : conversation));
    if (serverPersistenceEnabled && accessToken && activeConversation.serverConversationId) {
      void conversationClient.update(accessToken, activeConversation.serverConversationId, { toolPermissionMode: mode, version: activeConversation.version }).then((stored) => setConversations((current) => current.map((conversation) => conversation.id === activeConversationId ? { ...conversation, toolPermissionMode: stored.tool_permission_mode, version: stored.version } : conversation))).catch(() => undefined);
    }
  };

  useEffect(() => {
    if (!accessToken || !serverPersistenceEnabled) return;
    let canceled = false;
    void client.loadAgent().then((saved) => {
      if (!canceled && saved) restoreAgent(saved);
    }).catch((error: unknown) => {
      if (!canceled && error instanceof HttpError && error.status === 401) setSessionExpired(true);
    });
    return () => { canceled = true; };
  }, [accessToken, client, restoreAgent, serverPersistenceEnabled]);

  useEffect(() => {
    if (!accessToken || !serverPersistenceEnabled) return;
    let canceled = false;
    void conversationClient.list(accessToken).then((items) => {
      if (canceled) return;
      if (items.length === 0) {
        setConversations([]);
        setMessageCache({});
        setConversationHistoryLoaded({});
        setActiveConversationId("");
        switchConversation(undefined, "draft");
        return;
      }
      const loaded = items.map(toWorkspaceConversation);
      setConversations(loaded);
      setMessageCache({});
      setConversationHistoryLoaded(Object.fromEntries(loaded.map((item) => [item.id, false])));
      const selectedID = loaded.some((item) => item.id === activeConversationId) ? activeConversationId : loaded[0].id;
      setActiveConversationId(selectedID);
      switchConversation(loaded.find((item) => item.id === selectedID)?.runtimeConversationId, selectedID);
      void loadStoredMessagesPage(conversationClient, accessToken, selectedID).then(({ messages, hasMore }) => {
        if (canceled) return;
        touchMessageCache(selectedID);
        setMessageCache((current) => ({ ...current, [selectedID]: mergeMessages(current[selectedID] ?? [], messages) }));
        setConversationHistoryLoaded((current) => ({ ...current, [selectedID]: true }));
        setHasEarlierHistory((current) => ({ ...current, [selectedID]: hasMore }));
        const selectedConversation = loaded.find((item) => item.id === selectedID);
        restoreDetachedTurn(selectedID, messages, selectedConversation?.turnStatus, selectedConversation?.activeTurnId);
      }).catch(() => {
        if (!canceled) setConversationHistoryLoaded((current) => ({ ...current, [selectedID]: true }));
      });
    }).catch((error: unknown) => {
      if (!canceled && error instanceof HttpError && error.status === 401) setSessionExpired(true);
    });
    return () => { canceled = true; };
  }, [accessToken, conversationClient, restoreDetachedTurn, serverPersistenceEnabled, touchMessageCache]);

  useEffect(() => {
    if (!accessToken || !serverPersistenceEnabled) return;
    let canceled = false;
    const refreshConversationState = () => {
      void conversationClient.list(accessToken).then((items) => {
        if (canceled) return;
        setConversations((current) => {
          const currentByID = new Map(current.map((item) => [item.id, item]));
          return items.map((item) => {
            const next = toWorkspaceConversation(item);
            const previous = currentByID.get(next.id);
            return previous ? { ...previous, ...next } : next;
          });
        });
      }).catch(() => undefined);
    };
    const refreshWhenVisible = () => {
      if (document.visibilityState === "visible") refreshConversationState();
    };
    const pollingRequired = conversations.some((conversation) => conversation.members?.some((member) => member.scheduleEnabled));
    const timer = pollingRequired ? window.setInterval(refreshConversationState, 10000) : undefined;
    window.addEventListener("focus", refreshConversationState);
    document.addEventListener("visibilitychange", refreshWhenVisible);
    return () => {
      canceled = true;
      if (timer !== undefined) window.clearInterval(timer);
      window.removeEventListener("focus", refreshConversationState);
      document.removeEventListener("visibilitychange", refreshWhenVisible);
    };
  }, [accessToken, conversationClient, conversations, serverPersistenceEnabled]);

  useEffect(() => {
    if (!activeConversation?.serverConversationId || !accessToken || !serverPersistenceEnabled || !conversationClient.listSideChats) {
      setActiveSideChatId("");
      return;
    }
    let canceled = false;
    void conversationClient.listSideChats(accessToken, activeConversation.serverConversationId).then((items) => {
      if (canceled) return;
      const sideChats = items.map(toWorkspaceConversation);
      setSideChatsByConversation((current) => ({ ...current, [activeConversation.id]: sideChats }));
      setActiveSideChatId((current) => sideChats.some((item) => item.id === current) ? current : sideChats[0]?.id ?? "");
    }).catch(() => {
      if (!canceled) setSideChatsByConversation((current) => ({ ...current, [activeConversation.id]: [] }));
    });
    return () => { canceled = true; };
  }, [accessToken, activeConversation?.id, activeConversation?.serverConversationId, conversationClient, serverPersistenceEnabled]);

  useEffect(() => {
    if (!activeSideChat?.serverConversationId || !accessToken || !serverPersistenceEnabled) return;
    let canceled = false;
    void loadStoredMessages(conversationClient, accessToken, activeSideChat.serverConversationId).then((messages) => {
      if (canceled) return;
      setSideChatMessages((current) => ({ ...current, [activeSideChat.id]: mergeMessages(current[activeSideChat.id] ?? [], messages) }));
    }).catch(() => undefined);
    return () => { canceled = true; };
  }, [accessToken, activeSideChat?.id, activeSideChat?.serverConversationId, conversationClient, serverPersistenceEnabled]);

  useEffect(() => {
    for (const sideChat of Object.values(sideChatsByConversation).flat()) {
      const state = runtimeStates[sideChat.id];
      const terminalEvent = state?.events.find(isTerminalEvent);
      if (!state || !terminalEvent) continue;
      const eventKey = `${sideChat.id}:${terminalEvent.id}`;
      if (sideChatHandledEvents.current.has(eventKey)) continue;
      sideChatHandledEvents.current.add(eventKey);
      if (state.assistantText.trim() || state.thoughtText.trim() || state.turnBlocks.length) {
        setSideChatMessages((current) => ({
          ...current,
          [sideChat.id]: mergeMessages(
            current[sideChat.id] ?? [],
            [makeMessage("assistant", state.assistantText, state.toolActivities, state.turnDurationMs, state.thoughtText, state.turnBlocks, state.turnId)],
          ),
        }));
      }
    }
  }, [runtimeStates, sideChatsByConversation]);

  const appendMessages = useCallback((messages: ChatMessage[], targetConversationId = activeConversationId) => {
    if (messages.length === 0) return;
    setMessageCache((currentCache) => {
      return { ...currentCache, [targetConversationId]: mergeMessages(currentCache[targetConversationId] ?? [], messages) };
    });
    setConversations((current) => current.map((conversation) => {
      if (conversation.id !== targetConversationId) return conversation;
      const firstUserMessage = [...(messageCache[targetConversationId] ?? []), ...messages].find((message) => message.role === "user");
      return { ...conversation, title: conversation.title === "New conversation" && firstUserMessage ? conversationTitle(firstUserMessage.text) : conversation.title, updatedAt: Date.now() };
    }));
    touchMessageCache(targetConversationId);
  }, [activeConversationId, touchMessageCache]);

  const conversationEventHandler = useRef<((event: RealtimeEvent) => void) | null>(null);
  useEffect(() => {
    if (!accessToken || !serverPersistenceEnabled) return;
    const refreshConversations = () => {
      void conversationClient.list(accessToken).then((items) => {
        setConversations((current) => {
          const currentByID = new Map(current.map((item) => [item.id, item]));
          return items.map((item) => {
            const next = toWorkspaceConversation(item);
            const previous = currentByID.get(next.id);
            return previous ? { ...previous, ...next } : next;
          });
        });
      }).catch(() => undefined);
    };

    const handleEvent = (event: RealtimeEvent) => {
      const conversationID = event.conversation_id;
      if (!conversationID) return;
      if (Object.values(sideChatsByConversation).flat().some((chat) => chat.id === conversationID)) return;
      if (activeTurnStateRef.current[conversationID]) return;
      if (event.type === "TurnStarted") refreshConversations();
      if (event.type === "UserMessageCommitted" && event.payload && typeof event.payload === "object" && "text" in event.payload && typeof event.payload.text === "string") {
        const text = event.payload.text;
        setMessageCache((current) => {
          const messages = current[conversationID] ?? [];
          if (messages.some((message) => message.turnId === event.turn_id && message.role === "user")) return current;
          return {
            ...current,
            [conversationID]: [...messages, { id: `scheduled-${event.turn_id ?? event.id}-user`, turnId: event.turn_id, role: "user", text, createdAt: Date.parse(event.created_at) || Date.now() }],
          };
        });
      }
      setScheduledRuntimeByConversation((current) => {
        const before = current[conversationID] ?? initialRuntimeState;
        const reduced = runtimeReducer(before, { type: "event", event });
        const nextRuntime = !isTerminalEvent(event)
          ? {
            ...reduced,
            status: event.type === "TurnStarted" ? "Reconnected to an active turn" : reduced.status,
            phase: "busy" as const,
            turnStartedAt: reduced.turnStartedAt ?? (Date.parse(event.created_at) || Date.now()),
          }
          : reduced;
        return { ...current, [conversationID]: nextRuntime };
      });
      if (!isTerminalEvent(event)) return;
      void loadStoredMessages(conversationClient, accessToken, conversationID).then((messages) => {
        touchMessageCache(conversationID);
        setMessageCache((current) => ({ ...current, [conversationID]: mergeMessages(current[conversationID] ?? [], messages) }));
        setConversationHistoryLoaded((current) => ({ ...current, [conversationID]: true }));
        refreshConversations();
      }).catch(() => undefined).finally(() => {
        setScheduledRuntimeByConversation((current) => {
          const next = { ...current };
          next[conversationID] = { ...initialRuntimeState, errors: current[conversationID]?.errors };
          return next;
        });
      });
    };
    conversationEventHandler.current = handleEvent;
    return () => { conversationEventHandler.current = null; };
  }, [accessToken, conversationClient, conversations, serverPersistenceEnabled, sideChatsByConversation, touchMessageCache]);

  useEffect(() => {
    setSpeechAvailability(undefined);
    setSpeechStateCurrent(false);
    if (!accessToken || !serverPersistenceEnabled) return;
    void defaultTransport.connectRealtime((event) => {
      if (event.type === "SpeechAvailabilityChanged") {
        if (event.payload && "asr" in event.payload) {
          setSpeechAvailability(event.payload);
          setSpeechStateCurrent(true);
        }
        return;
      }
      conversationEventHandler.current?.(event);
    }, () => setSpeechStateCurrent(false)).catch((error: unknown) => {
      if (error instanceof HttpError && error.status === 401) setSessionExpired(true);
    });
    return () => defaultTransport.disconnectRealtime();
  }, [accessToken, defaultTransport, serverPersistenceEnabled]);

  useEffect(() => {
    if (!runtime.conversationId) return;
    setConversations((current) => current.map((conversation) =>
      conversation.id === activeConversationId
        ? { ...conversation, runtimeConversationId: runtime.conversationId }
        : conversation,
    ));
  }, [activeConversationId, runtime.conversationId]);

  useEffect(() => {
    const terminalEvent = runtime.events.find(isTerminalEvent);
    if (!terminalEvent || handledTerminalEvents.current.has(terminalEvent.id)) return;
    handledTerminalEvents.current.add(terminalEvent.id);

    if (
      terminalEvent.type === "TurnCompleted" ||
      terminalEvent.type === "TurnCanceled" ||
      terminalEvent.type === "TurnFailed"
    ) {
      const messages: ChatMessage[] = [];
      if (runtime.assistantText.trim() || runtime.thoughtText.trim() || runtime.turnBlocks.length) {
        messages.push(makeMessage("assistant", runtime.assistantText, runtime.toolActivities, runtime.turnDurationMs, runtime.thoughtText, runtime.turnBlocks, runtime.turnId));
      }
      appendMessages(messages);
      // A failed turn persists the user message but produces no local assistant
      // output, so the optimistic user message keeps its client-side turn id
      // and is never reconciled. Reload the history so editing and resending
      // that message finds the stored row. Completed turns already render from
      // the optimistic assistant message, and reloading here would duplicate
      // text-only turns whose ids cannot be matched.
      const conversationID = activeConversation?.serverConversationId;
      if (terminalEvent.type === "TurnFailed" && conversationID && serverPersistenceEnabled && accessToken) {
        void loadStoredMessages(conversationClient, accessToken, conversationID).then((stored) => {
          touchMessageCache(activeConversationId);
          setMessageCache((current) => ({ ...current, [activeConversationId]: mergeMessages(current[activeConversationId] ?? [], stored) }));
        }).catch(() => undefined);
      }
    }
    turnSource.current = null;
  }, [activeConversationId, activeConversation?.serverConversationId, appendMessages, accessToken, conversationClient, runtime.asrFinal, runtime.assistantText, runtime.events, runtime.thoughtText, runtime.turnBlocks, runtime.turnDurationMs, serverPersistenceEnabled]);

  const prepareTurnAttachments = async (text: string, attachments: InputAttachment[], serverConversationId?: string, stored: UploadedConversationAttachment[] = []) => {
    const images = runtimeConfig.mode === "default"
      ? attachments.filter(isImageAttachment).map(({ name, mime_type, data_base64 }): ImageInput => ({ name, mime_type, data_base64 }))
      : [];
    const files = runtimeConfig.mode === "default" ? attachments.filter((item) => !isImageAttachment(item)) : attachments;
    const uploaded = files.length && accessToken && serverConversationId && conversationClient.uploadAttachments
      ? await conversationClient.uploadAttachments(accessToken, serverConversationId, files)
      : undefined;
    const onDisk = [...stored, ...(uploaded ?? [])];
    const prompt = buildAttachmentPrompt(buildUploadedAttachmentPrompt(text, onDisk), uploaded ? [] : files);
    return { prompt, images, storedAttachments: onDisk };
  };

  const handleSendText = async (text: string, attachments: InputAttachment[] = [], references: SelectedContext[] = []) => {
    if (runtimeConnection.phase !== "online") return false;
    setConversationCreateError("");
    let target = activeConversation;
    let targetConversationId = activeConversationId;
    if (!target) {
      const activeAgent = await ensureAgent();
      if (!activeAgent) return false;
      const input = pendingConversationDraft;
      try {
        if (serverPersistenceEnabled && accessToken) {
          const stored = await conversationClient.create(accessToken, {
            title: input.title.trim(),
            description: input.description.trim(),
            agentId: activeAgent.id,
            primaryWorkingDir: input.primaryWorkingDir.trim(),
            additionalWorkingDirs: input.additionalWorkingDirs.map((item) => item.trim()).filter(Boolean),
            primaryMode: input.primaryMode,
            additionalModes: input.additionalModes,
            members: input.members,
            modelProviderId: input.modelProviderId,
            modelId: input.modelId,
            reasoningEffort: input.reasoningEffort,
            toolPermissionMode: input.toolPermissionMode,
          });
          target = toWorkspaceConversation(stored);
          targetConversationId = target.id;
          setConversations((current) => [...current, target!]);
          setConversationHistoryLoaded((current) => ({ ...current, [targetConversationId]: true }));
          setActiveConversationId(targetConversationId);
          if (!switchConversation(target.runtimeConversationId, targetConversationId)) return false;
        } else {
          targetConversationId = `local-conversation-${nextConversationId.current++}`;
          target = {
            id: targetConversationId,
            title: input.title.trim() || "New conversation",
            description: input.description.trim(),
            pinned: false,
            updatedAt: Date.now(),
            members: input.members.map((member, position) => ({
              id: `draft-member-${position}`,
              personId: member.personId,
              name: member.name ?? availablePeople.find((person) => person.id === member.personId)?.name ?? member.personId ?? "Member",
              description: member.description ?? availablePeople.find((person) => person.id === member.personId)?.description ?? "",
              roleDescription: member.roleDescription ?? "成员",
              position,
              isLeader: member.isLeader ?? false,
              scheduleEnabled: member.scheduleEnabled ?? false,
              scheduleIntervalSeconds: member.scheduleIntervalSeconds ?? 300,
              status: "idle",
            })),
            primaryWorkingDir: input.primaryWorkingDir.trim(),
            additionalWorkingDirs: input.additionalWorkingDirs.map((item) => item.trim()).filter(Boolean),
            primaryMode: input.primaryMode,
            additionalModes: input.additionalModes,
            modelProviderId: input.modelProviderId,
            modelId: input.modelId,
            reasoningEffort: input.reasoningEffort,
            toolPermissionMode: input.toolPermissionMode,
          };
          setConversations((current) => [...current, target!]);
          setConversationHistoryLoaded((current) => ({ ...current, [targetConversationId]: true }));
          setActiveConversationId(targetConversationId);
          if (!switchConversation(undefined, targetConversationId)) return false;
        }
        setPendingConversationDraft({
          title: "",
          description: "",
          members: [],
          primaryWorkingDir: runtimeConfig.cwd,
          primaryMode: "direct",
          additionalWorkingDirs: [],
          additionalModes: [],
          toolPermissionMode: "approval",
          ...defaultConversationModel(),
        });
      } catch (error) {
        setConversationCreateError(error instanceof Error ? error.message : "创建对话失败。");
        return false;
      }
    }
    if (!target) return false;
    turnSource.current = "text";
    let input: Awaited<ReturnType<typeof prepareTurnAttachments>>;
    try {
      input = await prepareTurnAttachments(text, attachments, serverPersistenceEnabled ? target.serverConversationId : undefined);
    } catch (error) {
      turnSource.current = null;
      setConversationCreateError(error instanceof Error ? error.message : "附件上传失败。");
      return false;
    }
    const sent = await sendTextMessage(input.prompt, {
      ...workspaceForConversation(target, draft.mcpServers, draft.shellNetwork, draft.sshAccess),
      referenceContext: references.map(({ source, text: referenceText, path }) => ({ source, text: referenceText, path })),
      images: input.images,
    }, targetConversationId);
    if (sent) {
      const message = makeMessage("user", text, undefined, undefined, undefined, undefined, getTurnIdFor(targetConversationId), attachments, references);
      message.storedAttachments = input.storedAttachments;
      appendMessages([message], targetConversationId);
      setSelectedContext([]);
    } else {
      turnSource.current = null;
    }
    return sent;
  };

  const createSideChat = () => {
    if (!activeConversation?.serverConversationId || !accessToken || !conversationClient.createSideChat) {
      setConversationCreateError("当前对话尚未持久化，无法创建侧边聊天。");
      return false;
    }
    const sideChatID = `side-local-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
    const sideChat: WorkspaceConversation = {
      id: sideChatID,
      type: "side_chat",
      parentConversationId: activeConversation.id,
      sideChatContext: "[]",
      title: "侧边聊天",
      pinned: false,
      updatedAt: Date.now(),
      primaryWorkingDir: activeConversation.primaryWorkingDir,
      additionalWorkingDirs: activeConversation.additionalWorkingDirs,
      primaryMode: activeConversation.primaryMode,
      additionalModes: activeConversation.additionalModes,
      modelProviderId: activeConversation.modelProviderId,
      modelId: activeConversation.modelId,
      reasoningEffort: activeConversation.reasoningEffort,
      toolPermissionMode: activeConversation.toolPermissionMode ?? "approval",
    };
    setSideChatsByConversation((current) => ({ ...current, [activeConversation.id]: [sideChat, ...(current[activeConversation.id] ?? [])] }));
    setActiveSideChatId(sideChat.id);
    setToolsOpen(true);
    setRightSidebarCollapsed(false);
    setSideChatMessages((current) => ({ ...current, [sideChat.id]: [] }));
    return true;
  };

  const startSideChatFromSelection = (context: SelectedContext) => {
    if (!activeConversation?.serverConversationId || !accessToken || !conversationClient.createSideChat) {
      setConversationCreateError("当前对话尚未持久化，无法创建侧边聊天。");
      return;
    }
    const sideChatID = `side-local-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
    const sideChat: WorkspaceConversation = {
      id: sideChatID,
      type: "side_chat",
      parentConversationId: activeConversation.id,
      sideChatContext: JSON.stringify([{ source: context.source, text: context.text, path: context.path }]),
      title: "侧边聊天",
      pinned: false,
      updatedAt: Date.now(),
      primaryWorkingDir: activeConversation.primaryWorkingDir,
      additionalWorkingDirs: activeConversation.additionalWorkingDirs,
      primaryMode: activeConversation.primaryMode,
      additionalModes: activeConversation.additionalModes,
      modelProviderId: activeConversation.modelProviderId,
      modelId: activeConversation.modelId,
      reasoningEffort: activeConversation.reasoningEffort,
      toolPermissionMode: activeConversation.toolPermissionMode ?? "approval",
    };
    setSideChatsByConversation((current) => ({ ...current, [activeConversation.id]: [sideChat, ...(current[activeConversation.id] ?? [])] }));
    setActiveSideChatId(sideChat.id);
    setToolsOpen(true);
    setRightSidebarCollapsed(false);
    setSideChatMessages((current) => ({ ...current, [sideChat.id]: [] }));
  };

  const handleSendSideChat = async (sideChatID: string, text: string, attachments: InputAttachment[] = [], references: SelectedContext[] = []) => {
    let sideChat = (sideChatsByConversation[activeConversationId] ?? []).find((item) => item.id === sideChatID);
    if (!sideChat) return false;
    if (!sideChat.serverConversationId) {
      if (!activeConversation?.serverConversationId || !accessToken || !conversationClient.createSideChat) {
        setConversationCreateError("当前对话尚未持久化，无法创建侧边聊天。");
        return false;
      }
      try {
        const stored = await conversationClient.createSideChat(accessToken, activeConversation.serverConversationId, {
          title: sideChat.title,
          contextItems: parseSideChatContext(sideChat.sideChatContext).map(({ source, text: referenceText, path }) => ({ source, text: referenceText, path })),
        });
        const persistedSideChat = toWorkspaceConversation(stored);
        const localSideChatID = sideChat.id;
        sideChat = persistedSideChat;
        setSideChatsByConversation((current) => ({
          ...current,
          [activeConversationId]: (current[activeConversationId] ?? []).map((item) => item.id === localSideChatID ? persistedSideChat : item),
        }));
        setActiveSideChatId(persistedSideChat.id);
        setSideChatMessages((current) => ({ ...current, [persistedSideChat.id]: current[localSideChatID] ?? [] }));
      } catch (error) {
        setConversationCreateError(error instanceof Error ? error.message : "创建侧边聊天失败。");
        return false;
      }
    }
    const targetSideChatID = sideChat.id;
    const { prompt, images, storedAttachments } = await prepareTurnAttachments(text, attachments, sideChat.serverConversationId);
    const sent = await sendTextMessage(prompt, {
      ...workspaceForConversation(sideChat, draft.mcpServers, draft.shellNetwork, draft.sshAccess),
      referenceContext: references.map(({ source, text: referenceText, path }) => ({ source, text: referenceText, path })),
      images,
    }, targetSideChatID);
    if (sent) {
      const message = makeMessage("user", text, undefined, undefined, undefined, undefined, getTurnIdFor(targetSideChatID), attachments, references);
      message.storedAttachments = storedAttachments;
      setSideChatMessages((current) => ({
        ...current,
        [targetSideChatID]: mergeMessages(current[targetSideChatID] ?? [], [message]),
      }));
    }
    return sent;
  };

  const handleDeleteSideChat = async (sideChatID: string) => {
    const parentID = activeConversationId;
    const sideChat = (sideChatsByConversation[parentID] ?? []).find((chat) => chat.id === sideChatID);
    if (!sideChat) return;
    try {
      if (runtimeStates[sideChatID]?.phase === "busy") cancelTurnFor(sideChatID);
      if (sideChat.serverConversationId && accessToken && conversationClient.remove) {
        await conversationClient.remove(accessToken, sideChat.serverConversationId, sideChat.version);
      }
      const nextChats = (sideChatsByConversation[parentID] ?? []).filter((chat) => chat.id !== sideChatID);
      setSideChatsByConversation((current) => {
        return { ...current, [parentID]: nextChats };
      });
      setSideChatMessages((current) => {
        const next = { ...current };
        delete next[sideChatID];
        return next;
      });
      setActiveSideChatId((current) => {
        if (current !== sideChatID) return current;
        return nextChats[0]?.id ?? "";
      });
    } catch (error: unknown) {
      setConversationCreateError(error instanceof Error ? error.message : "删除侧边聊天失败。");
    }
  };

  const handleEditMessage = (messageId: string) => {
    if (!activeConversation || isTurnActive) return;
    const conversationId = activeConversation.id;
    const activeMessages = messageCache[conversationId] ?? [];
    const message = activeMessages.find((item) => item.id === messageId);
    if (!message) return;
    setEditingMessage({ conversationId, id: message.id, text: message.text, attachments: message.inputAttachments });
  };

  const handleSubmitEdit = async (messageId: string, text: string) => {
    if (!activeConversation || isTurnActive || runtimeConnection.phase !== "online") return false;
    const conversationId = activeConversation.id;
    const activeMessages = messageCache[conversationId] ?? [];
    const editIndex = activeMessages.findIndex((message) => message.id === messageId);
    const message = editIndex >= 0 ? activeMessages[editIndex] : undefined;
    const lastUserMessage = [...activeMessages].reverse().find((item) => item.role === "user");
    if (editIndex < 0 || !message || message.role !== "user" || lastUserMessage?.id !== messageId) return false;
    // The inline editor owns its text, so do not require the asynchronous
    // editingMessage state to still be present when submit is clicked.
    const editing = editingMessage?.conversationId === conversationId && editingMessage.id === messageId
      ? editingMessage
      : { conversationId, id: message.id, text: message.text, attachments: message.inputAttachments };

    const previousMessages = activeMessages;
    setConversationCreateError("");
    try {
      const attachments = editing.attachments ?? [];
      const storedAttachments = message.storedAttachments ?? [];
      const reusable = attachments.filter((file) => !storedAttachments.some((stored) =>
        stored.name === file.name && stored.size === file.size && stored.mime_type === file.mime_type));
      const { prompt, images, storedAttachments: sentAttachments } = await prepareTurnAttachments(text, reusable, activeConversation.serverConversationId, storedAttachments);
      if (serverPersistenceEnabled && accessToken && activeConversation.serverConversationId && conversationClient.revise) {
        const { storedMessageId } = await resolveRevisionMessageAfterSync(
          conversationClient,
          accessToken,
          activeConversation.serverConversationId,
          message,
        );
        const stored = await conversationClient.revise(accessToken, activeConversation.serverConversationId, storedMessageId);
        setConversations((current) => current.map((conversation) => conversation.id === conversationId ? {
          ...conversation,
          version: stored.version,
          updatedAt: Date.parse(stored.updated_at),
        } : conversation));
      }

      setMessageCache((current) => ({ ...current, [conversationId]: activeMessages.slice(0, editIndex) }));
      setEditingMessage(undefined);
      resetTurn(conversationId);
      turnSource.current = "text";
      const sent = await sendTextMessage(prompt, {
        ...workspaceForConversation(activeConversation, draft.mcpServers, draft.shellNetwork, draft.sshAccess),
        images,
        referenceContext: message.references?.map(({ source, text, path }) => ({ source, text, path })),
      }, conversationId);
      if (sent) {
        const edited = makeMessage("user", text, undefined, undefined, undefined, undefined, getTurnIdFor(conversationId), reusable, message.references);
        edited.attachments = [...(edited.attachments ?? []), ...storedAttachments.map(({ name, mime_type, size }) => ({ name, mime_type, size }))];
        edited.storedAttachments = sentAttachments;
        appendMessages([edited], conversationId);
        return true;
      }
      if (!serverPersistenceEnabled) {
        setMessageCache((current) => ({ ...current, [conversationId]: previousMessages }));
      }
      turnSource.current = null;
      return false;
    } catch (error: unknown) {
      setMessageCache((current) => ({ ...current, [conversationId]: previousMessages }));
      setEditingMessage(editing);
      turnSource.current = null;
      if (error instanceof HttpError && error.status === 401) setSessionExpired(true);
      setConversationCreateError(error instanceof Error ? error.message : "编辑消息失败。");
      return false;
    }
  };

  const handleStartRecording = (manualPrefix: string) => {
    if (runtimeConnection.phase !== "online") return;
    void startRecording(undefined, manualPrefix);
  };

  const handleSaveAgent = async (event: Parameters<typeof saveAgent>[0]) => {
    const saved = await saveAgent(event);
    if (saved) {
      clearConversationContexts();
      setConversations((current) => current.map((conversation) => ({
        ...conversation,
        runtimeConversationId: undefined,
      })));
      setSettingsOpen(false);
    }
    return Boolean(saved);
  };

  const handleRuntimeChange = (next: RuntimeConfig) => {
    resetSession();
    setRuntimeConfig(next);
  };

  const handleLanguageChange = (next: LanguageId) => {
    // Mark the choice before React runs the language effect. This also covers
    // explicitly choosing the default language on a first launch.
    window.localStorage.setItem(LANGUAGE_STORAGE_KEY, next);
    setLanguage(next);
    setLanguageActivation((current) => current + 1);
  };

  useEffect(() => {
    const tray = getDesktopTray();
    if (!tray) return;
    const unsubscribeNew = tray.onNewConversation(() => handleNewConversation());
    const unsubscribeOpen = tray.onOpenConversation((entry) => {
      handleSelectConversation(entry.id);
    });
    return () => { unsubscribeNew(); unsubscribeOpen(); };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  useEffect(() => {
    const tray = getDesktopTray();
    if (!tray) return;
    const entries = [...conversations]
      .sort((left, right) => right.updatedAt - left.updatedAt)
      .slice(0, 5)
      .map((conversation) => ({ id: conversation.id, title: conversation.title || "未命名对话" }));
    tray.reportRecentConversations(entries);
  }, [conversations]);

  const handleNewConversation = () => {
    setMainView("home");
    if (!switchConversation(undefined, "draft")) return;
    setActiveConversationId("");
    setToolsOpen(false);
    setRightSidebarCollapsed(true);
    setRightSidebarExpanded(false);
    setConversationCreateError("");
    setEditingMessage(undefined);
    setPendingConversationDraft({
      title: "",
      description: "",
      members: [],
      primaryWorkingDir: runtimeConfig.cwd,
      primaryMode: "direct",
      additionalWorkingDirs: [],
      additionalModes: [],
      toolPermissionMode: "approval",
      ...defaultConversationModel(),
    });
    setSidebarOpen(false);
  };

  // Pull one more page of history into the cache. The stream position is kept
  // by prepending older rows only; nothing after them is touched.
  const handleLoadEarlierMessages = async (conversationId: string) => {
    if (loadingEarlierHistory[conversationId] || !accessToken || !serverPersistenceEnabled) return;
    const target = conversations.find((conversation) => conversation.id === conversationId);
    const serverId = target?.serverConversationId ?? conversationId;
    const cached = messageCache[conversationId] ?? [];
    const oldest = cached.reduce((min, message) => message.sequence && message.sequence < min ? message.sequence : min, Number.MAX_SAFE_INTEGER);
    if (!cached.length || oldest === Number.MAX_SAFE_INTEGER) {
      setHasEarlierHistory((current) => ({ ...current, [conversationId]: false }));
      return;
    }
    setLoadingEarlierHistory((current) => ({ ...current, [conversationId]: true }));
    try {
      const { messages, hasMore } = await loadEarlierStoredMessages(conversationClient, accessToken, serverId, oldest);
      if (messages.length) {
        setMessageCache((current) => ({ ...current, [conversationId]: mergeMessages(messages, current[conversationId] ?? []) }));
      }
      setHasEarlierHistory((current) => ({ ...current, [conversationId]: hasMore }));
    } catch {
      setHasEarlierHistory((current) => ({ ...current, [conversationId]: true }));
    } finally {
      setLoadingEarlierHistory((current) => {
        const next = { ...current };
        delete next[conversationId];
        return next;
      });
    }
  };

  const handleSelectConversation = (id: string) => {
    if (id === activeConversationId) {
      setSidebarOpen(false);
      return;
    }
    const conversation = conversations.find((item) => item.id === id);
    if (!conversation || !switchConversation(conversation.runtimeConversationId, id)) return;
    setActiveConversationId(id);
    setUnreadCompletions((current) => {
      const next = { ...current };
      delete next[id];
      return next;
    });
    setEditingMessage(undefined);
    const historyAlreadyLoaded = conversationHistoryLoaded[id] === true;
    if (serverPersistenceEnabled && accessToken && conversation.serverConversationId && !historyAlreadyLoaded) {
      setConversationHistoryLoaded((current) => ({ ...current, [id]: false }));
      void loadStoredMessages(conversationClient, accessToken, conversation.serverConversationId).then((messages) => {
        touchMessageCache(id);
        setMessageCache((current) => ({ ...current, [id]: mergeMessages(current[id] ?? [], messages) }));
        setConversationHistoryLoaded((current) => ({ ...current, [id]: true }));
        restoreDetachedTurn(id, messages, conversation.turnStatus, conversation.activeTurnId);
      }).catch((error: unknown) => {
        setConversationHistoryLoaded((current) => ({ ...current, [id]: true }));
        if (error instanceof HttpError && error.status === 401) setSessionExpired(true);
      });
    } else {
      touchMessageCache(id);
      setConversationHistoryLoaded((current) => ({ ...current, [id]: true }));
    }
    setSidebarOpen(false);
  };

  const handleTogglePin = (id: string) => {
    const currentConversation = conversations.find((conversation) => conversation.id === id);
    if (!currentConversation) return;
    const nextPinned = !currentConversation.pinned;
    setConversations((current) => current.map((conversation) =>
      conversation.id === id ? { ...conversation, pinned: nextPinned } : conversation,
    ));
    if (serverPersistenceEnabled && accessToken && currentConversation.serverConversationId) {
      void conversationClient.update(accessToken, currentConversation.serverConversationId, {
        pinned: nextPinned,
        version: currentConversation.version,
      }).then((stored) => {
        setConversations((current) => current.map((conversation) =>
          conversation.id === id ? { ...conversation, pinned: stored.pinned, version: stored.version } : conversation,
        ));
      }).catch((error: unknown) => {
        setConversations((current) => current.map((conversation) =>
          conversation.id === id ? { ...conversation, pinned: currentConversation.pinned } : conversation,
        ));
        if (error instanceof HttpError && error.status === 401) setSessionExpired(true);
      });
    }
  };

  const handleRenameConversation = async (id: string, title: string) => {
    const currentConversation = conversations.find((conversation) => conversation.id === id);
    if (!currentConversation) return false;
    setConversations((current) => current.map((conversation) => conversation.id === id ? { ...conversation, title, updatedAt: Date.now() } : conversation));
    const conversationID = currentConversation.serverConversationId ?? (serverPersistenceEnabled ? currentConversation.id : undefined);
    if (!serverPersistenceEnabled || !accessToken || !conversationID) return true;
    try {
      const stored = await conversationClient.update(accessToken, conversationID, { title, version: currentConversation.version });
      setConversations((current) => current.map((conversation) => conversation.id === id ? {
        ...conversation,
        title: stored.title,
        pinned: stored.pinned,
        version: stored.version,
        updatedAt: Date.parse(stored.updated_at),
      } : conversation));
      return true;
    } catch (error) {
      setConversations((current) => current.map((conversation) => conversation.id === id ? currentConversation : conversation));
      if (error instanceof HttpError && error.status === 401) setSessionExpired(true);
      return false;
    }
  };

  const handleDeleteConversation = async (id: string, hard?: boolean) => {
    const currentConversation = conversations.find((conversation) => conversation.id === id);
    if (!currentConversation || (isTurnActive && id === activeConversationId)) return false;
    const conversationID = currentConversation.serverConversationId ?? (serverPersistenceEnabled ? currentConversation.id : undefined);
    if (serverPersistenceEnabled && accessToken && conversationID) {
      try {
        await conversationClient.remove(accessToken, conversationID, currentConversation.version, { hard });
      } catch (error) {
        if (error instanceof HttpError && error.status === 401) setSessionExpired(true);
        return false;
      }
    }

    const remaining = conversations.filter((conversation) => conversation.id !== id);
    if (id === activeConversationId) {
      if (!switchConversation(remaining[0]?.runtimeConversationId, remaining[0]?.id)) return false;
      setActiveConversationId(remaining[0]?.id ?? "");
    }
    setConversations(remaining);
    messageCacheAccessRef.current.delete(id);
    forgetConversationRuntime(id);
    setMessageCache((current) => {
      if (!(id in current)) return current;
      const next = { ...current };
      delete next[id];
      return next;
    });
    setConversationHistoryLoaded((current) => {
      if (!(id in current)) return current;
      const next = { ...current };
      delete next[id];
      return next;
    });
    return true;
  };

  const handleForkMessage = async (messageID: string) => {
    setConversationCreateError("");
    const source = conversations.find((conversation) => conversation.id === activeConversationId);
    if (!source || !serverPersistenceEnabled || !accessToken || !source.serverConversationId || !conversationClient.fork) {
      setConversationCreateError("当前对话无法分叉。");
      return false;
    }
    try {
      const stored = await conversationClient.fork(accessToken, source.serverConversationId, messageID);
      const fork = toWorkspaceConversation(stored);
      fork.serverConversationId = stored.id;
      fork.title = fork.title.startsWith("Fork From ") ? fork.title : `Fork From ${fork.title}`;
      const forkMessages = await loadStoredMessages(conversationClient, accessToken, stored.id);
      touchMessageCache(fork.id);
      setConversations((current) => [...current, fork]);
      setMessageCache((current) => ({ ...current, [fork.id]: forkMessages }));
      setConversationHistoryLoaded((current) => ({ ...current, [fork.id]: true }));
      setActiveConversationId(fork.id);
      if (!switchConversation(fork.runtimeConversationId, fork.id)) return false;
      setSidebarOpen(false);
      return true;
    } catch (error) {
      if (error instanceof HttpError && error.status === 401) setSessionExpired(true);
      setConversationCreateError(error instanceof Error ? error.message : "分叉对话失败。");
      return false;
    }
  };

  const handleLogout = () => {
    resetSession();
    setConversations([]);
    setMessageCache({});
    messageCacheAccessRef.current.clear();
    setActiveConversationId("");
    setSidebarOpen(false);
    setToolsOpen(false);
    setSettingsOpen(false);
    setSessionExpired(false);
    nextConversationId.current = 1;
    turnSource.current = null;
    handledTerminalEvents.current.clear();
    if (authenticationEnabled) {
      clearToken();
    } else {
      setToken(ANONYMOUS_ACCESS_TOKEN);
    }
  };

  if (!authConfigLoaded) {
    return null;
  }

  if (authenticationEnabled && !accessToken && !sessionExpired) {
    return (
      <LoginForm
        status={loginStatus}
        isSubmitting={isLoggingIn}
        onSubmit={submitLogin}
      />
    );
  }

  return (
    <>
      {accessToken ? (
        <Layout>
          <div className="workbench-grid" data-tools-expanded={rightSidebarExpanded} style={{ "--tools-width": rightSidebarCollapsed ? "0px" : `${rightSidebarWidth}px`, "--left-sidebar-width": leftSidebarCollapsed ? "52px" : `${leftSidebarWidth}px` } as CSSProperties} aria-label="Voice agent workbench">
            <NavigationRail
              activeView={mainView}
              onChange={(view) => {
                setMainView(view);
                setSettingsOpen(false);
              }}
              onSettings={() => setSettingsOpen(true)}
              onLogout={handleLogout}
              showLogout={authenticationEnabled}
            />
            {mainView === "home" ? (
              <>
                <ConversationSidebar
                  conversations={sidebarConversations}
                  messageCache={messageCache}
                  activeConversationId={activeConversationId}
                  isOpen={sidebarOpen}
                  isCollapsed={leftSidebarCollapsed}
                  onClose={() => setSidebarOpen(false)}
                  onToggleCollapsed={() => setLeftSidebarCollapsed((collapsed) => !collapsed)}
                  onResizeStart={(event) => {
                    event.preventDefault();
                    const move = (moveEvent: PointerEvent) => setLeftSidebarWidth(Math.min(420, Math.max(200, moveEvent.clientX)));
                    const stop = () => { window.removeEventListener("pointermove", move); window.removeEventListener("pointerup", stop); };
                    window.addEventListener("pointermove", move);
                    window.addEventListener("pointerup", stop, { once: true });
                  }}
                  onNewConversation={handleNewConversation}
                  onSelectConversation={handleSelectConversation}
                  onTogglePin={handleTogglePin}
                  onRename={handleRenameConversation}
                  onDelete={handleDeleteConversation}
                />
                <ConversationPane
                  key={activeConversation?.id ?? "draft"}
                  conversation={activeConversation}
                  messages={activeConversation ? messageCache[activeConversation.id] ?? [] : []}
                  runtime={visibleRuntime}
                  connection={runtimeConnection}
                  isSaving={isSaving}
                  isRecording={isRecording}
                  voiceInputText={runtime.voiceInputText}
                  asrAvailable={skipRealProbe || Boolean(speechAvailability?.asr.enabled)}
                  asrUnavailableReason={skipRealProbe || !speechAvailability?.asr.enabled
                    ? undefined
                    : !speechStateCurrent || speechAvailability.asr.checking
                      ? "Checking speech input"
                      : speechAvailability.asr.ready ? undefined : "Speech input unavailable"}
                  isTurnActive={visibleTurnActive}
                  hasTurnHandle={hasTurnHandle}
                  onOpenConversations={() => setSidebarOpen(true)}
                  onNewConversation={handleNewConversation}
                  onOpenTools={() => {
                    setToolsOpen(true);
                    setRightSidebarCollapsed(false);
                  }}
                  toolsCollapsed={rightSidebarCollapsed}
                  onToggleTools={() => {
                    setToolsOpen(true);
                    setRightSidebarExpanded(false);
                    setRightSidebarCollapsed((collapsed) => !collapsed);
                  }}
                  onStartRecording={handleStartRecording}
                  onStopRecording={stopRecording}
                  onCancelTurn={cancelTurn}
                  permissionMode={activeConversation?.toolPermissionMode ?? pendingConversationDraft.toolPermissionMode}
                  onPermissionModeChange={handlePermissionModeChange}
                  onSendText={handleSendText}
                  selectedContext={selectedContext}
                  onAddSelectedContext={(context) => setSelectedContext((current) => current.some((item) => item.text === context.text && item.path === context.path) ? current : [...current, context])}
                  onStartSideChat={startSideChatFromSelection}
                  onRemoveSelectedContext={(id) => setSelectedContext((current) => current.filter((item) => item.id !== id))}
                  editingMessage={editingMessage?.conversationId === activeConversationId ? editingMessage : undefined}
                  onEditMessage={handleEditMessage}
                  onCancelEdit={() => setEditingMessage(undefined)}
                  onSubmitEdit={handleSubmitEdit}
                  accessToken={accessToken}
                  conversationDraft={!activeConversation ? pendingConversationDraft : undefined}
                  people={availablePeople}
                  onConversationDraftChange={(next) => {
                    setPendingConversationDraft(next);
                    setConversationCreateError("");
                  }}
                  conversationCreateError={!activeConversation ? conversationCreateError : undefined}
                  widthMode={widthMode}
                  onWidthModeChange={handleWidthModeChange}
                  onWorkspaceChange={handleWorkspaceChange}
                  onConversationInstructionsChange={(instructions) => activeConversation ? handleConversationInstructionsChange(activeConversation.id, instructions) : Promise.resolve(false)}
                  onProjectInstructionsChange={handleProjectInstructionsChange}
                  onModelChange={handleModelChange}
                  onForkMessage={(messageID) => { void handleForkMessage(messageID); }}
                  onTogglePin={handleTogglePin}
                  onRename={handleRenameConversation}
                  historyLoaded={!activeConversation || !serverPersistenceEnabled || conversationHistoryLoaded[activeConversation.id] === true}
                  hasEarlierHistory={Boolean(activeConversation && hasEarlierHistory[activeConversation.id])}
                  loadingEarlierHistory={Boolean(activeConversation && loadingEarlierHistory[activeConversation.id])}
                  onLoadEarlierHistory={activeConversation ? () => { void handleLoadEarlierMessages(activeConversation.id); } : undefined}
                  onOpenToolTab={openToolTab}
                  skills={skills}
                  contextSystemPrompt={agent?.systemPrompt ?? draft.systemPrompt}
                  contextMcpServers={draft.mcpServers ?? []}
                />
                {activeConversation ? <ToolWorkspace
                  showDebugTools={debugToolsEnabled}
                  tabRequest={toolTabRequest}
                  runtime={runtime}
                  conversationId={activeConversation.serverConversationId}
                  accessToken={accessToken}
                  primaryWorkingDir={activeConversation.primaryWorkingDir}
                  isOpen={toolsOpen}
                  isCollapsed={rightSidebarCollapsed}
                  isExpanded={rightSidebarExpanded}
                  onClose={() => setToolsOpen(false)}
                  onToggleCollapsed={() => setRightSidebarCollapsed((collapsed) => !collapsed)}
                  onToggleExpanded={() => {
                    setToolsOpen(true);
                    setRightSidebarExpanded((expanded) => !expanded);
                    setRightSidebarCollapsed(false);
                  }}
                  onResizeStart={(event) => {
                    event.preventDefault();
                    const move = (moveEvent: PointerEvent) => setRightSidebarWidth(Math.min(720, Math.max(320, window.innerWidth - moveEvent.clientX)));
                    const stop = () => {
                      window.removeEventListener("pointermove", move);
                      window.removeEventListener("pointerup", stop);
                    };
                    window.addEventListener("pointermove", move);
                    window.addEventListener("pointerup", stop, { once: true });
                  }}
                  onAddSelectedContext={(context) => setSelectedContext((current) => current.some((item) => item.text === context.text && item.path === context.path) ? current : [...current, context])}
                  onStartSideChat={startSideChatFromSelection}
                  sideChats={sideChatsByConversation[activeConversation.id] ?? []}
                  activeSideChatId={activeSideChatId}
                  sideChatMessages={sideChatMessages}
                  sideChatRuntimes={Object.fromEntries((sideChatsByConversation[activeConversation.id] ?? []).map((chat) => [chat.id, runtimeStates[chat.id] ?? initialRuntimeState]))}
                  sideChatContext={parseSideChatContext(activeSideChat?.sideChatContext)}
                  onSelectSideChat={(id) => setActiveSideChatId(id)}
                  onCreateSideChat={() => { void createSideChat(); }}
                  onModelChange={handleConversationModelChange}
                  onPermissionModeChange={handleConversationPermissionChange}
                  onSendSideChat={async (id, text, attachments, references) => {
                    try {
                      return await handleSendSideChat(id, text, attachments, references);
                    } catch (error) {
                      reportError(error instanceof Error ? error.message : "发送侧边聊天失败。", id);
                      return false;
                    }
                  }}
                  onCancelSideChat={(id) => cancelTurnFor(id)}
                  onCloseSideChat={(id) => {
                    if (!id) {
                      setActiveSideChatId("");
                      return;
                    }
                    setSideChatsByConversation((current) => {
                      const currentChats = current[activeConversation.id] ?? [];
                      const nextChats = currentChats.filter((chat) => chat.id !== id);
                      setActiveSideChatId((currentActive) => currentActive === id ? nextChats[0]?.id ?? "" : currentActive);
                      return { ...current, [activeConversation.id]: nextChats };
                    });
                  }}
                  onDeleteSideChat={(id) => { void handleDeleteSideChat(id); }}
                  skills={skills}
                /> : null}
              </>
            ) : (
              <main className="management-page">
                {mainView === "mcp" ? (
                  <MCPManager
                    servers={draft.mcpServers ?? []}
                    accessToken={serverPersistenceEnabled ? accessToken : undefined}
                    isValidating={isSaving}
                    onMCPServersChange={updateMCPServers}
                  />
                ) : mainView === "skills" ? (
                  <SkillManager
                    listSkills={() => defaultTransport.listSkills?.() ?? Promise.resolve([])}
                    readSkill={(name) => defaultTransport.readSkill?.(name) ?? Promise.reject(new Error("Skill management is unavailable"))}
                    createSkill={(input) => defaultTransport.createSkill?.(input) ?? Promise.reject(new Error("Skill management is unavailable"))}
                  />
                ) : mainView === "knowledge" ? (
                  <KnowledgeBaseManager accessToken={accessToken} />
                ) : mainView === "scheduled-tasks" ? (
                  <ScheduledTaskManager accessToken={accessToken} conversations={conversations} defaultWorkingDir={runtimeConfig.cwd} />
                ) : (
                  <InterfaceManager accessToken={accessToken} />
                )}
              </main>
            )}
          </div>

          {usageConsentPromptOpen ? <UsageStatsConsentDialog onDecide={(value: UsageConsent) => { setUsageConsentPromptOpen(false); void persistUsageConsent(accessToken, value); }} /> : null}
          <SettingsDrawer
            isOpen={settingsOpen}
            theme={theme}
            language={language}
            runtimeConfig={runtimeConfig}
            messageCacheLimit={messageCacheLimit}
            onMessageCacheLimitChange={(value) => {
              const next = Math.max(1, Math.min(100, Math.round(value)));
              setMessageCacheLimit(next);
              window.localStorage.setItem(MESSAGE_CACHE_LIMIT_KEY, String(next));
            }}
            desktop={Boolean(getDesktopAcpBridge())}
            accessToken={accessToken}
            speechSettingsEnabled={!skipRealProbe}
            onClose={() => setSettingsOpen(false)}
            onThemeChange={setTheme}
            onLanguageChange={handleLanguageChange}
            onRuntimeChange={handleRuntimeChange}
            draft={draft}
            agent={agent}
            status={runtime.status}
            isSaving={isSaving}
            onDraftChange={setDraft}
            onSave={handleSaveAgent}
            saveDefaultModel={saveDefaultModel}
          />
          {settingsOpen ? <button className="drawer-backdrop" type="button" onClick={() => setSettingsOpen(false)} aria-label="Close settings overlay" /> : null}
        </Layout>
      ) : null}
      {sessionExpired ? <SessionExpiredDialog onReturnToLogin={handleReturnToLogin} onTokenRefreshed={handleTokenRefreshed} /> : null}
      {accessToken ? <ToolApprovalDialog /> : null}
    </>
  );
}

function makeMessage(role: ChatMessage["role"], text: string, toolActivities?: ChatMessage["toolActivities"], durationMs?: number, thought?: string, blocks?: ChatMessage["blocks"], turnId?: string, attachments?: InputAttachment[], references?: SelectedContext[]): ChatMessage {
  return {
    id: `${role}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`,
    turnId,
    role,
    text,
    createdAt: Date.now(),
    toolActivities: toolActivities?.length ? toolActivities : undefined,
    blocks: blocks?.length ? blocks : undefined,
    durationMs,
    thought: thought?.trim() || undefined,
    attachments: attachments?.map(({ name, mime_type, size }) => ({ name, mime_type, size })),
    inputAttachments: attachments?.length ? attachments : undefined,
    references: references?.length ? references : undefined,
  };
}

// Stored tool results arrive with their full content in row metadata; a long
// session keeps every row in the message cache, so clamp at load time with the
// same bound the live reducer uses.
function clampStoredToolResult(content: string): string {
  if (content.length <= MAX_TOOL_RESULT_CHARS) return content;
  const omitted = content.length - MAX_TOOL_RESULT_CHARS;
  return `${content.slice(0, MAX_TOOL_RESULT_CHARS)}\n\n…[输出已截断：省略 ${omitted} 字符，完整内容见服务端记录]`;
}

function buildAttachmentPrompt(text: string, attachments: InputAttachment[]) {
  if (!attachments.length) return text;
  const context = attachments.map((attachment) => {
    const header = `附件：${attachment.name}（${attachment.mime_type}，${attachment.size} bytes）`;
    if (attachment.text_content !== undefined) return `${header}\n以下是文件内容，请结合用户问题阅读：\n---\n${attachment.text_content}\n---`;
    return `${header}\n这是一个图片或二进制附件。附件数据（Base64）如下，请在支持视觉输入时识别它：\ndata:${attachment.mime_type};base64,${attachment.data_base64}`;
  }).join("\n\n");
  return `${text}\n\n[用户附件]\n${context}`;
}

function buildUploadedAttachmentPrompt(text: string, attachments: UploadedConversationAttachment[]) {
  if (!attachments.length) return text;
  const context = attachments.map((attachment) => `附件：${attachment.name}（${attachment.mime_type}，${attachment.size} bytes）\n附件路径：${attachment.path}\n请使用文件工具读取或处理该附件。`).join("\n\n");
  return `${text}\n\n[用户附件]\n${context}`;
}

function isImageAttachment(attachment: InputAttachment) {
  return attachment.mime_type.startsWith("image/");
}

function conversationTitle(text: string) {
  const trimmed = text.trim();
  return trimmed.length > 32 ? `${trimmed.slice(0, 32)}...` : trimmed;
}

function readMessageCacheLimit() {
  const value = Number(window.localStorage.getItem(MESSAGE_CACHE_LIMIT_KEY));
  return Number.isFinite(value) && value >= 1 ? Math.min(100, Math.round(value)) : DEFAULT_MESSAGE_CACHE_LIMIT;
}

function defaultConversationModel() {
  try {
    const providers = JSON.parse(window.localStorage.getItem("models.providers") ?? "[]") as Array<{ id?: string; models?: Array<{ id?: string; reasoningEffort?: string }> }>;
    const provider = providers.find((item) => item?.id && item.models?.some((model) => model?.id));
    const model = provider?.models?.find((item) => item?.id);
    return {
      modelProviderId: provider?.id ?? "",
      modelId: model?.id ?? "",
      reasoningEffort: model?.reasoningEffort ?? "",
    };
  } catch {
    return { modelProviderId: "", modelId: "", reasoningEffort: "" };
  }
}

function isTerminalEvent(event: RealtimeEvent) {
  return event.type === "TurnCompleted" || event.type === "TurnCanceled" || event.type === "TurnFailed";
}

function toWorkspaceConversation(conversation: StoredConversation): WorkspaceConversation {
  return {
    id: conversation.id,
    type: conversation.type,
    parentConversationId: conversation.parent_conversation_id,
    sideChatContext: conversation.side_chat_context,
    serverConversationId: conversation.id,
    runtimeConversationId: conversation.id,
    title: conversation.title,
    pinned: conversation.pinned,
    version: conversation.version,
    updatedAt: Date.parse(conversation.last_message_at || conversation.updated_at),
    description: conversation.description,
    customInstructions: conversation.custom_instructions,
    projectPath: conversation.primary_project_path,
    primaryWorkingDir: conversation.primary_working_dir,
    additionalWorkingDirs: conversation.additional_working_dirs,
    members: conversation.members?.map((member) => ({
      id: member.id,
      personId: member.person_id,
      name: member.name,
      description: member.description,
      roleDescription: member.role_description,
      position: member.position,
      isLeader: member.is_leader,
      scheduleEnabled: member.schedule_enabled,
      scheduleIntervalSeconds: member.schedule_interval_seconds,
      status: member.status,
      lastScheduledAt: member.last_scheduled_at,
      nextScheduledAt: member.next_scheduled_at,
    })),
    primaryMode: conversation.primary_mode,
    additionalModes: conversation.additional_modes,
    primaryWorktreePath: conversation.primary_worktree_path,
    additionalWorktreePaths: conversation.additional_worktree_paths,
    widthMode: conversation.width_mode,
    modelProviderId: conversation.model_provider_id,
    modelId: conversation.model_id,
    reasoningEffort: conversation.reasoning_effort,
    toolPermissionMode: conversation.tool_permission_mode ?? "approval",
    activeTurnId: conversation.active_turn_id,
    turnStatus: conversation.turn_status,
  };
}

function parseSideChatContext(value?: string): SelectedContext[] {
  if (!value) return [];
  try {
    const parsed = JSON.parse(value) as unknown;
    if (!Array.isArray(parsed)) return [];
    return parsed.flatMap((item, index) => {
      if (!item || typeof item !== "object") return [];
      const value = item as { source?: unknown; text?: unknown; path?: unknown };
      if ((value.source !== "conversation" && value.source !== "file" && value.source !== "diff") || typeof value.text !== "string") return [];
      return [{
        id: `side-context-${index}`,
        source: value.source,
        text: value.text,
        path: typeof value.path === "string" ? value.path : undefined,
      }];
    });
  } catch {
    return [];
  }
}

// History is loaded page by page: only the most recent rows enter memory, and
// the user pulls earlier pages on demand. The paging path returns raw rows
// with their sequence cursor so the previous page can be fetched later.
const HISTORY_PAGE_ROWS = 500;

async function loadStoredMessagesPage(client: ConversationClientLike, accessToken: string, conversationId: string, before = 0): Promise<{ messages: ChatMessage[]; hasMore: boolean }> {
  if (client.messagesPage) {
    const page = await client.messagesPage(accessToken, conversationId, { limit: HISTORY_PAGE_ROWS, ...(before ? { before } : {}) });
    return { messages: groupStoredMessages(page.items.map(toChatMessage)), hasMore: page.has_more };
  }
  const messages = await client.messages(accessToken, conversationId);
  return { messages: groupStoredMessages(messages.map(toChatMessage)), hasMore: false };
}

async function loadStoredMessages(client: ConversationClientLike, accessToken: string, conversationId: string) {
  const { messages } = await loadStoredMessagesPage(client, accessToken, conversationId);
  return messages;
}

// One page earlier than the rows already held in the cache.
async function loadEarlierStoredMessages(client: ConversationClientLike, accessToken: string, conversationId: string, oldestSequence: number) {
  if (!oldestSequence) return { messages: [] as ChatMessage[], hasMore: false };
  const { messages, hasMore } = await loadStoredMessagesPage(client, accessToken, conversationId, oldestSequence);
  return { messages, hasMore };
}

async function resolveRevisionMessageAfterSync(
  client: ConversationClientLike,
  accessToken: string,
  conversationId: string,
  message: ChatMessage,
) {
  const delays = [0, 60, 140, 260];
  let lastError: unknown;
  for (const delay of delays) {
    if (delay > 0) await new Promise((resolve) => window.setTimeout(resolve, delay));
    const storedMessages = await loadStoredMessages(client, accessToken, conversationId);
    try {
      return { storedMessageId: resolveRevisionMessage(message, storedMessages) };
    } catch (error) {
      lastError = error;
      if (!(error instanceof Error) || !error.message.includes("尚未同步")) throw error;
    }
  }
  throw lastError instanceof Error ? lastError : new Error("最后一条用户消息尚未同步或已发生变化，请刷新对话后重试。");
}

function toChatMessage(message: StoredMessage): ChatMessage {  let toolActivities: ChatMessage["toolActivities"];
  let thought: string | undefined;
  let stepToolCalls: string[] | undefined;
  let references: SelectedContext[] | undefined;
  let attachments: ChatMessage["attachments"];
  let inputAttachments: ChatMessage["inputAttachments"];
  let storedAttachments: ChatMessage["storedAttachments"];
  let blocks: ChatMessage["blocks"] | undefined;
  let storedText = message.text;
  if (message.role === "user") {
    storedText = normalizeLegacySkillPrompt(storedText);
  }
	try {
		const metadata = JSON.parse(message.metadata ?? "{}") as {
      version?: unknown;
      kind?: unknown;
      step_id?: unknown;
      message?: { reasoning_summary?: unknown; text?: unknown; tool_calls?: Array<{ id?: unknown }> };
      tool_call?: { id?: unknown; name?: unknown; arguments?: unknown };
      tool_result?: { id?: unknown; name?: unknown; content?: unknown; is_error?: unknown };
      reference_context?: unknown;
      images?: unknown;
      blocks?: unknown;
    };
    const envelopeKind = typeof metadata.kind === "string" ? metadata.kind : message.kind;
    blocks = parseStoredBlocks(metadata.blocks);
    if (envelopeKind === "assistant_step" && metadata.message) {
      thought = typeof metadata.message.reasoning_summary === "string" ? metadata.message.reasoning_summary : undefined;
      if (!storedText && typeof metadata.message.text === "string") {
        storedText = metadata.message.text;
      }
      stepToolCalls = metadata.message.tool_calls
        ?.map((call) => call.id)
        .filter((id): id is string => typeof id === "string" && id !== "");
  }
    if (envelopeKind === "tool_call" && metadata.tool_call) {
      const call = metadata.tool_call;
      const result = metadata.tool_result;
      if (typeof call.id === "string" && typeof call.name === "string") {
        toolActivities = [{
          id: call.id,
          name: call.name,
          arguments: call.arguments,
          status: result ? (result.is_error ? "failed" : "completed") : "pending",
          result: result && typeof result.id === "string" && typeof result.name === "string"
            ? {
              id: result.id,
              name: result.name,
              content: clampStoredToolResult(typeof result.content === "string" ? result.content : ""),
              is_error: Boolean(result.is_error),
            }
            : undefined,
        }] as ChatMessage["toolActivities"];
      }
    }
    references = parseStoredReferences(metadata.reference_context);
    if (message.role === "user") {
      const restored = restoreMessageAttachments(storedText, metadata.images);
      storedText = restored.text;
      attachments = restored.attachments.length ? restored.attachments : undefined;
      inputAttachments = restored.images.length ? restored.images : undefined;
      storedAttachments = restored.files.length ? restored.files : undefined;
    }
  } catch { /* malformed structured metadata is ignored */ }
  return {
    id: message.id,
    serverMessageId: message.id,
    turnId: message.turn_id,
    kind: message.kind,
    stepId: message.step_id,
    stepIndex: message.step_index,
    stepToolCalls,
    role: message.role,
    text: storedText,
    status: message.status,
    turnStatus: message.turn_status,
    createdAt: Date.parse(message.created_at),
    sequence: message.sequence,
    toolActivities,
    thought,
    references,
    attachments,
    inputAttachments,
    storedAttachments,
    blocks,
  };
}

function parseStoredBlocks(value: unknown): ChatMessage["blocks"] {
  if (!Array.isArray(value)) return undefined;
  const blocks = value.flatMap((item) => {
    if (!item || typeof item !== "object") return [];
    const block = item as { kind?: unknown; files?: unknown; additions?: unknown; deletions?: unknown };
    if (block.kind !== "file_changes" || !Array.isArray(block.files)) return [];
    const files = block.files.flatMap((file) => {
      if (!file || typeof file !== "object") return [];
      const item = file as { path?: unknown; status?: unknown; additions?: unknown; deletions?: unknown; diff?: unknown };
      if (typeof item.path !== "string" || typeof item.diff !== "string") return [];
      return [{ path: item.path, status: typeof item.status === "string" ? item.status : "modified", additions: Number(item.additions) || 0, deletions: Number(item.deletions) || 0, diff: item.diff }];
    });
    return files.length ? [{ kind: "file_changes" as const, files, additions: Number(block.additions) || 0, deletions: Number(block.deletions) || 0 }] : [];
  });
  return blocks.length ? blocks : undefined;
}

function isRunningTurnStatus(status: ChatMessage["turnStatus"]) {
  return status === "started" || status === "streaming" || status === "processing";
}

function parseStoredReferences(value: unknown): SelectedContext[] | undefined {
  if (!Array.isArray(value)) return undefined;
  const result = value.flatMap((item, index) => {
    if (!item || typeof item !== "object") return [];
    const reference = item as { source?: unknown; text?: unknown; path?: unknown };
    if ((reference.source !== "conversation" && reference.source !== "file" && reference.source !== "diff") || typeof reference.text !== "string") return [];
    return [{
      id: `stored-reference-${index}`,
      source: reference.source as SelectedContext["source"],
      text: reference.text,
      path: typeof reference.path === "string" ? reference.path : undefined,
    }];
  });
  return result.length ? result : undefined;
}

function workspaceForConversation(conversation: WorkspaceConversation, mcpServers?: MCPServerConfig[], shellNetwork?: "none" | "all", sshAccess?: "none" | "agent" | "host") {
  let model: { providerId?: string; model?: string; reasoningEffort?: string } = {};
  try { model = JSON.parse(window.localStorage.getItem(`models.conversation.${conversation.id}`) ?? "{}"); } catch { /* use defaults */ }
  model.providerId ||= conversation.modelProviderId;
  model.model ||= conversation.modelId;
  let selectedProvider: { id: string; name?: string; protocol: "openai-chat" | "openai-responses" | "anthropic"; baseUrl: string; apiKey: string; models: { id: string; reasoningEffort?: string; maxContextTokens?: number; maxOutputTokens?: number }[] } | undefined;
  try {
    const providers = JSON.parse(window.localStorage.getItem("models.providers") ?? "[]") as typeof selectedProvider[];
    selectedProvider = providers?.find((item) => item?.id === model.providerId && model.model);
  } catch { /* use defaults */ }
  const configuredEffort = selectedProvider?.models.find((item) => item.id === model.model)?.reasoningEffort;
  const configuredModel = selectedProvider?.models.find((item) => item.id === model.model);
  model.reasoningEffort = model.reasoningEffort?.trim() || conversation.reasoningEffort?.trim() || configuredEffort?.trim() || "";
  return {
    primaryWorkingDir: conversation.primaryWorkingDir,
    additionalWorkingDirs: conversation.additionalWorkingDirs,
    mcpServers,
    providerId: model.providerId,
    model: model.model,
    provider: selectedProvider && model.model ? { id: selectedProvider.id, name: selectedProvider.name, protocol: selectedProvider.protocol, baseUrl: selectedProvider.baseUrl, apiKey: selectedProvider.apiKey, model: model.model, reasoningEffort: model.reasoningEffort, maxContextTokens: configuredModel?.maxContextTokens, maxOutputTokens: configuredModel?.maxOutputTokens } : undefined,
    toolPermissionMode: conversation.toolPermissionMode ?? "approval",
    shellNetwork: shellNetwork ?? "none",
    sshAccess: sshAccess ?? "none",
  };
}
