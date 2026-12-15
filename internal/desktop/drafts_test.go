package desktop

import (
	"testing"

	"github.com/huagelong/devingPanel/internal/localstate"
	"github.com/huagelong/devingPanel/internal/projectconfig"
)

func TestVariableDraftProtection(t *testing.T) {
	app := New(t.Context())
	editor := makeProjectEditor(localstate.Project{ID: 7}, projectconfig.Manifest{}, nil, []int64{3})
	app.projects.editor.Set(editor)
	form := &editor.environment
	form.records.Set([]localstate.EnvironmentVariable{{HostID: 3, Name: "TOKEN", CredentialRef: "saved"}})
	form.scope.Set(3)
	form.name.Set("TOKEN")
	form.editing.Set(true)
	form.expanded.Set(true)
	if editor.dirty() {
		t.Error("opening an unchanged secret marked it dirty")
	}
	form.sensitive.Set(false)
	if app.validVariableDraft(form, 3) {
		t.Error("allowed replacing a secret with an implicit blank")
	}
	form.value.Set("new")
	if !app.validVariableDraft(form, 3) || !app.backupRestoreLocked() {
		t.Error("expected a valid draft protected from restore")
	}
	app.screenLock.config.Set(localstate.ScreenLock{Minutes: 5})
	app.lockScreen()
	if form.name.Get() != "TOKEN" || form.value.Get() != "" {
		t.Error("lock must retain the key and erase the pending conversion")
	}
}

func TestOrdinaryVariableSurvivesLock(t *testing.T) {
	app := New(t.Context())
	editor := makeProjectEditor(localstate.Project{}, projectconfig.Manifest{}, nil, nil)
	app.projects.editor.Set(editor)
	if !app.backupRestoreLocked() {
		t.Error("new project can be overwritten")
	}
	editor.environment.name.Set("PORT")
	editor.environment.value.Set("8080")
	editor.environment.sensitive.Set(false)
	app.screenLock.config.Set(localstate.ScreenLock{Minutes: 5})
	app.lockScreen()
	if editor.environment.value.Get() != "8080" {
		t.Fatal("lost ordinary draft")
	}
}
