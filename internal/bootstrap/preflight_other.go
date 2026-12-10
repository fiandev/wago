//go:build !linux

package bootstrap

import "log/slog"

// CheckFDLimit is a no-op on non-Linux platforms.
func CheckFDLimit(_ *slog.Logger) {}
