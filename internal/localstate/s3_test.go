package localstate

import "testing"

func TestS3SettingsCredentialRotation(t *testing.T) {
	ctx := t.Context()
	store, err := Open(ctx, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	config := S3Settings{Endpoint: "https://s3.example.test", Bucket: "archive", CredentialRef: "reference-one"}
	if err := store.SaveS3Settings(ctx, config, ""); err != nil {
		t.Fatal(err)
	}
	if loaded, err := store.S3Settings(ctx); err != nil || loaded != config {
		t.Fatalf("settings did not round trip: %v", err)
	}
	config.CredentialRef = "reference-two"
	if err := store.SaveS3Settings(ctx, config, "reference-one"); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveS3Settings(ctx, S3Settings{}, "reference-one"); err == nil {
		t.Fatal("stale settings overwrote newer credentials")
	}
	refs, err := store.HostCredentialsToRemove(ctx)
	if err != nil || len(refs) != 1 || refs[0] != "reference-one" {
		t.Fatalf("wrong cleanup queue: %v %v", refs, err)
	}
}
