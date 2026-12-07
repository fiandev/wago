package bootstrap

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

// InstanceLock guards a storage root against two waxum processes sharing the same device stores.
type InstanceLock struct {
	path string
}

// AcquireInstanceLock writes a pidfile at <storagePath>/.waxum.lock, reclaiming stale PIDs.
func AcquireInstanceLock(storagePath string) (*InstanceLock, error) {
	if err := os.MkdirAll(storagePath, 0o750); err != nil {
		return nil, fmt.Errorf("create storage dir %s: %w", storagePath, err)
	}
	lockPath := filepath.Join(storagePath, ".waxum.lock")

	if raw, err := os.ReadFile(lockPath); err == nil {
		if pid, err := strconv.Atoi(strings.TrimSpace(string(raw))); err == nil && pid > 0 {
			if pid != os.Getpid() && pidIsAlive(pid) {
				return nil, fmt.Errorf(
					"another waxum process (pid %d) already owns %s; two instances sharing WHATSAPP_STORAGE_PATH causes WhatsApp servers to disconnect both in a loop",
					pid, lockPath,
				)
			}
		}
	}

	if err := os.WriteFile(lockPath, []byte(strconv.Itoa(os.Getpid())), 0o640); err != nil {
		return nil, fmt.Errorf("write pidfile %s: %w", lockPath, err)
	}
	return &InstanceLock{path: lockPath}, nil
}

// Release removes the instance lock pidfile.
func (l *InstanceLock) Release() error {
	if l == nil || l.path == "" {
		return nil
	}
	if err := os.Remove(l.path); err != nil && !os.IsNotExist(err) {
		return err
	}
	return nil
}

func pidIsAlive(pid int) bool {
	if runtime.GOOS == "linux" {
		_, err := os.Stat(fmt.Sprintf("/proc/%d", pid))
		return err == nil
	}
	proc, err := os.FindProcess(pid)
	return err == nil && proc != nil
}
