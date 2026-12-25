package localstate

import (
	"errors"
	"slices"
	"testing"
)

func TestHostGroupLifecyclePreservesTargets(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	store, err := Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	host, err := store.AddHost(ctx, Host{Name: "Legacy host", Group: "Legacy"})
	must(err)
	_, err = store.CreateHostGroup(ctx, " Empty ")
	must(err)
	must(store.Close())
	store, err = Open(ctx, dir)
	must(err)
	defer store.Close()
	groups, err := store.HostGroups(ctx)
	if err != nil || !slices.Equal(groups, []string{"Empty", "Legacy"}) {
		t.Fatalf("empty group or upgraded host group missing: %v, %v", groups, err)
	}
	if _, err := store.CreateHostGroup(ctx, "Empty"); !errors.Is(err, ErrHostGroupExists) {
		t.Fatalf("duplicate group: %v", err)
	}
	if _, err := store.CreateHostGroup(ctx, "未分组"); !errors.Is(err, ErrHostGroupName) {
		t.Fatalf("reserved group: %v", err)
	}
	project, err := store.ImportProject(ctx, t.TempDir())
	must(err)
	must(store.SaveProjectTargets(ctx, project.ID, []int64{host.ID}))
	if _, err := store.RenameHostGroup(ctx, "Legacy", "Renamed"); !errors.Is(err, ErrHostGroupUnavailable) {
		t.Fatalf("renamed a group used by a project: %v", err)
	}
	must(store.SaveProjectTargets(ctx, project.ID, nil))
	_, err = store.RenameHostGroup(ctx, "Legacy", "Renamed")
	must(err)
	hosts, err := store.Hosts(ctx)
	if err != nil || len(hosts) != 1 || hosts[0].Group != "Renamed" || hosts[0].ID != host.ID {
		t.Fatalf("rename did not update existing host: %v, %v", hosts, err)
	}
	if err := store.DeleteHostGroup(ctx, "Renamed"); !errors.Is(err, ErrHostGroupUnavailable) {
		t.Fatalf("deleted a populated group: %v", err)
	}
	must(store.DeleteHostGroup(ctx, "Empty"))

	// 环境代号自动填充、显式设置、判重及重命名保留。
	_, err = store.CreateHostGroup(ctx, "prod")
	must(err)
	codes, err := store.HostGroupEnvCodes(ctx)
	must(err)
	if codes["prod"] != "prod" {
		t.Fatalf("expected auto env_code prod, got %+v", codes)
	}
	_, err = store.CreateHostGroup(ctx, "测试环境")
	must(err)
	if err := store.SetHostGroupEnvCode(ctx, "测试环境", "prod"); !errors.Is(err, ErrHostGroupEnvCode) {
		t.Fatalf("expected duplicate env_code error, got %v", err)
	}
	must(store.SetHostGroupEnvCode(ctx, "测试环境", "test"))
	_, err = store.RenameHostGroup(ctx, "测试环境", "QA 环境")
	must(err)
	codes, err = store.HostGroupEnvCodes(ctx)
	must(err)
	if codes["QA 环境"] != "test" {
		t.Fatalf("rename dropped env_code: %+v", codes)
	}
}
