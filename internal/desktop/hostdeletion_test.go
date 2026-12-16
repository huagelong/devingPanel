package desktop

import (
	"errors"
	"slices"
	"testing"

	"github.com/egoist/mygo"
	"github.com/huagelong/devingPanel/internal/hostcheck"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestHostCredentialCleanupRetriesAfterReopening(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := localstate.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	host, err := store.AddHost(ctx, localstate.Host{
		Endpoint: hostcheck.Endpoint{Address: "qa.invalid", Port: 22, User: "qa"},
		Name:     "QA", Auth: "password", CredentialRef: "host-qa",
	})
	if err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	if err := store.DeleteHost(ctx, host.ID); err != nil {
		_ = store.Close()
		t.Fatal(err)
	}
	complete := removeQueuedHostCredentials(ctx, store, func(string) error {
		return errors.New("test credential store unavailable")
	})
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if complete {
		t.Fatal("failed credential removal marked complete")
	}
	store, err = localstate.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	var attempted []string
	if !removeQueuedHostCredentials(ctx, store, func(ref string) error {
		attempted = append(attempted, ref)
		return mygo.ErrSecretNotFound
	}) || !slices.Equal(attempted, []string{host.CredentialRef}) {
		t.Fatalf("startup retry did not handle the saved cleanup entry: %v", attempted)
	}
	if refs, err := store.HostCredentialsToRemove(ctx); err != nil || len(refs) != 0 {
		t.Fatalf("cleanup queue was not cleared: %v, %v", refs, err)
	}
}
