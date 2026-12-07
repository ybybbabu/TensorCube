import "@testing-library/jest-dom/vitest";
import { act, cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { StrictMode } from "react";
import { afterEach, test, expect, vi } from "vitest";
import App from "../App";
import { VoiceAgentClient } from "../client/VoiceAgentClient";
import type {
  AudioChunkPayload,
  AgentConfig,
  DraftAgentConfig,
  RealtimeEvent,
  TurnRequest,
  TurnHandle,
  VoiceAgentTransport,
} from "../client/contracts";
import type { AudioRecorderLike } from "../client/audioRecorder";
import type {
  ConversationClientLike,
  PersonRecord,
  StoredConversation,
  StoredMessage,
} from "../client/conversationClient";

afterEach(() => {
  cleanup();
  window.localStorage.clear();
  vi.unstubAllGlobals();
});

const fakeLogin = async () => "test_access_token";

test("the composer responds to speech status pushed by the product socket", async () => {
  window.localStorage.setItem("session.access-token", "stored_access_token");
  const fetch = vi.fn(async (url: string) => {
    if (url.endsWith("/auth/config")) return Response.json({ enabled: true });
    if (url.endsWith("/v1/preferences")) return Response.json({ language: "en" });
    return Response.json([]);
  });
  vi.stubGlobal("fetch", fetch);
  const sockets: SpeechStateSocket[] = [];
  class SpeechStateSocket {
    static readonly OPEN = 1;
    readyState = SpeechStateSocket.OPEN;
    onmessage?: (event: { data: string }) => void;
    constructor() { sockets.push(this); }
    close() { this.readyState = 3; }
  }
  vi.stubGlobal("WebSocket", SpeechStateSocket);

  render(<App connectionProbe={async () => undefined} conversationClient={new FakeConversationClient()} />);
  await screen.findByLabelText("Text message");
  expect(sockets).toHaveLength(1);

  const publish = (enabled: boolean, ready: boolean) => act(() => {
    sockets[0].onmessage?.({ data: JSON.stringify({
      id: "speech", type: "SpeechAvailabilityChanged", created_at: new Date().toISOString(),
      payload: { asr: { enabled, ready, checking: false }, tts: { enabled: true, ready: true, checking: false } },
    }) });
  });
  publish(false, false);
  expect(screen.queryByRole("button", { name: "Start recording" })).not.toBeInTheDocument();
  publish(true, false);
  expect(screen.getByRole("button", { name: "Speech input unavailable" })).toBeDisabled();
  publish(true, true);
  expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled();
  publish(false, false);
  expect(screen.queryByRole("button", { name: "Start recording" })).not.toBeInTheDocument();
  expect(fetch.mock.calls.some(([url]) => url.endsWith("/v1/capabilities"))).toBe(false);
});

async function renderLoggedInApp(
  props: Omit<NonNullable<Parameters<typeof App>[0]>, "login"> = {},
) {
  const user = userEvent.setup();
  render(
    <App
      {...props}
      conversationClient={props.conversationClient ?? new FakeConversationClient()}
      login={fakeLogin}
    />,
  );

  await user.type(screen.getByLabelText("Account"), "admin");
  await user.type(screen.getByLabelText("Password"), "123456");
  await user.click(screen.getByRole("button", { name: "Log in" }));
  await screen.findByText("Realtime agent control room");
  await screen.findByRole("button", { name: "Pin Persisted conversation" });
  await user.click(screen.getByRole("button", { name: "Settings" }));

  return user;
}

test("requires login before showing the workbench", () => {
  render(<App login={fakeLogin} />);

  expect(screen.getByRole("heading", { name: "Agent login" })).toBeInTheDocument();
  expect(screen.getByLabelText("Account")).toBeInTheDocument();
  expect(screen.getByLabelText("Password")).toBeInTheDocument();
  expect(
    screen.queryByText("Realtime agent control room"),
  ).not.toBeInTheDocument();
});

test("applies the default theme to the login page", async () => {
  render(<App login={fakeLogin} />);

  await waitFor(() => {
    expect(document.documentElement).toHaveAttribute("data-theme", "blue-purple");
  });
  expect(screen.queryByRole("radio", { name: "蓝紫色" })).not.toBeInTheDocument();
  expect(window.localStorage.getItem("preferences.theme")).toBe("blue-purple");
});

test("keeps theme controls off the login page", async () => {
  render(<App login={fakeLogin} />);

  expect(screen.queryByRole("radio")).not.toBeInTheDocument();
  expect(document.documentElement).toHaveAttribute("data-theme", "blue-purple");
});

test("restores the theme and changes it from settings", async () => {
  window.localStorage.setItem("preferences.theme", "blue-yellow");
  const user = await renderLoggedInApp();

  expect(document.documentElement).toHaveAttribute("data-theme", "blue-purple");
  await user.click(screen.getByRole("tab", { name: "Appearance" }));
  await user.click(screen.getByRole("radio", { name: "淡蓝色" }));

  expect(document.documentElement).toHaveAttribute("data-theme", "light-blue");
  expect(window.localStorage.getItem("preferences.theme")).toBe("light-blue");
});

test("logs out and clears the stored access token", async () => {
  const user = userEvent.setup();
  render(<App login={fakeLogin} />);

  await user.type(screen.getByLabelText("Account"), "admin");
  await user.type(screen.getByLabelText("Password"), "123456");
  await user.click(screen.getByRole("button", { name: "Log in" }));
  await screen.findByText("Realtime agent control room");

  await user.click(screen.getByRole("button", { name: "Log out" }));

  expect(await screen.findByRole("heading", { name: "Agent login" })).toBeInTheDocument();
  expect(window.localStorage.getItem("session.access-token")).toBeNull();
});

test("persists access token after login", async () => {
  const user = userEvent.setup();
  render(<App login={fakeLogin} />);

  await user.type(screen.getByLabelText("Account"), "admin");
  await user.type(screen.getByLabelText("Password"), "123456");
  await user.click(screen.getByRole("button", { name: "Log in" }));

  await screen.findByText("Realtime agent control room");
  expect(window.localStorage.getItem("session.access-token")).toBe(
    "test_access_token",
  );
});

test("restores authenticated workbench from stored access token", async () => {
  window.localStorage.setItem("session.access-token", "stored_access_token");

  render(<App login={fakeLogin} />);

  expect(await screen.findByText("Realtime agent control room")).toBeInTheDocument();
  expect(
    screen.queryByRole("heading", { name: "Agent login" }),
  ).not.toBeInTheDocument();
});

test("checks the backend before showing Ready while enabling the empty composer", async () => {
  window.localStorage.setItem("session.access-token", "stored_access_token");
  let finishProbe: (() => void) | undefined;
  const connectionProbe = vi.fn(() => new Promise<void>((resolve) => {
    finishProbe = resolve;
  }));

  render(<App login={fakeLogin} connectionProbe={connectionProbe} />);

  const composer = await screen.findByLabelText("Text message");
  expect(screen.getByRole("status")).toHaveTextContent("Checking connection");
  expect(screen.getByRole("status")).toHaveAttribute("data-state", "busy");
  expect(composer).toBeDisabled();
  expect(screen.getByRole("button", { name: "Send message" })).toBeDisabled();

  finishProbe?.();

  await waitFor(() => {
    expect(screen.getByRole("status")).toHaveTextContent("Ready");
  });
  expect(screen.getByRole("status")).toHaveAttribute("data-state", "ready");
  expect(composer).toBeEnabled();
});

test("shows an offline state and keeps the composer disabled when the backend is unavailable", async () => {
  window.localStorage.setItem("session.access-token", "stored_access_token");
  const connectionProbe = vi.fn(async () => {
    throw new Error("connection refused");
  });

  render(<App login={fakeLogin} connectionProbe={connectionProbe} />);

  const status = await screen.findByRole("status");
  await waitFor(() => expect(status).toHaveTextContent("Runtime offline"));
  expect(status).toHaveAttribute("data-state", "error");
  expect(screen.getByLabelText("Text message")).toBeDisabled();
  expect(screen.getByRole("button", { name: "Send message" })).toBeDisabled();
});

test("renders the conversation-first workbench and primary navigation", async () => {
  await renderLoggedInApp({
    client: new VoiceAgentClient(new StreamingTurnTransport()),
    recorderFactory: () => new FakeRecorder(),
  });

  const conversation = screen.getByLabelText("Agent conversation");

  expect(screen.getByRole("heading", { name: "Agent config" })).toBeInTheDocument();
  expect(within(conversation).getByLabelText("Text message")).toBeInTheDocument();
  expect(screen.getByLabelText("Conversations")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Interface management" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Scheduled tasks" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "MCP management" })).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Skill management" })).toBeInTheDocument();
  expect(screen.getAllByText("Persisted conversation")).not.toHaveLength(0);
});

test("pins a conversation and moves it into the pinned group", async () => {
  const user = await renderLoggedInApp();

  await user.click(screen.getByRole("button", { name: "Pin Persisted conversation" }));

  expect(screen.getByLabelText("Pinned conversations")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Unpin Persisted conversation" })).toBeInTheDocument();
});

test("keeps conversation setup as a draft until the first message", async () => {
  const conversationClient = new ConversationCreationClient();
  const transport = new StreamingTurnTransport();
  const user = await renderLoggedInApp({
    client: new VoiceAgentClient(transport),
    conversationClient,
  });

  stubDirectoryBrowser();
  await user.click(screen.getByRole("button", { name: /^New conversation$/ }));
  const conversation = screen.getByLabelText("Agent conversation");
  await user.click(within(conversation).getByRole("button", { name: "选择主目录" }));
  const pathInput = await screen.findByRole("textbox", { name: "选择主目录 path" });
  await user.clear(pathInput);
  await user.type(pathInput, "/tmp");
  await user.keyboard("{Enter}");
  expect(screen.queryByRole("button", { name: "Use path" })).not.toBeInTheDocument();
  await user.click(await screen.findByRole("button", { name: "Select tmp" }));
  await user.click(within(conversation).getByRole("checkbox", { name: "Worktree" }));
  await user.click(within(conversation).getByRole("button", { name: "Tool permission mode" }));
  await user.click(within(conversation).getByRole("menuitemradio", { name: /完全权限/ }));
  expect(within(conversation).getByRole("button", { name: "Tool permission mode" })).toHaveTextContent("完全权限");

  expect(conversationClient.createdConversation).toBeNull();

  const composer = screen.getByLabelText("Text message");
  await user.type(composer, "开始规划");
  await user.click(screen.getByRole("button", { name: "Send message" }));

  await waitFor(() => expect(conversationClient.createdConversation).toMatchObject({
    primaryMode: "worktree",
    toolPermissionMode: "full_access",
  }));
  expect(transport.requests[0]).toMatchObject({ toolPermissionMode: "full_access" });
});

test("sends the first message through the newly created persisted conversation", async () => {
  const conversationClient = new ConversationCreationClient();
  const transport = new StreamingTurnTransport();
  const user = await renderLoggedInApp({
    client: new VoiceAgentClient(transport),
    conversationClient,
  });

  await screen.findAllByText("Persisted conversation");
  stubDirectoryBrowser();
  await user.click(screen.getByRole("button", { name: /^New conversation$/ }));
  const conversation = screen.getByLabelText("Agent conversation");
  await user.click(within(conversation).getByRole("button", { name: "选择主目录" }));
  await user.click(await screen.findByRole("button", { name: "Select tmp" }));
  expect(conversationClient.createdConversation).toBeNull();

  const composer = screen.getByLabelText("Text message");
  await user.type(composer, "你现在能使用哪些tool?");
  await user.click(screen.getByRole("button", { name: "Send message" }));

  await waitFor(() => expect(conversationClient.createdConversation).not.toBeNull());
  await waitFor(() => expect(transport.requests).toHaveLength(1));
  expect(transport.requests[0]?.conversationId).toBe("conv_created");
  expect(screen.getByText("你现在能使用哪些tool?")).toBeInTheDocument();
});

test("keeps focus in an MCP name field while editing", async () => {
  const user = await renderLoggedInApp();

  await user.click(screen.getByRole("button", { name: "Close settings" }));
  await user.click(screen.getByRole("button", { name: "MCP management" }));
  await user.click(screen.getByRole("button", { name: "Add MCP server" }));
  const name = screen.getByLabelText("MCP server 1 name");
  await user.type(name, "filesystem");

  expect(name).toHaveValue("filesystem");
  expect(name).toHaveFocus();
});

test("keeps trailing spaces while editing MCP arguments and parses them on save", async () => {
  const user = await renderLoggedInApp({
    client: new VoiceAgentClient(new StreamingTurnTransport()),
  });

  await user.click(screen.getByRole("button", { name: "Close settings" }));
  await user.click(screen.getByRole("button", { name: "MCP management" }));
  await user.click(screen.getByRole("button", { name: "Add MCP server" }));
  const dialog = screen.getByRole("dialog", { name: "MCP server 1" });
  await user.type(within(dialog).getByLabelText("MCP server 1 name"), "chrome-devtools");
  await user.type(within(dialog).getByLabelText("MCP server 1 command"), "npx");
  const args = within(dialog).getByLabelText("MCP server 1 arguments");
  await user.type(args, "-y chrome-devtools-mcp@latest ");

  expect(args).toHaveValue("-y chrome-devtools-mcp@latest ");
  await user.click(within(dialog).getByRole("button", { name: "Save MCP" }));

  const summary = document.querySelector(".mcp-server-summary code");
  expect(summary).not.toBeNull();
  expect(summary?.textContent).toContain("npx -y chrome-devtools-mcp@latest");
});

test("edits MCP details in a dialog and toggles its switch from the compact list", async () => {
  const user = await renderLoggedInApp({ client: new VoiceAgentClient(new StreamingTurnTransport()) });

  await user.click(screen.getByRole("button", { name: "Close settings" }));
  await user.click(screen.getByRole("button", { name: "MCP management" }));
  await user.click(screen.getByRole("button", { name: "Add MCP server" }));
  const dialog = screen.getByRole("dialog", { name: "MCP server 1" });
  await user.type(within(dialog).getByLabelText("MCP server 1 name"), "filesystem");
  await user.type(within(dialog).getByLabelText("MCP server 1 command"), "npx");
  await user.click(within(dialog).getByRole("button", { name: "Save MCP" }));

  expect(screen.queryByRole("dialog", { name: "MCP server 1" })).not.toBeInTheDocument();
  expect(screen.getByText("filesystem")).toBeInTheDocument();
  const toggle = screen.getByRole("switch", { name: "Disable filesystem" });
  expect(toggle).toHaveAttribute("aria-checked", "true");
  await user.click(toggle);
  expect(await screen.findByRole("switch", { name: "Enable filesystem" })).toHaveAttribute("aria-checked", "false");
  expect(screen.queryByLabelText("MCP server 1 command")).not.toBeInTheDocument();
});

test("renames a conversation through the application dialog", async () => {
  const user = await renderLoggedInApp();

  await user.click(screen.getByRole("button", { name: "Rename Persisted conversation" }));
  const title = screen.getByRole("dialog", { name: "Rename conversation" });
  await user.clear(within(title).getByLabelText("Conversation title"));
  await user.type(within(title).getByLabelText("Conversation title"), "Project review");
  await user.click(within(title).getByRole("button", { name: "Save" }));

  expect(screen.queryByRole("dialog", { name: "Rename conversation" })).not.toBeInTheDocument();
  expect(screen.getAllByText("Project review")).not.toHaveLength(0);
});

test("loads persisted conversations and history and saves pin changes", async () => {
  const conversationClient = new FakeConversationClient();
  const user = await renderLoggedInApp({
    client: new VoiceAgentClient(new StreamingTurnTransport()),
    conversationClient,
  });

  expect(await screen.findAllByText("Persisted conversation")).toHaveLength(2);
  expect(await screen.findAllByText("Saved answer")).toHaveLength(2);
  await user.click(screen.getByRole("button", { name: "Pin Persisted conversation" }));

  await waitFor(() => expect(conversationClient.updates).toEqual([
    { conversationId: "conv_saved", pinned: true, version: 1 },
  ]));
  expect(screen.getByLabelText("Pinned conversations")).toBeInTheDocument();
});

test("persists an edited conversation title across application reload", async () => {
  const conversationClient = new FakeConversationClient();
  const user = await renderLoggedInApp({
    client: new VoiceAgentClient(new StreamingTurnTransport()),
    conversationClient,
  });

  await screen.findAllByText("Persisted conversation");
  await user.click(screen.getByRole("button", { name: "Rename Persisted conversation" }));
  const dialog = screen.getByRole("dialog", { name: "Rename conversation" });
  await user.clear(within(dialog).getByLabelText("Conversation title"));
  await user.type(within(dialog).getByLabelText("Conversation title"), "Saved renamed conversation");
  await user.click(within(dialog).getByRole("button", { name: "Save" }));

  await waitFor(() => expect(conversationClient.updates).toContainEqual({
    conversationId: "conv_saved",
    title: "Saved renamed conversation",
    version: 1,
  }));
  expect((await conversationClient.list("test_access_token"))[0].title).toBe("Saved renamed conversation");
});

test("deletes a persisted conversation through the confirmation dialog", async () => {
  const conversationClient = new FakeConversationClient();
  const user = await renderLoggedInApp({
    client: new VoiceAgentClient(new StreamingTurnTransport()),
    conversationClient,
  });

  await screen.findAllByText("Persisted conversation");
  await user.click(screen.getByRole("button", { name: "Delete Persisted conversation" }));
  const dialog = screen.getByRole("dialog", { name: "Delete conversation" });
  await user.click(within(dialog).getByRole("button", { name: "Delete" }));

  await waitFor(() => expect(conversationClient.removals).toEqual([
    { conversationId: "conv_saved", version: 1 },
  ]));
  expect(screen.queryByText("Persisted conversation")).not.toBeInTheDocument();
});

test("shows the active conversation workspace in its details popover", async () => {
  const user = await renderLoggedInApp();

  await user.click(screen.getByRole("button", { name: "Conversation details" }));

  const details = screen.getByRole("dialog", { name: "Conversation details" });
  expect(within(details).getByText("conv_saved")).toBeInTheDocument();
  expect(within(details).getByText("Not set")).toBeInTheDocument();
});

test("restores a collapsed tools workspace from the conversation header", async () => {
  const user = await renderLoggedInApp();

  await user.click(screen.getByRole("button", { name: "Show tools" }));
  await user.click(screen.getByRole("button", { name: "Collapse tools" }));

  expect(screen.getByLabelText("Tools")).toHaveAttribute("data-collapsed", "true");
  const expand = screen.getAllByRole("button", { name: "Show tools" })
    .find((button) => button.classList.contains("conversation-tools-float"));
  expect(expand).toBeDefined();
  await user.click(expand!);
  expect(screen.getByLabelText("Tools")).toHaveAttribute("data-collapsed", "false");
  expect(screen.getByRole("button", { name: "Debug" })).toBeInTheDocument();
});

test("opens multiple independent tool tabs", async () => {
  const user = await renderLoggedInApp();

  await user.click(screen.getByRole("button", { name: "New tool tab" }));
  await user.click(screen.getByRole("menuitem", { name: "Browser" }));

  expect(screen.getByRole("tab", { name: "Browser 2" })).toHaveAttribute("aria-selected", "true");
  expect(screen.getByRole("button", { name: "Close Browser 2" })).toBeInTheDocument();
});

test("allows the first message without manually saving an agent", async () => {
  const transport = new StreamingTurnTransport();
  const saveAgent = vi.spyOn(transport, "saveAgent");
  const conversationClient = new FakeConversationClient();
  const user = userEvent.setup();
  render(
    <App
      client={new VoiceAgentClient(transport)}
      login={fakeLogin}
      conversationClient={conversationClient}
      recorderFactory={() => new FakeRecorder()}
    />,
  );

  await user.type(screen.getByLabelText("Account"), "admin");
  await user.type(screen.getByLabelText("Password"), "123456");
  await user.click(screen.getByRole("button", { name: "Log in" }));

  const composer = await screen.findByLabelText("Text message");
  await screen.findAllByText("Persisted conversation");
  expect(composer).toBeEnabled();
  await user.type(composer, "Start immediately");
  await user.click(screen.getByRole("button", { name: "Send message" }));

  await waitFor(() => expect(transport.requests).toHaveLength(1));
  expect(saveAgent).toHaveBeenCalledTimes(1);
  expect(transport.requests[0]).toMatchObject({
    agentId: "agent_stream",
    text: "Start immediately",
  });
});

test("shows the real runtime error and keeps a failed message available for retry", async () => {
  const transport = new FailingSaveTransport();
  const user = await renderLoggedInApp({
    client: new VoiceAgentClient(transport),
    recorderFactory: () => new FakeRecorder(),
  });
  const composer = screen.getByLabelText("Text message");

  await user.type(composer, "Keep this message");
  await user.click(screen.getByRole("button", { name: "Send message" }));

  await waitFor(() => {
    expect(screen.getByRole("status")).toHaveTextContent(
      "Could not prepare agent: runtime endpoint unreachable",
    );
  });
  expect(screen.getByRole("status")).toHaveAttribute("data-state", "error");
  expect(composer).toHaveValue("Keep this message");
  expect(screen.getByRole("button", { name: "Send message" })).toBeEnabled();

  await user.click(screen.getByRole("button", { name: "Send message" }));
  await waitFor(() => expect(transport.saveAttempts).toBe(2));
});

test("keeps a background stream and controls consistent when switching conversations", async () => {
  const transport = new SwitchingStreamTransport();
  const user = await renderLoggedInApp({
    client: new VoiceAgentClient(transport),
    conversationClient: new TwoConversationClient(),
  });

  const composer = screen.getByLabelText("Text message");
  await user.type(composer, "继续处理");
  await user.click(screen.getByRole("button", { name: "Send message" }));
  await screen.findAllByText("A partial response");

  const conversations = document.querySelectorAll<HTMLButtonElement>(".conversation-select");
  expect(conversations).toHaveLength(2);
  await user.click(conversations[1]);
  await user.click(conversations[0]);

  expect(screen.getAllByText("A partial response").length).toBeGreaterThan(0);
  expect(screen.getByRole("status")).toHaveTextContent("Processing");
  expect(screen.getByRole("button", { name: "Cancel turn" })).toBeInTheDocument();

  transport.complete("conv_saved");

  await waitFor(() => {
    expect(screen.getByRole("button", { name: "Send message" })).toBeInTheDocument();
  });
  expect(screen.getByText("A final response")).toBeInTheDocument();
});

test("restores each conversation's server context when switching", async () => {
  const transport = new AgentSwitchTransport();
  const user = await renderLoggedInApp({
    client: new VoiceAgentClient(transport),
    recorderFactory: () => new FakeRecorder(),
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await user.click(screen.getByRole("button", { name: "Start recording" }));
  await user.click(screen.getByRole("button", { name: "Stop recording" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled());

  stubDirectoryBrowser();
  await user.click(screen.getByRole("button", { name: /^New conversation$/ }));
  const conversation = screen.getByLabelText("Agent conversation");
  await user.click(within(conversation).getByRole("button", { name: "选择主目录" }));
  await user.click(await screen.findByRole("button", { name: "Select tmp" }));

  const composer = screen.getByLabelText("Text message");
  await user.type(composer, "建立新会话");
  await user.click(screen.getByRole("button", { name: "Send message" }));
  await waitFor(() => expect(transport.requests).toHaveLength(2));

  await user.click(screen.getByRole("button", { name: "Start recording" }));
  await user.click(screen.getByRole("button", { name: "Stop recording" }));
  await waitFor(() => expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled());

  const previousConversation = Array.from(
    document.querySelectorAll<HTMLButtonElement>(".conversation-select"),
  ).find((button) => !button.hasAttribute("aria-current"));
  expect(previousConversation).not.toBeUndefined();
  await user.click(previousConversation as HTMLButtonElement);
  await user.click(screen.getByRole("button", { name: "Start recording" }));

  expect(transport.requests.map((request) => request.conversationId)).toEqual([
    undefined,
    "conv_created",
    "conv_switch_2",
    "conv_switch_1",
  ]);
});

test("does not parse json when default login receives an error response", async () => {
  const user = userEvent.setup();
  const text = vi.fn(async () => "invalid credentials\n");
  const json = vi.fn(async () => {
    throw new Error("error responses are plain text");
  });
  const fetch = vi.fn(async () => ({
    ok: false,
    status: 401,
    text,
    json,
  }));
  vi.stubGlobal("fetch", fetch);

  render(<App />);

  await user.type(screen.getByLabelText("Account"), "admin");
  await user.type(screen.getByLabelText("Password"), "wrong-password");
  await user.click(screen.getByRole("button", { name: "Log in" }));

  expect(await screen.findByText("Could not sign in")).toBeInTheDocument();
  expect(text).toHaveBeenCalled();
  expect(json).not.toHaveBeenCalled();
  expect(
    screen.queryByText("Realtime agent control room"),
  ).not.toBeInTheDocument();
});

test("creates an agent, starts a turn, and renders streamed realtime stages", async () => {
  const transport = new StreamingTurnTransport();
  const recorder = new FakeRecorder();
  const client = new VoiceAgentClient(transport);
  const user = await renderLoggedInApp({
    client,
    recorderFactory: () => recorder,
  });

  await user.click(screen.getByRole("button", { name: "Save" }));

  expect(screen.getByText("Agent saved")).toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "Start recording" }));

  expect(await screen.findByText("TurnStarted")).toBeInTheDocument();
  recorder.emit({
    sequence: 1,
    codec: "pcm",
    encoding: "pcm_s16le",
    sample_rate: 16000,
    channels: 1,
    data: new Uint8Array([1, 2]),
  });
  await user.click(screen.getByRole("button", { name: "Stop recording" }));

  expect(transport.chunks).toHaveLength(1);
  expect(transport.commits).toBe(1);
  const liveOutput = screen.getByLabelText("Live speech output");
  await waitFor(() => {
    expect(
      within(liveOutput).getByText(
        /Clinic Intake heard the request and can help with the next step/i,
      ),
    ).toBeInTheDocument();
  });
  const reviewWorkspace = screen.getByLabelText("Debug workspace");
  await waitFor(() => {
    expect(within(reviewWorkspace).getAllByText(/Speaking chunk 1/i).length).toBeGreaterThan(0);
  });

  await waitFor(() => {
    expect(screen.getByText("TurnCompleted")).toBeInTheDocument();
  });
});

test("sends typed text through the realtime turn flow", async () => {
  const transport = new StreamingTurnTransport();
  const recorder = new FakeRecorder();
  const client = new VoiceAgentClient(transport);
  const user = await renderLoggedInApp({
    client,
    recorderFactory: () => recorder,
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.type(screen.getByLabelText("Text message"), "请帮我预约明天上午");
  await user.click(screen.getByRole("button", { name: "Send message" }));

  expect(transport.requests[0]).toMatchObject({
    agentId: "agent_stream",
    text: "请帮我预约明天上午",
    capabilities: {
      output_mode: "text",
      can_show_text: true,
      can_play_audio: false,
    },
  });
  expect(transport.chunks).toHaveLength(0);
  expect(transport.commits).toBe(0);
  expect(recorder.started).toBe(false);

  const liveOutput = screen.getByLabelText("Live speech output");
  await waitFor(() => {
    expect(
      within(liveOutput).getByText(
        /Clinic Intake heard the request and can help with the next step/i,
      ),
    ).toBeInTheDocument();
  });
  expect(screen.getByLabelText("Text message")).toHaveValue("");
});

test("starts a turn after React StrictMode remounts the runtime hook", async () => {
  const transport = new StreamingTurnTransport();
  const recorder = new FakeRecorder();
  const client = new VoiceAgentClient(transport);
  const conversationClient = new FakeConversationClient();
  const user = userEvent.setup();

  render(
    <StrictMode>
      <App
        client={client}
        login={fakeLogin}
        conversationClient={conversationClient}
        recorderFactory={() => recorder}
      />
    </StrictMode>,
  );

  await user.type(screen.getByLabelText("Account"), "admin");
  await user.type(screen.getByLabelText("Password"), "123456");
  await user.click(screen.getByRole("button", { name: "Log in" }));
  await screen.findByText("Realtime agent control room");
  await screen.findAllByText("Persisted conversation");
  await user.click(screen.getByRole("button", { name: "Settings" }));

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");
  await user.click(screen.getByRole("button", { name: "Start recording" }));

  expect(await screen.findByRole("button", { name: "Recording" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "Stop recording" })).toBeEnabled();
  expect(transport.requests).toHaveLength(1);
});

test("uses 16 kHz PCM S16LE turn capabilities from the recorder boundary", async () => {
  const transport = new StreamingTurnTransport();
  const recorder = new FakeRecorder(16000);
  const client = new VoiceAgentClient(transport);
  const user = await renderLoggedInApp({
    client,
    recorderFactory: () => recorder,
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));
  recorder.emit({
    sequence: 1,
    codec: "pcm",
    encoding: "pcm_s16le",
    sample_rate: 16000,
    channels: 1,
    data: new Uint8Array([1, 2]),
  });

  expect(transport.requests[0]?.capabilities).toMatchObject({
    codec: "pcm",
    encoding: "pcm_s16le",
    sample_rate: 16000,
    can_play_audio: true,
  });
  expect(transport.chunks[0]).toMatchObject({
    codec: "pcm",
    encoding: "pcm_s16le",
    sample_rate: 16000,
  });
});

test("renders realtime event debug metadata and raw payload details", async () => {
  const user = await renderLoggedInApp({
    client: new VoiceAgentClient(new StreamingTurnTransport()),
    recorderFactory: () => new FakeRecorder(),
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));

  expect(await screen.findByText("Event debug stream")).toBeInTheDocument();
  const eventRow = (await screen.findByText("TurnStarted")).closest("article");
  expect(eventRow).not.toBeNull();
  const row = within(eventRow as HTMLElement);
  expect(row.getByText("trace")).toBeInTheDocument();
  expect(row.getByText("trace_stream")).toBeInTheDocument();
  expect(row.getByText("correlation")).toBeInTheDocument();
  expect(row.getByText("cmd_stream")).toBeInTheDocument();
  expect(row.getByText("conversation")).toBeInTheDocument();
  expect(row.getByText("conv_stream")).toBeInTheDocument();
  expect(row.getByText("event")).toBeInTheDocument();
  expect(row.getByText("evt_started")).toBeInTheDocument();
  expect(row.getByText("Payload JSON")).toBeInTheDocument();

  await user.click(screen.getByRole("button", { name: "Stop recording" }));
  const finalRow = (await screen.findByText("ASRFinal")).closest("article");
  expect(finalRow).not.toBeNull();
  const payloadRow = within(finalRow as HTMLElement);
  expect(payloadRow.getByText("Payload JSON")).toBeInTheDocument();
  expect(
    payloadRow.getByText(/"text": "Recorded appointment request"/),
  ).toBeInTheDocument();
  expect(payloadRow.getByText(/"stability": 1/)).toBeInTheDocument();
});

test("can cancel an active turn and returns controls to idle", async () => {
  const client = new VoiceAgentClient(new CancelableTurnTransport());
  const user = await renderLoggedInApp({ client, recorderFactory: () => new FakeRecorder() });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));
  expect(await screen.findByRole("button", { name: "Recording" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "Cancel turn" })).toBeEnabled();

  await user.click(screen.getByRole("button", { name: "Cancel turn" }));

  expect(await screen.findByText("TurnCanceled")).toBeInTheDocument();
  expect(screen.getByText("Turn canceled")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled();
});

test("logging out cancels an active turn", async () => {
  const transport = new SilentCancelableTurnTransport();
  const user = await renderLoggedInApp({
    client: new VoiceAgentClient(transport),
    recorderFactory: () => new FakeRecorder(),
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await user.click(screen.getByRole("button", { name: "Start recording" }));
  await screen.findByRole("button", { name: "Recording" });

  await user.click(screen.getByRole("button", { name: "Log out" }));

  expect(transport.cancels).toBe(1);
  expect(await screen.findByRole("heading", { name: "Agent login" })).toBeInTheDocument();
});

test("optimistically idles controls when cancel has no server acknowledgement", async () => {
  const transport = new SilentCancelableTurnTransport();
  const client = new VoiceAgentClient(transport);
  const user = await renderLoggedInApp({
    client,
    recorderFactory: () => new FakeRecorder(),
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));
  await screen.findByRole("button", { name: "Recording" });

  await user.click(screen.getByRole("button", { name: "Cancel turn" }));

  expect(transport.cancels).toBe(1);
  expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled();
  expect(screen.getByText("Turn canceled")).toBeInTheDocument();
});

test("recovers control state when starting a turn fails", async () => {
  const client = new VoiceAgentClient(new FailingStartTransport());
  const user = await renderLoggedInApp({ client, recorderFactory: () => new FakeRecorder() });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));

  expect(await screen.findByText("transport unavailable")).toBeInTheDocument();
  expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled();
});

test("allows cancel while turn start is pending but gates stop on a handle", async () => {
  const transport = new DelayedStartTransport();
  const recorder = new FakeRecorder();
  const client = new VoiceAgentClient(transport);
  const user = await renderLoggedInApp({
    client,
    recorderFactory: () => recorder,
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));

  expect(await screen.findByRole("button", { name: "Recording" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "Stop recording" })).toBeDisabled();
  expect(screen.getByRole("button", { name: "Cancel turn" })).toBeEnabled();

  await user.click(screen.getByRole("button", { name: "Cancel turn" }));

  expect(recorder.stopped).toBe(true);
  expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled();
  expect(screen.getByRole("button", { name: "Cancel turn" })).toBeDisabled();

  transport.resolveStart();

  await waitFor(() => {
    expect(transport.closes).toBe(1);
  });
  expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled();
});

test("does not start a turn when recorder startup fails", async () => {
  const transport = new SilentCancelableTurnTransport();
  const client = new VoiceAgentClient(transport);
  const user = await renderLoggedInApp({
    client,
    recorderFactory: () => new FailingRecorder(),
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));

  expect(await screen.findByText("microphone blocked")).toBeInTheDocument();
  expect(transport.starts).toBe(0);
  expect(transport.cancels).toBe(0);
  expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled();
});

test("recovers when microphone startup hangs", async () => {
  const transport = new SilentCancelableTurnTransport();
  const client = new VoiceAgentClient(transport);
  const user = await renderLoggedInApp({
    client,
    recorderFactory: () => new HangingRecorder(),
    recorderStartTimeoutMs: 10,
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));
  await screen.findByRole("button", { name: "Recording" });

  expect(await screen.findByText("Microphone startup timed out")).toBeInTheDocument();
  expect(transport.starts).toBe(0);
  expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled();
});

test("does not persist an empty turn handle conversation id", async () => {
  const transport = new EmptyConversationTurnTransport();
  const client = new VoiceAgentClient(transport);
  const user = await renderLoggedInApp({
    client,
    recorderFactory: () => new FakeRecorder(),
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));
  await user.click(screen.getByRole("button", { name: "Stop recording" }));
  await screen.findByText("TurnCompleted");

  await user.click(screen.getByRole("button", { name: "Start recording" }));

  expect(transport.requests[0]?.conversationId).toBeUndefined();
  expect(transport.requests[1]?.conversationId).toBeUndefined();
});

test("terminal failure while recording stops recorder and closes handle", async () => {
  const transport = new ControlledTerminalTransport();
  const recorder = new FakeRecorder();
  const client = new VoiceAgentClient(transport);
  const user = await renderLoggedInApp({
    client,
    recorderFactory: () => recorder,
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));
  await screen.findByRole("button", { name: "Recording" });

  transport.fail("Provider rejected audio");

  await screen.findByText("Provider rejected audio");
  expect(recorder.stopped).toBe(true);
  expect(transport.closes).toBe(1);
  expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled();
});

test("terminal completion closes the active handle", async () => {
  const transport = new ControlledTerminalTransport();
  const client = new VoiceAgentClient(transport);
  const user = await renderLoggedInApp({
    client,
    recorderFactory: () => new FakeRecorder(),
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));
  await screen.findByRole("button", { name: "Recording" });

  transport.complete();

  await screen.findByText("Turn completed");
  expect(transport.closes).toBe(1);
  expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled();
});

test("connection loss while recording stops recorder and resets controls", async () => {
  const transport = new ConnectionLossTransport();
  const recorder = new FakeRecorder();
  const client = new VoiceAgentClient(transport);
  const user = await renderLoggedInApp({
    client,
    recorderFactory: () => recorder,
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));
  await screen.findByRole("button", { name: "Recording" });

  transport.dropConnection();

  await screen.findByText("Realtime connection closed");
  expect(recorder.stopped).toBe(true);
  expect(screen.getByRole("button", { name: "Start recording" })).toBeEnabled();
});

test("unmounting during an active turn stops recorder and closes handle", async () => {
  const transport = new ControlledTerminalTransport();
  const recorder = new FakeRecorder();
  const client = new VoiceAgentClient(transport);
  const conversationClient = new FakeConversationClient();
  const user = userEvent.setup();
  const { unmount } = render(
    <App
      client={client}
      login={fakeLogin}
      conversationClient={conversationClient}
      recorderFactory={() => recorder}
    />,
  );

  await user.type(screen.getByLabelText("Account"), "admin");
  await user.type(screen.getByLabelText("Password"), "123456");
  await user.click(screen.getByRole("button", { name: "Log in" }));
  await screen.findByText("Realtime agent control room");
  await screen.findAllByText("Persisted conversation");
  await user.click(screen.getByRole("button", { name: "Settings" }));
  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));
  await screen.findByRole("button", { name: "Recording" });

  unmount();

  expect(recorder.stopped).toBe(true);
  expect(transport.closes).toBe(1);
});

test("unmounting while start turn is pending closes the eventual handle", async () => {
  const transport = new DelayedStartTransport();
  const recorder = new FakeRecorder();
  const client = new VoiceAgentClient(transport);
  const conversationClient = new FakeConversationClient();
  const user = userEvent.setup();
  const { unmount } = render(
    <App
      client={client}
      login={fakeLogin}
      conversationClient={conversationClient}
      recorderFactory={() => recorder}
    />,
  );

  await user.type(screen.getByLabelText("Account"), "admin");
  await user.type(screen.getByLabelText("Password"), "123456");
  await user.click(screen.getByRole("button", { name: "Log in" }));
  await screen.findByText("Realtime agent control room");
  await screen.findAllByText("Persisted conversation");
  await user.click(screen.getByRole("button", { name: "Settings" }));
  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));
  await screen.findByRole("button", { name: "Recording" });

  unmount();
  transport.resolveStart();

  await waitFor(() => {
    expect(transport.closes).toBe(1);
  });
  expect(recorder.stopped).toBe(true);
});

test("saving an agent clears prior conversation before the next turn", async () => {
  const transport = new AgentSwitchTransport();
  const client = new VoiceAgentClient(transport);
  const user = await renderLoggedInApp({
    client,
    recorderFactory: () => new FakeRecorder(),
  });

  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  await user.click(screen.getByRole("button", { name: "Start recording" }));
  await user.click(screen.getByRole("button", { name: "Stop recording" }));
  await screen.findByText("TurnCompleted");

  await user.click(screen.getByRole("button", { name: "Settings" }));
  await user.click(screen.getByRole("button", { name: "Save" }));
  await screen.findByText("Agent saved");

  stubDirectoryBrowser();
  await user.click(screen.getByRole("button", { name: /^New conversation$/ }));
  const conversation = screen.getByLabelText("Agent conversation");
  await user.click(within(conversation).getByRole("button", { name: "选择主目录" }));
  await user.click(await screen.findByRole("button", { name: "Select tmp" }));
  const previousConversation = Array.from(
    document.querySelectorAll<HTMLButtonElement>(".conversation-select"),
  ).find((button) => !button.hasAttribute("aria-current"));
  expect(previousConversation).not.toBeUndefined();
  await user.click(previousConversation as HTMLButtonElement);
  await user.click(screen.getByRole("button", { name: "Start recording" }));

  expect(transport.requests[0]?.conversationId).toBeUndefined();
  expect(transport.requests[1]?.conversationId).toBeUndefined();
});

class FailingSaveTransport implements VoiceAgentTransport {
  saveAttempts = 0;

  async saveAgent(_draft: DraftAgentConfig): Promise<AgentConfig> {
    this.saveAttempts += 1;
    throw new Error("runtime endpoint unreachable");
  }

  async startTurn(
    _request: TurnRequest,
    _onEvent: (event: RealtimeEvent) => void,
  ): Promise<TurnHandle> {
    throw new Error("startTurn should not be called");
  }
}

class FailingStartTransport implements VoiceAgentTransport {
  async saveAgent(draft: DraftAgentConfig): Promise<AgentConfig> {
    return {
      id: "agent_failure",
      name: draft.name,
      systemPrompt: draft.systemPrompt,
      voice: draft.voice,
      temperature: draft.temperature,
    };
  }

  async startTurn(
    _request: TurnRequest,
    _onEvent: (event: RealtimeEvent) => void,
  ): Promise<TurnHandle> {
    throw new Error("transport unavailable");
  }
}

class DelayedStartTransport implements VoiceAgentTransport {
  private onEvent: ((event: RealtimeEvent) => void) | null = null;
  private resolveHandle: ((handle: TurnHandle) => void) | null = null;
  closes = 0;

  async saveAgent(draft: DraftAgentConfig): Promise<AgentConfig> {
    return {
      id: "agent_delayed_start",
      name: draft.name,
      systemPrompt: draft.systemPrompt,
      voice: draft.voice,
      temperature: draft.temperature,
    };
  }

  async startTurn(
    _request: TurnRequest,
    onEvent: (event: RealtimeEvent) => void,
  ): Promise<TurnHandle> {
    this.onEvent = onEvent;

    return new Promise((resolve) => {
      this.resolveHandle = resolve;
    });
  }

  resolveStart() {
    const conversationId = "conv_delayed";
    const turnId = "turn_delayed";

    this.onEvent?.({
      id: "evt_delayed_started",
      type: "TurnStarted",
      conversation_id: conversationId,
      turn_id: turnId,
      created_at: new Date().toISOString(),
      payload: null,
    });

    this.resolveHandle?.({
      conversationId,
      turnId,
      appendAudioChunk: () => undefined,
      commitAudio: () => undefined,
      cancel: () => undefined,
      close: () => {
        this.closes += 1;
      },
    });
  }
}

class CancelableTurnTransport implements VoiceAgentTransport {
  async saveAgent(draft: DraftAgentConfig): Promise<AgentConfig> {
    return {
      id: "agent_cancel",
      name: draft.name,
      systemPrompt: draft.systemPrompt,
      voice: draft.voice,
      temperature: draft.temperature,
    };
  }

  async startTurn(
    _request: TurnRequest,
    onEvent: (event: RealtimeEvent) => void,
  ): Promise<TurnHandle> {
    const conversationId = "conv_cancel";
    const turnId = "turn_cancel";
    onEvent({
      id: "evt_started",
      type: "TurnStarted",
      conversation_id: conversationId,
      turn_id: turnId,
      created_at: new Date().toISOString(),
      payload: null,
    });

    return {
      conversationId,
      turnId,
      appendAudioChunk: () => undefined,
      commitAudio: () => undefined,
      cancel: () => {
        onEvent({
          id: "evt_canceled",
          type: "TurnCanceled",
          conversation_id: conversationId,
          turn_id: turnId,
          created_at: new Date().toISOString(),
          payload: { reason: "user_cancelled" },
        });
      },
    };
  }
}

class StreamingTurnTransport implements VoiceAgentTransport {
  requests: TurnRequest[] = [];
  chunks: AudioChunkPayload[] = [];
  commits = 0;

  async saveAgent(draft: DraftAgentConfig): Promise<AgentConfig> {
    return {
      id: "agent_stream",
      name: draft.name,
      systemPrompt: draft.systemPrompt,
      voice: draft.voice,
      temperature: draft.temperature,
      mcpServers: draft.mcpServers,
    };
  }

  async startTurn(
    request: TurnRequest,
    onEvent: (event: RealtimeEvent) => void,
  ): Promise<TurnHandle> {
    this.requests.push(request);
    const conversationId = "conv_stream";
    const turnId = "turn_stream";
    const emit = (event: RealtimeEvent) => onEvent(event);

    emit({
      id: "evt_started",
      type: "TurnStarted",
      conversation_id: conversationId,
      turn_id: turnId,
      trace_id: "trace_stream",
      correlation_id: "cmd_stream",
      created_at: new Date().toISOString(),
      payload: null,
    });

    if (request.text) {
      emitCompletedStreamingTurn(emit, conversationId, turnId);
    }

    return {
      conversationId,
      turnId,
      appendAudioChunk: (chunk) => {
        this.chunks.push(chunk);
      },
      commitAudio: () => {
        this.commits += 1;
        emitCompletedStreamingTurn(emit, conversationId, turnId);
      },
      cancel: () => undefined,
    };
  }
}

function emitCompletedStreamingTurn(
  emit: (event: RealtimeEvent) => void,
  conversationId: string,
  turnId: string,
) {
  emit({
    id: "evt_final",
    type: "ASRFinal",
    conversation_id: conversationId,
    turn_id: turnId,
    trace_id: "trace_stream",
    correlation_id: "cmd_stream",
    created_at: new Date().toISOString(),
    payload: { text: "Recorded appointment request", stability: 1 },
  });
  emit({
    id: "evt_delta",
    type: "LLMDelta",
    conversation_id: conversationId,
    turn_id: turnId,
    trace_id: "trace_stream",
    correlation_id: "cmd_stream",
    created_at: new Date().toISOString(),
    payload: {
      text: "Clinic Intake heard the request and can help with the next step.",
    },
  });
  emit({
    id: "evt_tts",
    type: "TTSChunk",
    conversation_id: conversationId,
    turn_id: turnId,
    trace_id: "trace_stream",
    correlation_id: "cmd_stream",
    created_at: new Date().toISOString(),
    payload: {
      sequence: 1,
      codec: "pcm",
      sample_rate: 16000,
      channels: 1,
    },
    data: new Uint8Array([1, 2]),
  });
  emit({
    id: "evt_completed",
    type: "TurnCompleted",
    conversation_id: conversationId,
    turn_id: turnId,
    trace_id: "trace_stream",
    correlation_id: "cmd_stream",
    created_at: new Date().toISOString(),
    payload: null,
  });
}

class FakeRecorder implements AudioRecorderLike {
  private onChunk: ((chunk: AudioChunkPayload) => void) | null = null;
  readonly sampleRate: number;
  started = false;
  stopped = false;

  constructor(sampleRate = 16000) {
    this.sampleRate = sampleRate;
  }

  async start(onChunk: (chunk: AudioChunkPayload) => void) {
    this.started = true;
    this.onChunk = onChunk;
    return { sampleRate: this.sampleRate };
  }

  stop() {
    this.stopped = true;
  }

  emit(chunk: AudioChunkPayload) {
    this.onChunk?.(chunk);
  }
}

class FailingRecorder extends FakeRecorder {
  override async start(
    _onChunk: (chunk: AudioChunkPayload) => void,
  ): Promise<{ sampleRate: number }> {
    this.started = true;
    throw new Error("microphone blocked");
  }
}

class HangingRecorder extends FakeRecorder {
  override async start(
    _onChunk: (chunk: AudioChunkPayload) => void,
  ): Promise<{ sampleRate: number }> {
    this.started = true;
    return new Promise(() => {});
  }
}

class SilentCancelableTurnTransport implements VoiceAgentTransport {
  starts = 0;
  cancels = 0;

  async saveAgent(draft: DraftAgentConfig): Promise<AgentConfig> {
    return {
      id: "agent_silent_cancel",
      name: draft.name,
      systemPrompt: draft.systemPrompt,
      voice: draft.voice,
      temperature: draft.temperature,
    };
  }

  async startTurn(
    _request: TurnRequest,
    onEvent: (event: RealtimeEvent) => void,
  ): Promise<TurnHandle> {
    this.starts += 1;
    const conversationId = "conv_silent";
    const turnId = "turn_silent";
    onEvent({
      id: "evt_started_silent",
      type: "TurnStarted",
      conversation_id: conversationId,
      turn_id: turnId,
      created_at: new Date().toISOString(),
      payload: null,
    });

    return {
      conversationId,
      turnId,
      appendAudioChunk: () => undefined,
      commitAudio: () => undefined,
      cancel: () => {
        this.cancels += 1;
      },
    };
  }
}

class EmptyConversationTurnTransport implements VoiceAgentTransport {
  requests: TurnRequest[] = [];

  async saveAgent(draft: DraftAgentConfig): Promise<AgentConfig> {
    return {
      id: "agent_empty_conversation",
      name: draft.name,
      systemPrompt: draft.systemPrompt,
      voice: draft.voice,
      temperature: draft.temperature,
    };
  }

  async startTurn(
    request: TurnRequest,
    onEvent: (event: RealtimeEvent) => void,
  ): Promise<TurnHandle> {
    this.requests.push(request);
    const turnId = `turn_empty_${this.requests.length}`;

    return {
      conversationId: "",
      turnId,
      appendAudioChunk: () => undefined,
      commitAudio: () => {
        onEvent({
          id: `evt_completed_${this.requests.length}`,
          type: "TurnCompleted",
          turn_id: turnId,
          created_at: new Date().toISOString(),
          payload: null,
        });
      },
      cancel: () => undefined,
    };
  }
}

class ControlledTerminalTransport implements VoiceAgentTransport {
  private onEvent: ((event: RealtimeEvent) => void) | null = null;
  closes = 0;

  async saveAgent(draft: DraftAgentConfig): Promise<AgentConfig> {
    return {
      id: "agent_controlled",
      name: draft.name,
      systemPrompt: draft.systemPrompt,
      voice: draft.voice,
      temperature: draft.temperature,
    };
  }

  async startTurn(
    _request: TurnRequest,
    onEvent: (event: RealtimeEvent) => void,
  ): Promise<TurnHandle> {
    this.onEvent = onEvent;
    const conversationId = "conv_controlled";
    const turnId = "turn_controlled";
    onEvent({
      id: "evt_controlled_started",
      type: "TurnStarted",
      conversation_id: conversationId,
      turn_id: turnId,
      created_at: new Date().toISOString(),
      payload: null,
    });

    return {
      conversationId,
      turnId,
      appendAudioChunk: () => undefined,
      commitAudio: () => undefined,
      cancel: () => undefined,
      close: () => {
        this.closes += 1;
      },
    };
  }

  complete() {
    this.onEvent?.({
      id: "evt_controlled_completed",
      type: "TurnCompleted",
      conversation_id: "conv_controlled",
      turn_id: "turn_controlled",
      created_at: new Date().toISOString(),
      payload: null,
    });
  }

  fail(message: string) {
    this.onEvent?.({
      id: "evt_controlled_failed",
      type: "TurnFailed",
      conversation_id: "conv_controlled",
      turn_id: "turn_controlled",
      created_at: new Date().toISOString(),
      payload: {
        stage: "turn",
        retryable: false,
        user_message: message,
        trace_id: "trace_failed",
      },
    });
  }
}

class AgentSwitchTransport implements VoiceAgentTransport {
  private agentIndex = 0;
  requests: TurnRequest[] = [];

  async saveAgent(draft: DraftAgentConfig): Promise<AgentConfig> {
    this.agentIndex += 1;
    return {
      id: `agent_switch_${this.agentIndex}`,
      name: draft.name,
      systemPrompt: draft.systemPrompt,
      voice: draft.voice,
      temperature: draft.temperature,
    };
  }

  async startTurn(
    request: TurnRequest,
    onEvent: (event: RealtimeEvent) => void,
  ): Promise<TurnHandle> {
    this.requests.push(request);
    const turnId = `turn_switch_${this.requests.length}`;
    const conversationId = `conv_switch_${this.requests.length}`;

    onEvent({
      id: `evt_switch_started_${this.requests.length}`,
      type: "TurnStarted",
      conversation_id: conversationId,
      turn_id: turnId,
      created_at: new Date().toISOString(),
      payload: null,
    });
    if (request.text) {
      onEvent({
        id: `evt_switch_completed_text_${this.requests.length}`,
        type: "TurnCompleted",
        conversation_id: conversationId,
        turn_id: turnId,
        created_at: new Date().toISOString(),
        payload: null,
      });
    }

    return {
      conversationId,
      turnId,
      appendAudioChunk: () => undefined,
      commitAudio: () => {
        onEvent({
          id: `evt_switch_completed_${this.requests.length}`,
          type: "TurnCompleted",
          conversation_id: conversationId,
          turn_id: turnId,
          created_at: new Date().toISOString(),
          payload: null,
        });
      },
      cancel: () => undefined,
      close: () => undefined,
    };
  }
}

class SwitchingStreamTransport implements VoiceAgentTransport {
  private callbacks = new Map<string, (event: RealtimeEvent) => void>();

  async saveAgent(draft: DraftAgentConfig): Promise<AgentConfig> {
    return {
      id: "agent_switching_stream",
      name: draft.name,
      systemPrompt: draft.systemPrompt,
      voice: draft.voice,
      temperature: draft.temperature,
    };
  }

  async startTurn(
    request: TurnRequest,
    onEvent: (event: RealtimeEvent) => void,
  ): Promise<TurnHandle> {
    const conversationId = request.conversationId ?? "conv_saved";
    const turnId = `turn_${conversationId}`;
    this.callbacks.set(conversationId, onEvent);
    onEvent({
      id: `started_${conversationId}`,
      type: "TurnStarted",
      conversation_id: conversationId,
      turn_id: turnId,
      created_at: new Date().toISOString(),
      payload: null,
    });
    onEvent({
      id: `partial_${conversationId}`,
      type: "LLMDelta",
      conversation_id: conversationId,
      turn_id: turnId,
      created_at: new Date().toISOString(),
      payload: { text: "A partial response" },
    });
    return {
      conversationId,
      turnId,
      appendAudioChunk: () => undefined,
      commitAudio: () => undefined,
      cancel: () => undefined,
    };
  }

  complete(conversationId: string) {
    const onEvent = this.callbacks.get(conversationId);
    if (!onEvent) throw new Error(`No active stream for ${conversationId}`);
    onEvent({
      id: `final_${conversationId}`,
      type: "LLMDelta",
      conversation_id: conversationId,
      turn_id: `turn_${conversationId}`,
      created_at: new Date().toISOString(),
      payload: { text: "A final response" },
    });
    onEvent({
      id: `completed_${conversationId}`,
      type: "TurnCompleted",
      conversation_id: conversationId,
      turn_id: `turn_${conversationId}`,
      created_at: new Date().toISOString(),
      payload: null,
    });
    this.callbacks.delete(conversationId);
  }
}

class ConnectionLossTransport implements VoiceAgentTransport {
  private onEvent: ((event: RealtimeEvent) => void) | null = null;

  async saveAgent(draft: DraftAgentConfig): Promise<AgentConfig> {
    return {
      id: "agent_connection_loss",
      name: draft.name,
      systemPrompt: draft.systemPrompt,
      voice: draft.voice,
      temperature: draft.temperature,
    };
  }

  async startTurn(
    _request: TurnRequest,
    onEvent: (event: RealtimeEvent) => void,
  ): Promise<TurnHandle> {
    this.onEvent = onEvent;
    const conversationId = "conv_connection_loss";
    const turnId = "turn_connection_loss";
    onEvent({
      id: "evt_connection_started",
      type: "TurnStarted",
      conversation_id: conversationId,
      turn_id: turnId,
      created_at: new Date().toISOString(),
      payload: null,
    });

    return {
      conversationId,
      turnId,
      appendAudioChunk: () => undefined,
      commitAudio: () => undefined,
      cancel: () => undefined,
      close: () => undefined,
    };
  }

  dropConnection() {
    this.onEvent?.({
      id: "evt_connection_failed",
      type: "TurnFailed",
      conversation_id: "conv_connection_loss",
      turn_id: "turn_connection_loss",
      created_at: new Date().toISOString(),
      payload: {
        stage: "transport",
        retryable: true,
        user_message: "Realtime connection closed",
        trace_id: "trace_connection_loss",
      },
    });
  }
}

function stubDirectoryBrowser() {
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    if (!String(input).includes("/v1/filesystem/directories")) {
      return new Response("not found", { status: 404 });
    }
    return new Response(JSON.stringify({
      current: "",
      parent: "",
      items: [{ path: "/tmp", name: "tmp", is_dir: true }],
    }), { status: 200, headers: { "Content-Type": "application/json" } });
  }));
}

class FakeConversationClient implements ConversationClientLike {
  updates: Array<{ conversationId: string; title?: string; pinned?: boolean; version?: number }> = [];
  removals: Array<{ conversationId: string; version?: number }> = [];
  private conversation: StoredConversation = {
    id: "conv_saved",
    title: "Persisted conversation",
    status: "active",
    pinned: false,
    version: 1,
    created_at: "2026-09-01T00:00:00Z",
    updated_at: "2026-09-01T00:00:00Z",
    last_message_at: "2026-09-01T00:01:00Z",
  };

  private deleted = false;
  createdConversation: {
    title?: string;
    description?: string;
    primaryMode?: "direct" | "worktree";
    additionalModes?: ("direct" | "worktree")[];
    members?: { personId: string; roleDescription?: string }[];
    toolPermissionMode?: "approval" | "full_access";
  } | null = null;

  async list(_accessToken: string) {
    return this.deleted ? [] : [this.conversation];
  }

  async create(_accessToken: string, input?: {
    title?: string;
    description?: string;
    agentId?: string;
    primaryWorkingDir?: string;
    additionalWorkingDirs?: string[];
    primaryMode?: "direct" | "worktree";
    additionalModes?: ("direct" | "worktree")[];
    members?: { personId: string; roleDescription?: string }[];
    toolPermissionMode?: "approval" | "full_access";
  }) {
    this.createdConversation = input ?? null;
    return {
      ...this.conversation,
      id: "conv_created",
      title: input?.title ?? "New conversation",
      description: input?.description ?? "",
      tool_permission_mode: input?.toolPermissionMode,
    };
  }

  async messages(): Promise<StoredMessage[]> {
    return [
      {
        id: "message_user",
        conversation_id: "conv_saved",
        turn_id: "turn_saved",
        role: "user",
        text: "Saved question",
        status: "completed",
        created_at: "2026-09-01T00:00:00Z",
      },
      {
        id: "message_assistant",
        conversation_id: "conv_saved",
        turn_id: "turn_saved",
        role: "assistant",
        text: "Saved answer",
        status: "completed",
        created_at: "2026-09-01T00:01:00Z",
      },
    ];
  }

  async update(
    _accessToken: string,
    conversationId: string,
    patch: { title?: string; pinned?: boolean; status?: "active" | "archived"; version?: number },
  ) {
    this.updates.push({
      conversationId,
      ...(patch.title !== undefined ? { title: patch.title } : {}),
      ...(patch.pinned !== undefined ? { pinned: patch.pinned } : {}),
      ...(patch.version !== undefined ? { version: patch.version } : {}),
    });
    this.conversation = {
      ...this.conversation,
      title: patch.title ?? this.conversation.title,
      pinned: patch.pinned ?? this.conversation.pinned,
      version: this.conversation.version + 1,
      updated_at: new Date().toISOString(),
    };
    return this.conversation;
  }

  async remove(_accessToken: string, conversationId: string, version?: number) {
    this.removals.push({ conversationId, ...(version !== undefined ? { version } : {}) });
    this.deleted = true;
  }

  async people(): Promise<PersonRecord[]> { return []; }
  async createPerson(_accessToken: string, input: { name: string; description: string }) { return { id: "person_test", ...input }; }
  async updatePerson(_accessToken: string, personId: string, input: { name: string; description: string }) { return { id: personId, ...input }; }
  async removePerson() { return undefined; }
  async recommendPeople(): Promise<{ person_id: string; reason: string }[]> { return []; }
}

class TwoConversationClient extends FakeConversationClient {
  override async list(_accessToken: string) {
    const conversations = await super.list(_accessToken);
    return [
      ...conversations,
      {
        ...conversations[0],
        id: "conv_other",
        title: "Other conversation",
      },
    ];
  }
}

class ConversationCreationClient extends FakeConversationClient {

  override async people(): Promise<PersonRecord[]> {
    return [
      { id: "person_ada", name: "Ada", description: "Plans the work" },
      { id: "person_ben", name: "Ben", description: "Builds the work" },
      { id: "person_cy", name: "Cy", description: "Reviews the work" },
    ];
  }

}

test("edits a newly sent last user message using its durable ID, including repeated text", async () => {
  window.localStorage.setItem("session.access-token", "test_access_token");
  const stored: StoredMessage[] = [];
  const requests: TurnRequest[] = [];
  const conversationClient = Object.assign(new FakeConversationClient(), {
    revise: vi.fn(async (_token: string, conversationId: string, messageId: string): Promise<StoredConversation> => {
      expect(conversationId).toBe("conv_saved");
      const index = stored.findIndex((message) => message.id === messageId);
      if (index < 0) throw new Error("conversation: not found");
      stored.splice(index);
      return (await conversationClient.list(_token))[0];
    }),
  });
  vi.spyOn(conversationClient, "messages").mockImplementation(async () => [...stored]);
  const transport: VoiceAgentTransport = {
    saveAgent: async (draft) => ({ ...draft, id: "agent-edit" }),
    startTurn: async (request, onEvent) => {
      requests.push(request);
      const turnId = `edit-turn-${requests.length}`;
      stored.push({ id: `durable-${requests.length}`, conversation_id: "conv_saved", turn_id: turnId, role: "user", text: request.text!, status: "completed", created_at: new Date().toISOString() });
      onEvent({ id: `${turnId}-start`, type: "TurnStarted", turn_id: turnId, conversation_id: "conv_saved", payload: null, created_at: new Date().toISOString() });
      onEvent({ id: `${turnId}-end`, type: "TurnCompleted", turn_id: turnId, conversation_id: "conv_saved", payload: null, created_at: new Date().toISOString() });
      return { turnId, conversationId: "conv_saved", appendAudioChunk() {}, commitAudio() {}, cancel() {} };
    },
  };
  const user = userEvent.setup();
  render(<App client={new VoiceAgentClient(transport)} conversationClient={conversationClient} login={fakeLogin} />);
  await screen.findByRole("button", { name: "Pin Persisted conversation" });
  for (let i = 0; i < 2; i++) {
    await user.type(screen.getByRole("textbox", { name: "Text message" }), "same question");
    await user.click(screen.getByRole("button", { name: "Send message" }));
    await waitFor(() => expect(requests).toHaveLength(i + 1));
  }
  expect(screen.getAllByText("same question")).toHaveLength(2);
  await user.click(screen.getByRole("button", { name: "Edit and resend message" }));
  const editor = screen.getByRole("textbox", { name: "Edit message" });
  await user.clear(editor);
  await user.type(editor, "revised question");
  await user.click(screen.getByRole("button", { name: "发送" }));
  await waitFor(() => expect(requests).toHaveLength(3));
  expect(conversationClient.revise).toHaveBeenCalledWith("test_access_token", "conv_saved", "durable-2");
  expect(requests[2]).toMatchObject({ conversationId: "conv_saved", text: "revised question" });
  expect(stored.map((message) => message.text)).toEqual(["same question", "revised question"]);
});
