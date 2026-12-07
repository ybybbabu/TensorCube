import { expect, test } from "vitest";
import {
  DEFAULT_BACKEND_URL,
  getBackendURL,
  resolveBackendURL,
} from "../client/backendConfig";

test("桌面运行时服务地址优先于 Web 构建地址", () => {
  expect(
    resolveBackendURL(
      " https://desktop.example:9443/ ",
      "https://build.example:8443",
    ),
  ).toBe("https://desktop.example:9443");
});

test("Web 构建地址在没有桌面运行时配置时生效", () => {
  expect(resolveBackendURL(undefined, "http://192.168.1.20:9000/"))
    .toBe("http://192.168.1.20:9000");
});

test("空值或无效协议回退到默认服务地址", () => {
  expect(DEFAULT_BACKEND_URL).toBe("http://127.0.0.1:8085");
  expect(resolveBackendURL("", "ftp://invalid.example"))
    .toBe(DEFAULT_BACKEND_URL);
});

test("读取桌面 preload 暴露的运行时服务地址", () => {
  Object.defineProperty(window, "desktopBridge", {
    configurable: true,
    value: { serverURL: "http://10.0.0.8:8800/" },
  });

  expect(getBackendURL()).toBe("http://10.0.0.8:8800");

  delete (window as Window & { desktopBridge?: unknown }).desktopBridge;
});
