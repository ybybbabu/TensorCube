import type { WebSocketConstructor } from "@agentclientprotocol/sdk/experimental/ws-client";

// The ACP SDK passes a third Node-only options argument to the constructor.
// Chromium treats that call differently, so keep browser construction to the
// standard URL + protocols signature.
class BrowserWebSocket {
  constructor(url: string, protocols?: string | string[]) {
    return new globalThis.WebSocket(url, protocols) as unknown as BrowserWebSocket;
  }
}

export const browserWebSocketConstructor = BrowserWebSocket as unknown as WebSocketConstructor;
