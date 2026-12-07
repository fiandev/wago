package bootstrap

import (
	"log/slog"
	"runtime"
	"syscall"
)

// CheckFDLimit warns when RLIMIT_NOFILE is below the recommended 65536 floor on Linux.
func CheckFDLimit(logger *slog.Logger) {
	if runtime.GOOS != "linux" {
		return
	}
	const recommended uint64 = 65536
	var rlim syscall.Rlimit
	if err := syscall.Getrlimit(syscall.RLIMIT_NOFILE, &rlim); err != nil {
		return
	}
	if rlim.Cur < recommended {
		logger.Warn("RLIMIT_NOFILE below recommended floor",
			"soft_limit", rlim.Cur,
			"recommended", recommended,
			"approx_max_sessions", rlim.Cur/70,
		)
	} else {
		logger.Info("FD limit OK", "soft_limit", rlim.Cur)
	}
}
