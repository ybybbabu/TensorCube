package attachments

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"voice-agent-system/internal/branding"
)

// NewBatch 创建当前账号和对话专属的上传批次目录。
func NewBatch(ownerID, conversationID string) (string, error) {
	if ownerID == "" || conversationID == "" {
		return "", os.ErrPermission
	}
	root, err := storageRoot()
	if err != nil {
		return "", err
	}
	base := filepath.Dir(root)
	owner := filepath.Join(root, directoryKey(ownerID))
	conversation := filepath.Join(owner, directoryKey(conversationID))
	for _, path := range []string{base, root, owner, conversation} {
		if err := ensureDirectory(path); err != nil {
			return "", err
		}
	}
	return os.MkdirTemp(conversation, "upload-")
}

// ResolveRead 识别附件存储中的绝对路径，并限制到当前账号。历史分支可以读取同账号的原始附件。
func ResolveRead(ownerID, path string) (string, bool, error) {
	if !filepath.IsAbs(path) {
		return "", false, nil
	}
	root, err := storageRoot()
	if err != nil || !contains(root, path) {
		return "", false, nil
	}
	owner := filepath.Join(root, directoryKey(ownerID))
	if ownerID == "" || !contains(owner, path) {
		return "", true, os.ErrPermission
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return "", true, err
	}
	if !contains(owner, resolved) {
		return "", true, os.ErrPermission
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return "", true, err
	}
	if !info.Mode().IsRegular() {
		return "", true, os.ErrPermission
	}
	return resolved, true, nil
}

func SandboxPaths(ownerID string) (root, readable string) {
	root, err := storageRoot()
	if err != nil {
		return "", ""
	}
	if ownerID != "" {
		readable = filepath.Join(root, directoryKey(ownerID))
	}
	return root, readable
}

func IsManaged(path string) bool {
	root, err := storageRoot()
	if err != nil {
		return false
	}
	for current := path; ; current = filepath.Dir(current) {
		if contains(root, current) {
			return true
		}
		if resolved, err := filepath.EvalSymlinks(current); err == nil && contains(root, resolved) {
			return true
		}
		if filepath.Dir(current) == current {
			return false
		}
	}
}

func storageRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	home, err = filepath.Abs(home)
	if err != nil {
		return "", err
	}
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		return "", err
	}
	return filepath.Join(home, branding.HomeDirectory(), "attachments"), nil
}

func ensureDirectory(path string) error {
	err := os.Mkdir(path, 0o700)
	if err == nil || !os.IsExist(err) {
		return err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("附件目录不可用：%q", path)
	}
	return nil
}

func directoryKey(id string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(id)))
}

func contains(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}
