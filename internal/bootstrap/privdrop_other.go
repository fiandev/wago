//go:build !unix

package bootstrap

// DropRootPrivileges is a no-op on non-Unix platforms.
func DropRootPrivileges(_ string, _ []string) error {
	return nil
}
