//go:build windows

package agent

import (
	"fmt"
	"os/exec"
)

func configureMCPProcess(cmd *exec.Cmd) {}

func terminateMCPProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	if err := exec.Command("taskkill", "/PID", fmt.Sprintf("%d", cmd.Process.Pid), "/T", "/F").Run(); err != nil {
		_ = cmd.Process.Kill()
	}
	return cmd.Wait()
}
