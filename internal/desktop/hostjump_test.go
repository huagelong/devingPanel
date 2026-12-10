package desktop

import (
	"slices"
	"strconv"
	"testing"

	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestReleaseTagCheckRejectsChangedJumpBeforeConnecting(t *testing.T) {
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	jump, err := store.AddHost(ctx, localstate.Host{
		Endpoint: hostcheck.Endpoint{Address: "jump.invalid", Port: 22, User: "qa"},
		Name:     "QA jump", Auth: "none", Fingerprint: "SHA256:before",
	})
	if err != nil {
		t.Fatal(err)
	}
	target, err := store.AddHost(ctx, localstate.Host{
		Endpoint: hostcheck.Endpoint{Address: "target.invalid", Port: 22, User: "qa"},
		Auth:     "none", JumpIDs: strconv.FormatInt(jump.ID, 10),
	})
	if err != nil {
		t.Fatal(err)
	}
	check := releaseCheck{phase: "ready", jumpHosts: []localstate.Host{jump}}
	if !check.targetMatches(ctx, store, target) {
		t.Fatal("unchanged jump configuration was rejected")
	}
	if err := store.SetHostFingerprint(ctx, jump.ID, jump.Fingerprint, "SHA256:after"); err != nil {
		t.Fatal(err)
	}
	if phase := checkReleaseTags(ctx, store, target, &check); phase != "host-changed" {
		t.Fatalf("expected stale review to be rejected before connecting, got %q", phase)
	}
}

func TestOrderedJumpHosts(t *testing.T) {
	first := localstate.Host{ID: 1, Endpoint: hostcheck.Endpoint{Address: "first.example", Port: 22}}
	second := localstate.Host{ID: 2, Endpoint: hostcheck.Endpoint{Address: "second.example", Port: 22}, JumpIDs: "1"}
	target := localstate.Host{ID: 3, Endpoint: hostcheck.Endpoint{Address: "target.example", Port: 22}, JumpIDs: "2"}
	hosts := []localstate.Host{second, first}
	chain, ok := orderedJumpHosts(target, hosts)
	if !ok || !slices.Equal(chain, []localstate.Host{first, second}) {
		t.Fatalf("wrong jump order: %v", chain)
	}
	for _, ids := range []string{"2,1", "2,2", "3", "999"} {
		target.JumpIDs = ids
		if _, ok := orderedJumpHosts(target, hosts); ok {
			t.Fatalf("accepted invalid jump chain %q", ids)
		}
	}
	target.JumpIDs = "2"
	hosts[1].JumpIDs = "2"
	if _, ok := orderedJumpHosts(target, hosts); ok {
		t.Fatal("accepted an indirect cycle")
	}
}

func TestReleaseTagCheckRejectsChangedDirectHostBeforeConnecting(t *testing.T) {
	ctx := t.Context()
	store, err := localstate.Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	target, err := store.AddHost(ctx, localstate.Host{
		Endpoint: hostcheck.Endpoint{Address: "target.invalid", Port: 22, User: "qa"},
		Name:     "QA target", Auth: "none", Fingerprint: "SHA256:before",
	})
	if err != nil {
		t.Fatal(err)
	}
	check := releaseCheck{phase: "ready"}
	if !check.targetMatches(ctx, store, target) {
		t.Fatal("unchanged direct target was rejected")
	}
	if err := store.SetHostFingerprint(ctx, target.ID, target.Fingerprint, "SHA256:after"); err != nil {
		t.Fatal(err)
	}
	if phase := checkReleaseTags(ctx, store, target, &check); phase != "host-changed" {
		t.Fatalf("expected stale target to be rejected before connecting, got %q", phase)
	}
	if err := store.DeleteHost(ctx, target.ID); err != nil {
		t.Fatal(err)
	}
	if phase := checkReleaseTags(ctx, store, target, &check); phase != "host-changed" {
		t.Fatalf("expected deleted target to be rejected before connecting, got %q", phase)
	}
}
