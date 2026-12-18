//go:build linux

// Package landlock applies a write-only Landlock policy to the calling process:
// once applied, the process may read and execute anything, but may only create,
// modify and remove files under the directories it was given. It is a
// best-effort hardening layer: an unsupported kernel or a failed rule simply
// means no confinement, never a broken process.
package landlock

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

// writeRights are the file-system actions a write-only policy handles. Reading
// and executing are never handled, so they stay allowed everywhere. REFER
// (rename/link) and TRUNCATE are deliberately left unhandled: the executor may
// still rename inside its own trees and truncate files it owns, which a
// write-only confinement does not need to forbid.
const writeRights = uint64(
	unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_CHAR |
		unix.LANDLOCK_ACCESS_FS_MAKE_DIR |
		unix.LANDLOCK_ACCESS_FS_MAKE_REG |
		unix.LANDLOCK_ACCESS_FS_MAKE_SOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_FIFO |
		unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_SYM |
		unix.LANDLOCK_ACCESS_FS_REMOVE_DIR |
		unix.LANDLOCK_ACCESS_FS_REMOVE_FILE)

// rulesetAttrSize is the ABI v1 size of struct landlock_ruleset_attr: just the
// handled_access_fs word. Passing exactly this keeps older kernels (which only
// know the v1 layout) happy; the extra fields are left zero and never sent.
const rulesetAttrSize = unsafe.Sizeof(uint64(0))

// Supported reports whether the running kernel offers Landlock (ABI >= 1).
func Supported() bool { return abi() >= 1 }

// RestrictWriteTo confines the calling process's writes to dirs. It is a no-op
// on kernels without Landlock. The caller must have set PR_SET_NO_NEW_PRIVS
// (or be otherwise no_new_privs) before calling, as Landlock requires it.
func RestrictWriteTo(dirs []string) error {
	if abi() < 1 {
		return nil
	}
	fd, err := createRuleset(writeRights)
	if err != nil {
		return err
	}
	defer unix.Close(fd)
	for _, dir := range dirs {
		if err := addPathBeneath(fd, dir); err != nil {
			return err
		}
	}
	return restrictSelf(fd)
}

// abi returns the highest Landlock ABI the kernel supports, or 0 when Landlock
// is unavailable (ENOSYS, EOPNOTSUPP) — the same probe landlock_create_ruleset
// performs with a null attr.
func abi() int {
	v, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, unix.LANDLOCK_CREATE_RULESET_VERSION)
	if errno != 0 {
		return 0
	}
	return int(v)
}

func createRuleset(handled uint64) (int, error) {
	attr := unix.LandlockRulesetAttr{Handled_access_fs: handled}
	fd, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET,
		uintptr(unsafe.Pointer(&attr)), rulesetAttrSize, 0)
	if errno != 0 {
		return 0, fmt.Errorf("landlock: create ruleset: %w", errno)
	}
	return int(fd), nil
}

func addPathBeneath(rulesetFD int, dir string) error {
	d, err := unix.Open(dir, unix.O_PATH|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("landlock: open %s: %w", dir, err)
	}
	defer unix.Close(d)
	attr := unix.LandlockPathBeneathAttr{Allowed_access: writeRights, Parent_fd: int32(d)}
	_, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(rulesetFD),
		unix.LANDLOCK_RULE_PATH_BENEATH, uintptr(unsafe.Pointer(&attr)), 0, 0, 0)
	if errno != 0 {
		return fmt.Errorf("landlock: add rule for %s: %w", dir, errno)
	}
	return nil
}

func restrictSelf(rulesetFD int) error {
	_, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, uintptr(rulesetFD), 0, 0)
	if errno != 0 {
		return fmt.Errorf("landlock: restrict self: %w", errno)
	}
	return nil
}
