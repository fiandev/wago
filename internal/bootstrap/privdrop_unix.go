//go:build unix

package bootstrap

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// DropRootPrivileges chowns dataDirs and drops root to uid:gid when WAXUM_RUN_AS is set.
func DropRootPrivileges(runAs string, dataDirs []string) error {
	if strings.TrimSpace(runAs) == "" || os.Geteuid() != 0 {
		return nil
	}
	uid, gid, ok := parseRunAs(runAs)
	if !ok {
		return fmt.Errorf("WAXUM_RUN_AS must be <uid>:<gid> with non-zero ids, got %q", runAs)
	}

	for _, dir := range dataDirs {
		if dir == "" {
			continue
		}
		if err := os.MkdirAll(dir, 0o750); err != nil {
			continue
		}
		chownTree(dir, uid, gid)
	}

	if err := syscall.Setgroups([]int{}); err != nil {
		return fmt.Errorf("setgroups: %w", err)
	}
	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("setgid(%d): %w", gid, err)
	}
	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("setuid(%d): %w", uid, err)
	}
	if os.Geteuid() == 0 {
		return fmt.Errorf("still running as root after dropping privileges to %d:%d", uid, gid)
	}
	return nil
}

func parseRunAs(raw string) (int, int, bool) {
	parts := strings.Split(strings.TrimSpace(raw), ":")
	if len(parts) != 2 {
		return 0, 0, false
	}
	uid, err1 := strconv.Atoi(parts[0])
	gid, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || uid <= 0 || gid <= 0 {
		return 0, 0, false
	}
	return uid, gid, true
}

func chownTree(root string, uid, gid int) {
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.Type()&os.ModeSymlink != 0 {
			return nil
		}
		_ = os.Lchown(path, uid, gid)
		return nil
	})
}
