import { GitBranch } from "lucide-react";
import { useEffect, useState, type ReactNode } from "react";
import { getBackendURL } from "../client/backendConfig";
import { DirectoryPicker } from "./DirectoryPicker";

function useDirectoryBranch(accessToken: string | undefined, directory: string) {
  const [branch, setBranch] = useState("");
  const [isRepo, setIsRepo] = useState(false);
  useEffect(() => {
    setBranch("");
    setIsRepo(false);
    const path = directory.trim();
    if (!path || !accessToken) return;
    let canceled = false;
    fetch(`${getBackendURL()}/v1/workspace/branch?path=${encodeURIComponent(path)}`, {
      headers: { Authorization: `Bearer ${accessToken}` },
      cache: "no-store",
    })
      .then((response) => response.ok ? response.json() as Promise<{ branch?: string; is_repo?: boolean }> : undefined)
      .then((body) => {
        if (canceled || !body) return;
        setIsRepo(Boolean(body.is_repo));
        setBranch(body.branch ?? "");
      })
      .catch(() => undefined);
    return () => { canceled = true; };
  }, [accessToken, directory]);
  return { branch, isRepo };
}

export function WorkspaceDirectoryRow({
  accessToken,
  directory,
  label,
  primary = false,
  worktree = false,
  showWorktree = true,
  onDirectoryChange,
  onWorktreeChange,
  trailing,
}: {
  accessToken?: string;
  directory: string;
  label: string;
  primary?: boolean;
  worktree?: boolean;
  showWorktree?: boolean;
  onDirectoryChange(path: string): void;
  onWorktreeChange?(worktree: boolean): void;
  trailing?: ReactNode;
}) {
  const { branch, isRepo } = useDirectoryBranch(accessToken, directory);
  return <div className={`composer-workspace-item composer-workspace-row${primary ? " composer-workspace-row-primary" : " composer-workspace-row-additional"}`}>
    <DirectoryPicker compact bare accessToken={accessToken} label={label} value={directory} onChange={onDirectoryChange} />
    <span className="composer-branch-chip" data-repo={isRepo} title={isRepo ? `当前分支：${branch}` : "该目录不是 git 仓库"}>
      <GitBranch size={13} aria-hidden="true" />
      <span>{isRepo && branch ? branch : "非 git 仓库"}</span>
    </span>
    {showWorktree && onWorktreeChange ? <label className="composer-worktree-toggle" title="勾选后，该目录将在基于当前 HEAD 的临时 worktree 中运行，结束自动清理">
      <input type="checkbox" checked={worktree} onChange={(event) => onWorktreeChange(event.target.checked)} />
      <span>Worktree</span>
    </label> : null}
    {trailing}
  </div>;
}
