import { AlertTriangle } from "lucide-react";
import { ACCESS_TOKEN_STORAGE_KEY } from "../hooks/useAuth";

interface SessionExpiredDialogProps {
  onReturnToLogin: () => void;
  onTokenRefreshed: () => void;
}

export function SessionExpiredDialog({
  onReturnToLogin,
  onTokenRefreshed,
}: SessionExpiredDialogProps) {
  const openNewTabLogin = () => {
    const originalToken = localStorage.getItem(ACCESS_TOKEN_STORAGE_KEY);
    localStorage.removeItem(ACCESS_TOKEN_STORAGE_KEY);

    const newWindow = window.open("/", "_blank");
    if (!newWindow) {
      if (originalToken) {
        localStorage.setItem(ACCESS_TOKEN_STORAGE_KEY, originalToken);
      }
      onReturnToLogin();
      return;
    }

    const poll = setInterval(() => {
      const currentToken = localStorage.getItem(ACCESS_TOKEN_STORAGE_KEY);
      if (currentToken && currentToken !== originalToken) {
        clearInterval(poll);
        onTokenRefreshed();
      }
    }, 500);
  };

  return (
    <div className="session-dialog-overlay" role="dialog" aria-modal="true">
      <div className="session-dialog">
        <div className="session-dialog-icon">
          <AlertTriangle size={28} aria-hidden="true" />
        </div>
        <h2>会话已过期</h2>
        <p>
          您的登录会话已过期，需要重新登录后才能继续操作。
          当前编辑的内容不会丢失，请选择登录方式。
        </p>
        <div className="session-dialog-actions">
          <button
            className="secondary-button"
            type="button"
            onClick={onReturnToLogin}
          >
            返回登录页
          </button>
          <button
            className="primary-button"
            type="button"
            onClick={openNewTabLogin}
          >
            在新页面中登录
          </button>
        </div>
      </div>
    </div>
  );
}
