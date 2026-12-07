import { useEffect, useState } from "react";
import {
  connectionUnavailableMessage,
  probeRuntimeConnection,
  type RuntimeConnectionProbe,
} from "../client/runtimeHealth";
import type { RuntimeConfig } from "../client/runtimeConfig";

const retryIntervalMs = 10000;

export type RuntimeConnectionPhase = "checking" | "online" | "offline";

export interface RuntimeConnectionState {
  phase: RuntimeConnectionPhase;
  status: string;
}

interface UseRuntimeConnectionOptions {
  accessToken: string;
  config: RuntimeConfig;
  enabled: boolean;
  probe?: RuntimeConnectionProbe;
}

export function useRuntimeConnection({
  accessToken,
  config,
  enabled,
  probe = probeRuntimeConnection,
}: UseRuntimeConnectionOptions) {
  const [state, setState] = useState<RuntimeConnectionState>({
    phase: "checking",
    status: "Checking connection",
  });

  useEffect(() => {
    if (!enabled) {
      setState({ phase: "checking", status: "Checking connection" });
      return;
    }

    let canceled = false;
    const check = async (showChecking: boolean) => {
      if (showChecking && !canceled) {
        setState({ phase: "checking", status: "Checking connection" });
      }
      try {
        await probe(config, accessToken);
        if (!canceled) {
          setState({ phase: "online", status: "Ready" });
        }
      } catch (error) {
        if (!canceled) {
          setState({
            phase: "offline",
            status: `${connectionUnavailableMessage(config)}${error instanceof Error && error.message ? `: ${error.message}` : ""}`,
          });
        }
      }
    };

    void check(true);
    const retry = window.setInterval(() => void check(false), retryIntervalMs);
    return () => {
      canceled = true;
      window.clearInterval(retry);
    };
  }, [accessToken, config, enabled, probe]);

  return state;
}
