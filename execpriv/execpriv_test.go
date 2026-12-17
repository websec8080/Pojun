package execpriv

import "testing"

func TestPrivilegeZeroValueDisabled(t *testing.T) {
	var p Privilege
	if p.Enabled {
		t.Fatal("zero value must be disabled")
	}
}

func TestCurrentDefaultDisabled(t *testing.T) {
	Set(Privilege{})
	t.Cleanup(func() { Set(Privilege{}) })
	if Enabled() || Current().Enabled {
		t.Fatal("default must be disabled")
	}
}
