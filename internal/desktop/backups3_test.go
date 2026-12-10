package desktop

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/egoist/mygo/ui"
	"github.com/huagelong/devingPanel/internal/localstate"
)

func TestS3BackupSettingsLayout(t *testing.T) {
	for _, width := range []int{1440, 390} {
		t.Run(strconv.Itoa(width), func(t *testing.T) {
			a := New(t.Context())
			a.page.Set(settings)
			a.settingsSection.Set(settingsBackup)
			a.compact.Set(width < 768)
			a.dataStatus.Set("ready")
			a.docker.Set(dockerStatus{version: "test"})
			tester := ui.NewTester(a.View, float32(width), 850)
			defer tester.Close()
			if err := tester.Click("S3 备份"); err != nil {
				t.Fatal(err)
			}
			for _, label := range []string{"Endpoint", "Region", "Bucket", "Prefix", "Access Key ID", "Secret Access Key", "测试连接并保存"} {
				rect, found := tester.Find(label)
				if !found || rect.X < 0 || rect.X+rect.W > float32(width) {
					t.Fatalf("field %q outside window: %v", label, rect)
				}
			}
			captureDesktopLayout(t, tester, "s3-"+strconv.Itoa(width)+".png")
		})
	}
}

func TestS3BackupLifecycle(t *testing.T) {
	var mu sync.Mutex
	var key string
	var payload []byte
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if !strings.HasPrefix(r.Header.Get("Authorization"), "AWS4-HMAC-SHA256 ") || !strings.HasPrefix(r.URL.Path, "/backups") {
			http.Error(w, "invalid signed request", http.StatusForbidden)
			return
		}
		switch r.Method {
		case http.MethodPut:
			if r.Header.Get("If-None-Match") != "*" {
				http.Error(w, "overwrite guard missing", http.StatusBadRequest)
				return
			}
			key = strings.TrimPrefix(r.URL.Path, "/backups/")
			payload, _ = io.ReadAll(r.Body)
		case http.MethodGet:
			if r.URL.Query().Get("list-type") == "2" {
				if r.URL.Query().Get("prefix") != "team/devingpanel-" {
					http.Error(w, "wrong object scope", http.StatusBadRequest)
					return
				}
				_, _ = io.WriteString(w, "<ListBucketResult><IsTruncated>false</IsTruncated><Contents><Key>unrelated.json</Key></Contents>")
				if key != "" {
					_, _ = io.WriteString(w, "<Contents><Key>")
					_ = xml.EscapeText(w, []byte(key))
					_, _ = fmt.Fprintf(w, "</Key><Size>%d</Size></Contents>", len(payload))
				}
				_, _ = io.WriteString(w, "</ListBucketResult>")
				return
			}
			if r.URL.Path != "/backups/"+key || key == "" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(payload)
		case http.MethodDelete:
			if r.URL.Path != "/backups/"+key || key == "" {
				http.NotFound(w, r)
				return
			}
			key = ""
			payload = nil
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer server.Close()
	config := localstate.S3Settings{Endpoint: server.URL, Region: "us-east-1", Bucket: "backups", Prefix: "team", PathStyle: true}
	remote, err := newS3Backup(config, strings.Repeat("A", 20), strings.Repeat("b", 40), server.Client())
	if err != nil {
		t.Fatal(err)
	}
	backup := localstate.BackupConfig{Version: 1, Hosts: []localstate.BackupHost{}, Projects: []localstate.BackupProject{},
		Groups: []string{}, CollectionSeconds: 60, Keep: 3, Theme: "system"}
	passphrase := strings.Repeat("b", 10)
	data, err := localstate.EncryptBackup(backup, passphrase)
	if err != nil {
		t.Fatal(err)
	}
	ctx := t.Context()
	if err := remote.upload(ctx, data); err != nil {
		t.Fatal(err)
	}
	objects, err := remote.list(ctx)
	if err != nil || len(objects) != 1 {
		t.Fatalf("list returned %d objects: %v", len(objects), err)
	}
	objectKey := aws.ToString(objects[0].Key)
	download, err := remote.download(ctx, objectKey)
	if err != nil || !bytes.Equal(download, data) {
		t.Fatalf("download changed ciphertext: %v", err)
	}
	envelope, err := localstate.ParseBackup(download)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := envelope.Decrypt(passphrase); err != nil {
		t.Fatal(err)
	}
	if err := remote.delete(ctx, "unrelated.json"); err == nil {
		t.Fatal("unmanaged delete was accepted")
	}
	if err := remote.delete(ctx, objectKey); err != nil {
		t.Fatal(err)
	}
	if objects, err := remote.list(ctx); err != nil || len(objects) != 0 {
		t.Fatalf("deleted object remained visible: %v", err)
	}
	config.Endpoint = "http://example.test"
	if _, err := newS3Backup(config, strings.Repeat("A", 20), strings.Repeat("b", 40), nil); err == nil {
		t.Fatal("plain HTTP accepted")
	}
}
