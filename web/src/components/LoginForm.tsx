import { FormEvent, useState } from "react";
import { PRODUCT_NAME, PRODUCT_NAME_ZH } from "../client/branding";
import { Bot } from "lucide-react";
import { LoginBackdrop } from "./LoginBackdrop";

interface LoginFormProps {
  status: string;
  isSubmitting: boolean;
  onSubmit(account: string, password: string): void;
}

export function LoginForm({ status, isSubmitting, onSubmit }: LoginFormProps) {
  const [account, setAccount] = useState("");
  const [password, setPassword] = useState("");

  const submit = (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    onSubmit(account, password);
  };

  return (
    <main className="login-shell">
      <LoginBackdrop />
      <form className="login-panel" onSubmit={submit}>
        <p className="eyebrow">
          <Bot size={14} aria-hidden="true" />
          {PRODUCT_NAME} · {PRODUCT_NAME_ZH}
        </p>
        <h1 aria-label="Agent login">进入你的智能工作台</h1>
        <p className="login-intro">连接模型、工具与工作空间，继续你的 Agent 对话。</p>

        <label>
          <span>Account</span>
          <input
            aria-label="Account"
            autoComplete="username"
            type="text"
            value={account}
            onChange={(event) => setAccount(event.target.value)}
          />
        </label>

        <label>
          <span>Password</span>
          <input
            aria-label="Password"
            autoComplete="current-password"
            type="password"
            value={password}
            onChange={(event) => setPassword(event.target.value)}
          />
        </label>

        <button className="primary-button" type="submit" disabled={isSubmitting}>
          {isSubmitting ? "Signing in" : "Log in"}
        </button>

        {status ? (
          <p className="login-status" aria-live="polite">
            {status}
          </p>
        ) : null}
      </form>
    </main>
  );
}
