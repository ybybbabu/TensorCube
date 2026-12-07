package provider

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FileAccessPolicy 仅控制沙箱文件访问，不改变工具审批或网络权限。
type FileAccessPolicy struct {
	Mode           string   `json:"mode"`
	Directories    []string `json:"directories,omitempty"`
	AllowSensitive bool     `json:"allow_sensitive"`
}

func NormalizeFileAccess(policy FileAccessPolicy) (FileAccessPolicy, error) {
	if policy.Mode == "" {
		policy.Mode = "workspace"
	}
	if policy.Mode != "workspace" && policy.Mode != "custom" && policy.Mode != "all" {
		return FileAccessPolicy{}, fmt.Errorf("invalid sandbox file access mode %q", policy.Mode)
	}
	directories := make([]string, 0, len(policy.Directories))
	seen := make(map[string]bool)
	for _, directory := range policy.Directories {
		directory = strings.TrimSpace(directory)
		if directory == "" {
			continue
		}
		if directory == "~" || strings.HasPrefix(directory, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return FileAccessPolicy{}, err
			}
			if directory == "~" {
				directory = home
			} else {
				directory = filepath.Join(home, strings.TrimPrefix(directory, "~/"))
			}
		}
		if !filepath.IsAbs(directory) {
			return FileAccessPolicy{}, fmt.Errorf("sandbox directory must be absolute: %s", directory)
		}
		directory = filepath.Clean(directory)
		if !seen[directory] {
			directories = append(directories, directory)
			seen[directory] = true
		}
	}
	policy.Directories = directories
	return policy, nil
}
