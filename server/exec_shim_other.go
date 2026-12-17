//go:build !unix

package server

import "github.com/chu0119/pojun/execpriv"

// The privilege drop cannot be applied off unix; ResolveExecPrivilege already
// returns a disabled privilege there, so these helpers are never called. They
// exist only so the package compiles.

func setExecutorUmask() {}

func prepareExecHome(p *execpriv.Privilege, dataDir string) error { return nil }

func shareWorkspace(dataDir string, uid, gid int) error { return nil }

func InstallBashShim(p execpriv.Privilege) error { return nil }

func RunExecShimIfRequested(argv []string) {}
