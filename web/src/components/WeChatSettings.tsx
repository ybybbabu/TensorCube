import { Activity, MessageCircle, QrCode, Save } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { getBackendURL } from "../client/backendConfig";

interface WeChatSettingsProps {
  accessToken: string;
  defaultAgentId?: string;
  defaultWorkingDir?: string;
}

interface WeChatConfig {
  enabled: boolean;
  account_id: string;
  token_configured: boolean;
  base_url: string;
  default_agent_id: string;
  working_dir: string;
}

interface WeChatRuntimeStatus {
  enabled: boolean;
  configured: boolean;
  worker_running: boolean;
  polling: boolean;
  state: "disabled" | "configuration_required" | "starting" | "connecting" | "connected" | "error" | "stopped";
  connection: "long_polling";
  last_success_at?: string;
  last_error?: string;
}

export function WeChatSettings({ accessToken, defaultAgentId, defaultWorkingDir }: WeChatSettingsProps) {
  const [config, setConfig] = useState<WeChatConfig>({ enabled: false, account_id: "", token_configured: false, base_url: "https://ilinkai.weixin.qq.com", default_agent_id: defaultAgentId ?? "", working_dir: defaultWorkingDir ?? "" });
  const [status, setStatus] = useState("未配置");
  const [saving, setSaving] = useState(false);
  const [qrCode, setQrCode] = useState<{ code: string; content: string } | null>(null);
  const [scanning, setScanning] = useState(false);
  const [runtimeStatus, setRuntimeStatus] = useState<WeChatRuntimeStatus | null>(null);

  const loadConfig = useCallback(async (updateStatus = true) => {
    const response = await fetch(`${getBackendURL()}/v1/bots/wechat`, { headers: { Authorization: `Bearer ${accessToken}` } });
    if (!response.ok) throw new Error((await response.text()) || "读取微信配置失败");
    const next = await response.json() as WeChatConfig;
    const withDefaults = {
      ...next,
      default_agent_id: next.default_agent_id || defaultAgentId || "",
      working_dir: next.working_dir || defaultWorkingDir || "",
    };
    setConfig(withDefaults);
    if (updateStatus) setStatus(next.token_configured ? "已配置" : "未配置");
    return withDefaults;
  }, [accessToken, defaultAgentId, defaultWorkingDir]);

  const loadRuntimeStatus = useCallback(async () => {
    const response = await fetch(`${getBackendURL()}/v1/bots/wechat/status`, { headers: { Authorization: `Bearer ${accessToken}` } });
    if (!response.ok) throw new Error((await response.text()) || "读取微信运行状态失败");
    const next = await response.json() as WeChatRuntimeStatus;
    setRuntimeStatus(next);
    return next;
  }, [accessToken]);

  useEffect(() => {
    let canceled = false;
    void loadConfig()
      .catch((error: unknown) => {
        if (!canceled) setStatus(error instanceof Error ? error.message : "读取微信配置失败");
      });
    void loadRuntimeStatus().catch(() => undefined);
    return () => { canceled = true; };
  }, [loadConfig, loadRuntimeStatus]);

  useEffect(() => {
    if (!config.enabled) return;
    const timer = window.setInterval(() => { void loadRuntimeStatus().catch(() => undefined); }, 4000);
    return () => window.clearInterval(timer);
  }, [config.enabled, loadRuntimeStatus]);

  const save = async (nextConfig = config, updateStatus = true) => {
    setSaving(true);
    if (updateStatus) setStatus("保存中...");
    try {
      const configToSave = {
        ...nextConfig,
        default_agent_id: nextConfig.default_agent_id || defaultAgentId || "",
        working_dir: nextConfig.working_dir || defaultWorkingDir || "",
      };
      const response = await fetch(`${getBackendURL()}/v1/bots/wechat`, {
        method: "PUT",
        headers: { Authorization: `Bearer ${accessToken}`, "Content-Type": "application/json" },
        body: JSON.stringify(configToSave),
      });
      if (!response.ok) throw new Error((await response.text()) || "保存微信配置失败");
      const next = await response.json() as WeChatConfig;
      setConfig(next);
      void loadRuntimeStatus().catch(() => undefined);
      if (updateStatus) setStatus("已保存");
      return next;
    } catch (error: unknown) {
      if (updateStatus) setStatus(error instanceof Error ? error.message : "保存微信配置失败");
      throw error;
    } finally {
      setSaving(false);
    }
  };

  const startScan = async () => {
    setScanning(true);
    setStatus("正在保存配置并获取二维码...");
    try {
      // Persist editable fields before polling so QR confirmation can refresh
      // server state without losing the user's form values.
      await save(config, false);
      const response = await fetch(`${getBackendURL()}/v1/bots/wechat/qrcode`, { method: "POST", headers: { Authorization: `Bearer ${accessToken}` } });
      if (!response.ok) throw new Error((await response.text()) || "获取二维码失败");
      const next = await response.json() as { code: string; content: string };
      setQrCode(next);
      setStatus("请使用微信扫码");
    } catch (error) {
      setStatus(error instanceof Error ? error.message : "获取二维码失败");
      setScanning(false);
    }
  };

  useEffect(() => {
    if (!qrCode) return;
    let canceled = false;
    let handled = false;
    const timer = window.setInterval(() => {
      void fetch(`${getBackendURL()}/v1/bots/wechat/qrcode/status?code=${encodeURIComponent(qrCode.code)}`, { headers: { Authorization: `Bearer ${accessToken}` } })
        .then(async (response) => {
          if (!response.ok) throw new Error((await response.text()) || "读取扫码状态失败");
          return response.json() as Promise<{ status: string; account_id?: string }>;
        })
        .then(async (result) => {
          if (canceled || handled) return;
          if (result.status === "confirmed") {
            handled = true;
            setQrCode(null);
            setScanning(false);
            setStatus("扫码成功，正在读取配置");
            try {
              const next = await loadConfig(false);
              if (!next.enabled) {
                setStatus("扫码成功，请开启微信 Bot 并保存");
              } else if (!next.default_agent_id || !next.working_dir) {
                setStatus("扫码成功，请补充默认 Agent ID 和工作目录并保存");
              } else {
                setStatus("扫码成功，Bot 正在启动");
              }
            } catch (error: unknown) {
              setStatus(error instanceof Error ? error.message : "读取微信配置失败");
            }
          } else if (result.status === "expired") {
            setQrCode(null);
            setScanning(false);
            setStatus("二维码已过期，请重新扫码");
          } else if (result.status === "scaned" || result.status === "scanned") {
            setStatus("已扫码，请在微信中确认");
          }
        })
        .catch((error: unknown) => {
          if (!canceled && !handled) setStatus(error instanceof Error ? error.message : "读取扫码状态失败");
        });
    }, 1500);
    return () => { canceled = true; window.clearInterval(timer); };
  }, [qrCode, accessToken, loadConfig]);

  return (
    <section className="panel config-panel">
      <div className="panel-heading"><MessageCircle size={18} aria-hidden="true" /><h2>微信 Bot</h2></div>
      <p className="muted-status">通过微信扫码连接 iLink Bot。扫码成功后账号和 Token 会自动保存。</p>
      <div className="wechat-runtime-status" data-state={runtimeStatus?.state ?? "unknown"} aria-live="polite">
        <Activity size={17} aria-hidden="true" />
        <div><strong>{runtimeStatusLabel(runtimeStatus)}</strong><span>连接方式：HTTP 长轮询</span></div>
        {runtimeStatus?.last_success_at ? <small>最近成功 {formatRuntimeTime(runtimeStatus.last_success_at)}</small> : null}
        {runtimeStatus?.last_error ? <small className="wechat-runtime-error">{runtimeStatus.last_error}</small> : null}
      </div>
      <div className="wechat-setting-row">
        <label className="wechat-toggle">
          <span>启用微信 Bot</span>
          <input type="checkbox" checked={config.enabled} onChange={(event) => setConfig({ ...config, enabled: event.target.checked })} />
          <i aria-hidden="true" />
        </label>
      </div>
      <div className="wechat-fields">
        <label><span>iLink 地址</span><input value={config.base_url} onChange={(event) => setConfig({ ...config, base_url: event.target.value })} /></label>
        <label><span>默认 Agent ID</span><input value={config.default_agent_id || defaultAgentId || ""} onChange={(event) => setConfig({ ...config, default_agent_id: event.target.value })} placeholder="保存后的 Agent ID" /></label>
        <label><span>工作目录</span><input value={config.working_dir || defaultWorkingDir || ""} onChange={(event) => setConfig({ ...config, working_dir: event.target.value })} placeholder="/path/to/workspace" /></label>
      </div>
      <div className="wechat-actions">
        <button className="secondary-button" type="button" onClick={() => void startScan()} disabled={scanning}><QrCode size={16} aria-hidden="true" />{scanning ? "等待扫码" : "扫码连接微信"}</button>
      </div>
      {qrCode ? <div className="wechat-qrcode"><img src={`https://api.qrserver.com/v1/create-qr-code/?size=240x240&data=${encodeURIComponent(qrCode.content)}`} alt="微信 Bot 登录二维码" /><small>二维码来自微信 iLink 登录服务，有效期有限。</small></div> : null}
      <div className="wechat-actions">
        <button className="primary-button" type="button" onClick={() => void save()} disabled={saving}><Save size={16} aria-hidden="true" />{saving ? "保存中" : "保存"}</button>
      </div>
      <p className="muted-status" aria-live="polite">{status}</p>
    </section>
  );
}

function runtimeStatusLabel(status: WeChatRuntimeStatus | null) {
  if (!status) return "正在检测通道状态";
  if (status.state === "disabled") return "通道未启用";
  if (status.state === "configuration_required") return "配置不完整";
  if (status.state === "starting") return "正在启动通道";
  if (status.state === "connecting") return status.polling ? "长轮询连接中" : "正在建立长轮询";
  if (status.state === "connected") return "长轮询已连接";
  if (status.state === "error") return "长轮询异常，正在重试";
  return "通道已停止";
}

function formatRuntimeTime(value: string) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? value : date.toLocaleString();
}
