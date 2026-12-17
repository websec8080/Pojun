package server

import (
	"errors"
	"strings"
	"testing"

	"github.com/chu0119/pojun/execpriv"
)

func TestIsolationRequired(t *testing.T) {
	on := execpriv.Privilege{Enabled: true, UID: 10001, GID: 10001}
	if !isolationRequired("linux", on) {
		t.Fatal("linux + enabled must require isolation")
	}
	if isolationRequired("darwin", on) {
		t.Fatal("non-linux must not require isolation")
	}
	if isolationRequired("linux", execpriv.Privilege{}) {
		t.Fatal("disabled drop must not require isolation")
	}
}

func TestEnforceIsolationPass(t *testing.T) {
	st, err := EnforceIsolation("linux", execpriv.Privilege{Enabled: true}, nil, false)
	if err != nil || st.Mode != IsolationIsolated {
		t.Fatalf("pass: got mode=%q err=%v", st.Mode, err)
	}
}

func TestEnforceIsolationFailClosed(t *testing.T) {
	_, err := EnforceIsolation("linux", execpriv.Privilege{Enabled: true}, errors.New("boom"), false)
	if err == nil {
		t.Fatal("linux+enabled without opt-out must fail closed")
	}
}

func TestEnforceIsolationDegraded(t *testing.T) {
	// Opt-out on a host where isolation is expected degrades.
	st, err := EnforceIsolation("linux", execpriv.Privilege{Enabled: true}, errors.New("boom"), true)
	if err != nil || st.Mode != IsolationDegraded || st.Reason == "" {
		t.Fatalf("opt-out: got mode=%q reason=%q err=%v", st.Mode, st.Reason, err)
	}
	// A host that cannot isolate degrades even without an opt-out.
	st, err = EnforceIsolation("darwin", execpriv.Privilege{}, errors.New("boom"), false)
	if err != nil || st.Mode != IsolationDegraded {
		t.Fatalf("non-linux: got mode=%q err=%v", st.Mode, err)
	}
}

func TestDegradedBannerMentionsCause(t *testing.T) {
	joined := strings.Join(degradedBanner(errors.New("specific failure")), "\n")
	if !strings.Contains(joined, "specific failure") {
		t.Fatalf("banner should name the cause:\n%s", joined)
	}
}
