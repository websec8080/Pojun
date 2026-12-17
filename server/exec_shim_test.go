package server

import (
	"testing"

	"github.com/chu0119/pojun/execpriv"
)

func TestResolveExecPrivilegeDisable(t *testing.T) {
	for _, uid := range []int{0, -1} {
		p, err := ResolveExecPrivilege(uid, 10001, false)
		if err != nil || p.Enabled {
			t.Fatalf("uid=%d must disable the drop: p=%+v err=%v", uid, p, err)
		}
	}
	// Explicit disable is not an error either.
	if _, err := ResolveExecPrivilege(0, 10001, true); err != nil {
		t.Fatalf("explicit disable should not error: %v", err)
	}
}

func TestResolveExecPrivilegeInvalid(t *testing.T) {
	cases := [][2]int{
		{10001, 0},    // gid 0 with positive uid
		{10001, -5},   // negative gid
		{1 << 31, 10001}, // uid overflow
		{10001, 1 << 31}, // gid overflow
	}
	for _, c := range cases {
		if _, err := ResolveExecPrivilege(c[0], c[1], false); err == nil {
			t.Fatalf("uid=%d gid=%d should error", c[0], c[1])
		}
	}
}

func TestResolveExecPrivilegeValid(t *testing.T) {
	p, err := ResolveExecPrivilege(10001, 10001, false)
	if execpriv.ServerIsRoot() {
		if err != nil || !p.Enabled || p.UID != 10001 || p.GID != 10001 {
			t.Fatalf("root must enable: p=%+v err=%v", p, err)
		}
		return
	}
	// Non-root: an implicit drop degrades to disabled without an error.
	if err != nil || p.Enabled {
		t.Fatalf("non-root implicit must disable silently: p=%+v err=%v", p, err)
	}
}

func TestResolveExecPrivilegeExplicitNonRoot(t *testing.T) {
	if execpriv.ServerIsRoot() {
		t.Skip("requires a non-root process")
	}
	if _, err := ResolveExecPrivilege(10001, 10001, true); err == nil {
		t.Fatal("an explicit drop on a non-root server must fail closed")
	}
}
