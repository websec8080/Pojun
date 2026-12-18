//go:build !linux

package agent

// killTaskOrphans sweeps /proc for detached survivors of a task, which exists
// only on Linux. Off Linux the process-group kill already covers everything.
func killTaskOrphans(taskDir string) int { return 0 }
