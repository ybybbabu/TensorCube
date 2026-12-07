import "@testing-library/jest-dom/vitest";
import { act, cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { StrictMode } from "react";
import { afterEach, expect, test, vi } from "vitest";
import { SpeechSettings } from "./SpeechSettings";
import type { SpeechServiceStatus } from "../client/speechSettingsClient";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

test("saves an offline endpoint and makes it available after a successful check", async () => {
  const empty = { provider: "", endpoint: "", enabled: false, ready: false };
  let asr: SpeechServiceStatus = empty;
  const fetch = vi.fn(async (path: string, init?: RequestInit) => {
    if (init?.method === "PUT") {
      const { target, ...config } = JSON.parse(String(init.body));
      expect(target).toBe("asr");
      expect(init.headers).toMatchObject({ Authorization: "Bearer session" });
      asr = { ...config, ready: false, checked_at: "2026-12-06T00:00:00Z", error: "Connection refused" };
      return Response.json(asr);
    }
    if (path.endsWith("/probe")) {
      expect(JSON.parse(String(init?.body))).toEqual({ target: "asr" });
      asr = { ...asr, ready: true, error: undefined };
      return Response.json(asr);
    }
    return Response.json({ asr, tts: empty });
  });
  vi.stubGlobal("fetch", fetch);
  const user = userEvent.setup();
  render(<SpeechSettings enabled accessToken="session" />);

  const card = within(await screen.findByRole("form", { name: "ASR" }));
  const endpoint = card.getByRole("textbox", { name: "ASR endpoint" });
  const save = card.getByRole("button", { name: "Save" });
  const check = card.getByRole("button", { name: "Check" });

  await user.type(endpoint, "ws://localhost:10095");
  await user.click(card.getByRole("checkbox", { name: "ASR enabled" }));
  expect(check).toBeDisabled();
  await user.click(save);

  expect(await card.findByRole("alert")).toHaveTextContent("Connection refused");
  expect(asr.endpoint).toBe("ws://localhost:10095");
  expect(check).toBeEnabled();
  await user.click(check);

  expect(await card.findByText("Available")).toBeVisible();
  expect(card.queryByRole("alert")).not.toBeInTheDocument();
  expect(fetch.mock.calls.filter(([, init]) => !init?.method)).toHaveLength(1);
});

test("loads once per visit and saves the TTS switch independently of ASR", async () => {
  vi.useFakeTimers();
  const asr = { provider: "funasr", endpoint: "ws://localhost:10095", enabled: true, ready: true };
  let tts = { provider: "cosyvoice", endpoint: "http://localhost:9233", enabled: true, ready: true };
  const fetch = vi.fn(async (_path: string, init?: RequestInit) => {
    if (init?.method === "PUT") {
      expect(JSON.parse(String(init.body))).toEqual({
        target: "tts", provider: tts.provider, endpoint: tts.endpoint, enabled: false,
      });
      tts = { ...tts, enabled: false, ready: false };
      return Response.json(tts);
    }
    return Response.json({ asr, tts });
  });
  vi.stubGlobal("fetch", fetch);
  const settings = <StrictMode><SpeechSettings enabled accessToken="session" /></StrictMode>;
  const view = render(settings);
  await act(async () => vi.advanceTimersByTimeAsync(0));
  const ttsCard = within(screen.getByRole("form", { name: "TTS" }));
  fireEvent.click(ttsCard.getByRole("checkbox", { name: "TTS enabled" }));
  await act(async () => { fireEvent.click(ttsCard.getByRole("button", { name: "Save" })); });
  expect(ttsCard.getByText("Disabled")).toBeVisible();
  expect(screen.getByRole("checkbox", { name: "ASR enabled" })).toBeChecked();
  await act(async () => vi.advanceTimersByTimeAsync(15000));
  expect(fetch).toHaveBeenCalledTimes(2);
  view.unmount();
  render(settings);
  await act(async () => vi.advanceTimersByTimeAsync(0));
  expect(screen.getByRole("checkbox", { name: "TTS enabled" })).not.toBeChecked();
  expect(fetch).toHaveBeenCalledTimes(3);
});
