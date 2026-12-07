import { useCallback, useState } from "react";

export const ACCESS_TOKEN_STORAGE_KEY = "session.access-token";

export function useAuth(login: (account: string, password: string) => Promise<string>) {
  const [accessToken, setAccessToken] = useState(readStoredAccessToken);
  const [loginStatus, setLoginStatus] = useState("");
  const [isLoggingIn, setIsLoggingIn] = useState(false);

  const submitLogin = async (account: string, password: string) => {
    setIsLoggingIn(true);
    setLoginStatus("Signing in");

    try {
      const token = await login(account, password);
      storeAccessToken(token);
      setAccessToken(token);
      setLoginStatus("");
    } catch {
      setLoginStatus("Could not sign in");
    } finally {
      setIsLoggingIn(false);
    }
  };

  const clearToken = useCallback(() => {
    localStorage.removeItem(ACCESS_TOKEN_STORAGE_KEY);
    setAccessToken("");
  }, []);

  const setToken = useCallback((token: string) => {
    if (!token) {
      localStorage.removeItem(ACCESS_TOKEN_STORAGE_KEY);
      setAccessToken("");
      return;
    }
    storeAccessToken(token);
    setAccessToken(token);
  }, []);

  const refreshToken = useCallback(() => {
    const token = readStoredAccessToken();
    if (token) {
      setAccessToken(token);
    }
  }, []);

  return { accessToken, loginStatus, isLoggingIn, submitLogin, clearToken, setToken, refreshToken };
}

function readStoredAccessToken() {
  if (typeof window === "undefined") {
    return "";
  }

  return window.localStorage.getItem(ACCESS_TOKEN_STORAGE_KEY) ?? "";
}

function storeAccessToken(token: string) {
  if (typeof window === "undefined") {
    return;
  }

  window.localStorage.setItem(ACCESS_TOKEN_STORAGE_KEY, token);
}
