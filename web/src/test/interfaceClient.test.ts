import { afterEach, expect, test, vi } from "vitest";
import { InterfaceHttpClient } from "../client/interfaceClient";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

test("accepts an empty 202 response from interface automation actions", async () => {
  const fetchMock = vi.fn(async () => new Response(null, { status: 202 }));
  vi.stubGlobal("fetch", fetchMock);

  await expect(new InterfaceHttpClient("http://api.example").runAutomation("token", "interface_1"))
    .resolves.toBeUndefined();
  expect(fetchMock).toHaveBeenCalledWith(
    "http://api.example/v1/interfaces/interface_1/automation/run",
    expect.objectContaining({ method: "POST" }),
  );
});
