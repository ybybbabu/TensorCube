import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, test, vi } from "vitest";
import { ModelSelector } from "./ModelSelector";

afterEach(cleanup);

const providers = [
  {
    id: "provider-a",
    name: "供应商 A",
    protocol: "openai-chat" as const,
    baseUrl: "",
    apiKey: "",
    models: [{ id: "model-a", name: "模型 A" }, { id: "model-b", name: "模型 B" }],
  },
  {
    id: "provider-b",
    name: "供应商 B",
    protocol: "anthropic" as const,
    baseUrl: "",
    apiKey: "",
    models: [{ id: "model-c", name: "模型 C" }],
  },
];

describe("ModelSelector", () => {
  test("uses one trigger and exposes provider/model second-level selection", () => {
    const onChange = vi.fn();
    render(<ModelSelector providers={providers} providerId="provider-a" modelId="model-a" reasoningEffort="medium" onChange={onChange} />);

    expect(screen.getByRole("button", { name: "Model selector" }).textContent).toContain("模型 A");
    expect(screen.queryByText("供应商 A")).toBeNull();

    fireEvent.click(screen.getByRole("button", { name: "Model selector" }));
    // The current provider shows as a chip; hover opens the switch popover.
    fireEvent.click(screen.getByRole("button", { name: /供应商 A/ }));
    fireEvent.click(screen.getByRole("menuitemradio", { name: /供应商 B/ }));
    fireEvent.click(screen.getByRole("button", { name: "模型 C" }));

    expect(onChange).toHaveBeenCalledWith("provider-b", "model-c", "medium");
    expect(screen.getByRole("slider", { name: "推理强度" })).not.toBeNull();
  });

  test("changes reasoning effort with the range control", () => {
    const onChange = vi.fn();
    render(<ModelSelector providers={providers} providerId="provider-a" modelId="model-a" reasoningEffort="medium" onChange={onChange} />);

    fireEvent.click(screen.getByRole("button", { name: "Model selector" }));
    fireEvent.change(screen.getByRole("slider", { name: "推理强度" }), { target: { value: "3" } });

    expect(onChange).toHaveBeenCalledWith("provider-a", "model-a", "xhigh");
  });
});
