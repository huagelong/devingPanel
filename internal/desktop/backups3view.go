package desktop

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/huagelong/devingPanel/internal/localstate"
)

type s3Credential struct{ Access, Secret string }

func loadS3Credential(ref string) (s3Credential, error) {
	var credential s3Credential
	raw, err := mygo.Secrets.Get(ref)
	if err != nil {
		return credential, err
	}
	defer clear(raw)
	err = json.Unmarshal(raw, &credential)
	return credential, err
}

func (a *App) s3BackupSettings(preview func([]byte, string) error) {
	ctx, cancel := context.WithCancel(a.ctx)
	ui.OnCleanup(cancel)
	store := a.store
	saved := ui.NewSignal(localstate.S3Settings{})
	endpoint, region, bucket, prefix := ui.NewSignal(""), ui.NewSignal("us-east-1"), ui.NewSignal(""), ui.NewSignal("")
	access, secret := ui.NewSignal(""), ui.NewSignal("")
	pathStyle := ui.NewSignal(false)
	busy, loaded := ui.NewSignal(false), ui.NewSignal(false)
	message, remove := ui.NewSignal(""), ui.NewSignal("")
	objects := ui.NewSignalFunc([]types.Object(nil), nil)
	ui.OnCleanup(func() { access.Set(""); secret.Set("") })
	work := func(operation func(context.Context) error, done func(error)) {
		busy.Set(true)
		message.Set("")
		go func() {
			request, stop := context.WithTimeout(ctx, 45*time.Second)
			defer stop()
			err := operation(request)
			mygo.RunOnMain(func() {
				if ctx.Err() == nil {
					busy.Set(false)
					done(err)
				}
			})
		}()
	}
	load := func() {
		var config localstate.S3Settings
		var items []types.Object
		var listFailed bool
		work(func(request context.Context) error {
			var err error
			config, err = store.S3Settings(request)
			if err == nil && config.CredentialRef != "" {
				credential, credentialErr := loadS3Credential(config.CredentialRef)
				remote, remoteErr := newS3Backup(config, credential.Access, credential.Secret, nil)
				listFailed = credentialErr != nil || remoteErr != nil
				if !listFailed {
					items, remoteErr = remote.list(request)
					listFailed = remoteErr != nil
				}
			}
			return err
		}, func(err error) {
			if err != nil {
				message.Set(a.t("无法读取 S3 设置。", "Could not load S3 settings."))
				return
			}
			endpoint.Set(config.Endpoint)
			bucket.Set(config.Bucket)
			prefix.Set(config.Prefix)
			pathStyle.Set(config.PathStyle)
			if config.Region != "" {
				region.Set(config.Region)
			}
			saved.Set(config)
			slices.SortFunc(items, func(a, b types.Object) int { return aws.ToTime(b.LastModified).Compare(aws.ToTime(a.LastModified)) })
			objects.Set(items)
			loaded.Set(true)
			if listFailed {
				message.Set(a.t("无法读取云端备份列表。请检查配置或刷新。", "Could not list backups. Check the settings or refresh."))
			}
		})
	}
	if store != nil {
		load()
	}
	draft := func() localstate.S3Settings {
		return localstate.S3Settings{Endpoint: strings.TrimSpace(endpoint.Get()), Region: strings.TrimSpace(region.Get()),
			Bucket: strings.TrimSpace(bucket.Get()), Prefix: strings.TrimSpace(prefix.Get()), PathStyle: pathStyle.Get()}
	}
	canUseSaved := func() bool {
		config := draft()
		config.CredentialRef = saved.Get().CredentialRef
		return loaded.Get() && config.CredentialRef != "" && config == saved.Get() && access.Get() == "" && secret.Get() == ""
	}
	refreshObjects := func(request context.Context, remote s3Backup, result *[]types.Object) error {
		items, err := remote.list(request)
		if err == nil {
			slices.SortFunc(items, func(a, b types.Object) int { return aws.ToTime(b.LastModified).Compare(aws.ToTime(a.LastModified)) })
			*result = items
		}
		return err
	}
	testAndSave := func() {
		current, config := saved.Peek(), draft()
		credential := s3Credential{Access: strings.TrimSpace(access.Peek()), Secret: secret.Peek()}
		var result []types.Object
		work(func(request context.Context) error {
			if credential == (s3Credential{}) && current.Endpoint == config.Endpoint && current.CredentialRef != "" {
				var err error
				credential, err = loadS3Credential(current.CredentialRef)
				if err != nil {
					return err
				}
				config.CredentialRef = current.CredentialRef
			}
			remote, err := newS3Backup(config, credential.Access, credential.Secret, nil)
			if err != nil {
				return err
			}
			if err := refreshObjects(request, remote, &result); err != nil {
				return err
			}
			if config.CredentialRef == "" {
				config.CredentialRef = "s3-backup-ref-" + rand.Text()
				raw, err := json.Marshal(credential)
				if err != nil {
					return err
				}
				defer clear(raw)
				if err := mygo.Secrets.Set(config.CredentialRef, raw); err != nil {
					return err
				}
			}
			if err := store.SaveS3Settings(request, config, current.CredentialRef); err != nil {
				if config.CredentialRef != current.CredentialRef {
					_ = mygo.Secrets.Delete(config.CredentialRef)
				}
				return err
			}
			removeQueuedHostCredentials(request, store, removeHostCredential)
			return nil
		}, func(err error) {
			if err != nil {
				a.notify(a.t("连接或保存失败，请检查 HTTPS 地址、桶和凭据。", "Connection or save failed. Check the HTTPS endpoint, bucket, and credentials."), false)
				return
			}
			access.Set("")
			secret.Set("")
			saved.Set(config)
			objects.Set(result)
			a.notify(a.t("连接成功，设置已保存。", "Connected and settings saved."), true)
		})
	}
	withRemote := func(operation func(context.Context, s3Backup) error, done func(error)) {
		config := saved.Peek()
		work(func(request context.Context) error {
			credential, err := loadS3Credential(config.CredentialRef)
			if err != nil {
				return err
			}
			remote, err := newS3Backup(config, credential.Access, credential.Secret, nil)
			if err != nil {
				return err
			}
			return operation(request, remote)
		}, done)
	}
	listOrChange := func(change func(context.Context, s3Backup) error, success string) {
		var result []types.Object
		changed := false
		withRemote(func(request context.Context, remote s3Backup) error {
			if change != nil {
				if err := change(request, remote); err != nil {
					return err
				}
				changed = true
			}
			return refreshObjects(request, remote, &result)
		}, func(err error) {
			if err != nil {
				if changed {
					objects.Set(nil)
					a.notify(success+a.t("列表刷新失败，请手动刷新。", " Could not reload the list. Refresh to retry."), false)
					return
				}
				a.notify(a.t("S3 操作失败，请检查配置和对象权限。", "S3 operation failed. Check configuration and object permissions."), false)
				return
			}
			objects.Set(result)
			a.notify(success, true)
		})
	}
	get := func(key string, restore bool) {
		var data []byte
		var savedPath string
		options := mygo.SaveDialogOptions{Parent: a.window, Title: a.t("下载备份", "Download backup"), DefaultPath: filepath.Base(key)}
		withRemote(func(request context.Context, remote s3Backup) error {
			var err error
			data, err = remote.download(request, key)
			if err != nil || restore {
				return err
			}
			name, err := mygo.Dialog.Save(options)
			if err != nil || name == "" || request.Err() != nil {
				return err
			}
			savedPath = name
			return writeNewBackup(name, data)
		}, func(err error) {
			if err == nil && restore && !a.backupRestoreLocked() {
				err = preview(data, key)
			}
			if err != nil {
				a.notify(a.t("无法读取或保存备份文件。", "Could not read or save the backup file."), false)
			} else if savedPath != "" {
				a.notify(a.t("备份已下载。", "Backup downloaded."), true)
			}
		})
	}
	locked := func() bool { return busy.Get() || !canUseSaved() }
	ui.Text(a.t("S3 备份使用上方的加密密码。请先测试连接，再上传加密备份。", "S3 backups use the backup password above. Test the connection before uploading an encrypted backup.")).Style(muted, s.Background(s.Palette.Surface), s.Padding(12, 16), s.Radius(6))
	field := func(label string, value *ui.Signal[string], masked bool) {
		ui.Column().Style(s.Gap(6), s.Width(s.Fill), s.MaxWidth(480)).Children(func() {
			ui.Text(label)
			hint := map[string]string{"Endpoint": "https://s3.example.com", "Bucket": "my-backups", "Prefix": "devingpanel/"}[label]
			ui.TextInput(value).Password(masked).Placeholder(hint).Label(label).Style(a.projectFieldStyle(), s.Width(s.Fill)).Disabled(busy.Get)
		})
	}
	fields := func() {
		field("Endpoint", endpoint, false)
		field("Region", region, false)
		field("Bucket", bucket, false)
		field("Prefix", prefix, false)
		field("Access Key ID", access, true)
		field("Secret Access Key", secret, true)
	}
	window := ui.Current().Size()
	ui.DynamicOn(func() bool { return window.Get().Width >= 1024 }, func(wide bool) {
		if wide {
			ui.Box().Style(s.Columns(s.Repeat(2, s.Fr(1).Min(0))), s.Gap(12), s.MaxWidth(640)).Children(fields)
		} else {
			ui.Column().Style(s.Gap(12)).Children(fields)
		}
	})
	ui.DynamicOn(a.english.Get, func(bool) {
		ui.Checkbox(pathStyle, a.t("使用 Path-style 寻址", "Use path-style addressing")).Disabled(busy.Get)
	})
	ui.Text(func() string {
		if saved.Get().CredentialRef != "" {
			return a.t("已保存访问密钥。Endpoint 不变时，留空可继续使用。", "Access keys are saved. Leave both fields blank to reuse them for the same endpoint.")
		}
		return a.t("请输入 S3 访问密钥。", "Enter your S3 access keys.")
	}).Style(muted)
	ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
		a.actionButton(ui.Button(""), "test", func() string { return a.t("测试连接并保存", "Test connection and save") }, func() string { return a.t("正在测试连接", "Testing connection") }, busy, testAndSave).Disabled(func() bool { return busy.Get() || !loaded.Get() })
		a.actionButton(ui.PrimaryButton(""), "backup", func() string { return a.t("创建备份", "Create backup") }, func() string { return a.t("正在创建备份", "Creating backup") }, busy, func() {
			password := a.backupPassword.Peek()
			listOrChange(func(request context.Context, remote s3Backup) error {
				data, err := encryptCurrentBackup(request, store, password)
				if err != nil {
					return err
				}
				return remote.upload(request, data)
			}, a.t("加密备份已上传。", "Encrypted backup uploaded."))
		}).Disabled(func() bool { return locked() || a.backupPassword.Get() == "" })
	})
	ui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(func() {
		ui.Text(func() string { return a.t("S3 备份记录", "S3 backups") }).Style(section, s.Grow(1))
		a.toolIcon("refresh", "刷新", "Refresh").Disabled(locked).OnClick(func() { listOrChange(nil, "") })
	})
	ui.Show(delayedBusy(busy.Get), func() {
		a.loadingLine(func() string { return a.t("正在处理 S3 请求", "Working on the S3 request") })
	})
	ui.Text(message).Style(muted)
	ui.Dynamic(func() {
		if !canUseSaved() {
			return
		}
		for _, object := range objects.Get() {
			key := aws.ToString(object.Key)
			ui.Column().Style(s.Gap(8), s.Padding(8, 0), s.BorderWidth(1, 0, 0, 0), s.BorderColor(s.Palette.Border)).Children(func() {
				ui.Text(key).Style(s.MinWidth(0))
				ui.Text(fmt.Sprintf("%s · %d B", aws.ToTime(object.LastModified).Local().Format(time.DateTime), aws.ToInt64(object.Size))).Style(muted)
				ui.Row().Style(s.Gap(8), s.Wrap(true)).Children(func() {
					a.toolIcon("download", "下载", "Download").Disabled(locked).OnClick(func() { get(key, false) })
					a.toolIcon("eye", "预览恢复", "Preview restore").Disabled(func() bool { return locked() || a.backupRestoreLocked() }).OnClick(func() { get(key, true) })
					a.toolIcon("delete", "删除", "Delete").Disabled(locked).OnClick(func() { remove.Set(key) })
				})
			})
		}
	})
	ui.DialogFor(remove, func(key string, panelElement ui.Element) {
		a.renderDialog(panelElement, dialogLayout{
			title: func() string { return a.t("删除此云端备份？", "Delete this cloud backup?") }, close: func() { remove.Set("") },
			content: func() {
				dialogTarget(key)
				dialogWarning(a.t("删除后，无法再从此备份恢复配置。", "You won’t be able to restore from this backup after deletion."), "")
			},
			actions: func() {
				a.namedAction(ui.PrimaryButton(""), "delete", func() string { return a.t("确认删除", "Confirm deletion") }).Style(destructiveAction).Disabled(locked).OnClick(func() {
					remove.Set("")
					listOrChange(func(request context.Context, remote s3Backup) error { return remote.delete(request, key) }, a.t("备份已删除。", "Backup deleted."))
				})
			},
		})
	})
}
