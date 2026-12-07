import { BarChart3, ShieldCheck } from "lucide-react";
import { getBackendURL } from "../client/backendConfig";

/**
 * USAGE_STATS_ENABLED gates the anonymous-usage feature. While false the
 * product performs no consent fetch, shows no prompt, and exposes no
 * settings toggle — the backend collector is also disabled by its own
 * config, so nothing is tracked or uploaded. The persistence layer below
 * is kept ready for the future launch.
 */
export const USAGE_STATS_ENABLED = false;

export type UsageConsent = "granted" | "declined";

export interface UsageConsentState {
  usage_prompted: boolean;
  usage_consent: UsageConsent;
}

// The prompt/choice state lives in the backend database
// (user_runtime_settings.usage_prompted / usage_consent), not localStorage:
// it survives browser resets and is shared across devices. Read failures
// answer prompted=true so the dialog never disturbs the user on backend
// errors.
export async function fetchUsageConsent(accessToken: string): Promise<UsageConsentState> {
  if (!USAGE_STATS_ENABLED) return { usage_prompted: true, usage_consent: "declined" };
  try {
    const response = await fetch(`${getBackendURL()}/v1/usage-consent`, {
      headers: { Authorization: `Bearer ${accessToken}` },
    });
    if (!response.ok) return { usage_prompted: true, usage_consent: "declined" };
    const body = (await response.json()) as Partial<UsageConsentState>;
    return {
      usage_prompted: body.usage_prompted !== false,
      usage_consent: body.usage_consent === "granted" ? "granted" : "declined",
    };
  } catch {
    return { usage_prompted: true, usage_consent: "declined" };
  }
}

// persistUsageConsent records the user's choice and marks the prompt as
// shown. The endpoint patches only the usage fields, so other runtime
// settings are untouched.
export async function persistUsageConsent(accessToken: string, consent: UsageConsent): Promise<UsageConsentState> {
  if (!USAGE_STATS_ENABLED) return { usage_prompted: true, usage_consent: consent };
  await fetch(`${getBackendURL()}/v1/usage-consent`, {
    method: "PUT",
    headers: { Authorization: `Bearer ${accessToken}`, "Content-Type": "application/json" },
    body: JSON.stringify({ usage_consent: consent }),
  }).catch(() => undefined);
  return { usage_prompted: true, usage_consent: consent };
}

export function UsageStatsConsentDialog({ onDecide }: { onDecide(value: UsageConsent): void }) {
  const decide = (value: UsageConsent) => {
    onDecide(value);
  };
  return <div className="usage-consent-backdrop" role="presentation">
    <section className="usage-consent-dialog" role="dialog" aria-modal="true" aria-labelledby="usage-consent-title">
      <header><BarChart3 size={20} aria-hidden="true" /><strong id="usage-consent-title">帮助改进产品</strong></header>
      <p>
        是否愿意上报<b>匿名使用统计</b>？数据仅包含结构化功能埋点（如功能使用次数、运行时长），
        <b>不包含</b>消息正文、密钥、文件内容或完整工具参数。
      </p>
      <ul>
        <li>仅用于改进产品体验，不会关联个人身份</li>
        <li>可随时在「设置 → 性能」中开启或关闭</li>
      </ul>
      <footer>
        <button className="secondary-button" type="button" onClick={() => decide("declined")}>不，谢谢</button>
        <button className="primary-button" type="button" onClick={() => decide("granted")}><ShieldCheck size={15} aria-hidden="true" />愿意，匿名上报</button>
      </footer>
    </section>
  </div>;
}
