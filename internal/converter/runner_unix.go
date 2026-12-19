//go:build unix

package converter

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// Give a tool and its helpers a private process group so cancellation does
// not leave an encoder or PDF renderer running in the background.
func configureProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
}
