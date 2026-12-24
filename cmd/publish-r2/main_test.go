package main

import (
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
)

type mockObject struct {
	data         []byte
	cacheControl string
	storageClass string
	contentType  string
	disposition  string
	meta         map[string]string
}

type mockR2 struct {
	mu      sync.Mutex
	objects map[string]mockObject
	puts    []string
}

func newMockR2() *mockR2 {
	return &mockR2{objects: map[string]mockObject{}}
}

func (m *mockR2) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		trimmed := strings.TrimPrefix(r.URL.Path, "/")
		_, key, hasKey := strings.Cut(trimmed, "/")

		switch r.Method {
		case http.MethodHead:
			m.mu.Lock()
			obj, ok := m.objects[key]
			m.mu.Unlock()
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", strconv.Itoa(len(obj.data)))
			if obj.storageClass != "" {
				w.Header().Set("x-amz-storage-class", obj.storageClass)
			}
			for k, v := range obj.meta {
				w.Header().Set("x-amz-meta-"+k, v)
			}
			w.WriteHeader(http.StatusOK)

		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			meta := map[string]string{}
			for k, vs := range r.Header {
				lower := strings.ToLower(k)
				if name, ok := strings.CutPrefix(lower, "x-amz-meta-"); ok && len(vs) > 0 {
					meta[name] = vs[0]
				}
			}
			m.mu.Lock()
			m.objects[key] = mockObject{
				data:         body,
				cacheControl: r.Header.Get("Cache-Control"),
				storageClass: r.Header.Get("x-amz-storage-class"),
				contentType:  r.Header.Get("Content-Type"),
				disposition:  r.Header.Get("Content-Disposition"),
				meta:         meta,
			}
			m.puts = append(m.puts, key)
			m.mu.Unlock()
			w.WriteHeader(http.StatusOK)

		case http.MethodGet:
			if !hasKey || key == "" {
				m.listObjects(w, r)
				return
			}
			w.WriteHeader(http.StatusNotFound)

		case http.MethodPost:
			if r.URL.Query().Has("delete") {
				m.deleteObjects(w, r)
				return
			}
			w.WriteHeader(http.StatusBadRequest)

		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	})
}

func (m *mockR2) listObjects(w http.ResponseWriter, r *http.Request) {
	prefix := r.URL.Query().Get("prefix")
	delimiter := r.URL.Query().Get("delimiter")
	type xmlPrefix struct {
		Prefix string `xml:"Prefix"`
	}
	type xmlObject struct {
		Key  string `xml:"Key"`
		Size int    `xml:"Size"`
	}
	type listResp struct {
		XMLName        xml.Name    `xml:"ListBucketResult"`
		IsTruncated    bool        `xml:"IsTruncated"`
		Contents       []xmlObject `xml:"Contents"`
		CommonPrefixes []xmlPrefix `xml:"CommonPrefixes"`
	}
	resp := listResp{}
	seenPrefixes := map[string]bool{}
	m.mu.Lock()
	keys := make([]string, 0, len(m.objects))
	for k := range m.objects {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		if delimiter != "" {
			rest := strings.TrimPrefix(k, prefix)
			if i := strings.Index(rest, delimiter); i >= 0 {
				p := prefix + rest[:i+len(delimiter)]
				if !seenPrefixes[p] {
					seenPrefixes[p] = true
					resp.CommonPrefixes = append(resp.CommonPrefixes, xmlPrefix{Prefix: p})
				}
				continue
			}
		}
		resp.Contents = append(resp.Contents, xmlObject{Key: k, Size: len(m.objects[k].data)})
	}
	m.mu.Unlock()
	w.Header().Set("Content-Type", "application/xml")
	_ = xml.NewEncoder(w).Encode(resp)
}

func (m *mockR2) deleteObjects(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Objects []struct {
			Key string `xml:"Key"`
		} `xml:"Object"`
	}
	_ = xml.NewDecoder(r.Body).Decode(&req)
	m.mu.Lock()
	for _, obj := range req.Objects {
		delete(m.objects, obj.Key)
	}
	m.mu.Unlock()
	w.Header().Set("Content-Type", "application/xml")
	_, _ = w.Write([]byte(`<DeleteResult></DeleteResult>`))
}

func writeFixtureDist(t *testing.T, dir, version, extraAsset string) {
	t.Helper()
	for _, m := range requiredManifests {
		content := fmt.Sprintf(`{"version":"%s","url":"https://github.com/huagelong/devingPanel/releases/download/v%s/app.tar.gz","signature":"sig"}`, version, version)
		if err := os.WriteFile(filepath.Join(dir, m), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, "devingpanel-setup-"+version+"-amd64.exe"), []byte(extraAsset), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "SHA256SUMS.txt"), []byte("checksums\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestPublishOrderHeadersIdempotencyAndPruning(t *testing.T) {
	store := newMockR2()
	// Pre-populate older releases to test pruning beyond KeepCount=2.
	for _, old := range []string{"v0.1.0", "v0.1.1", "v0.1.2"} {
		store.objects["releases/"+old+"/app.exe"] = mockObject{data: []byte("old"), storageClass: "STANDARD"}
	}
	server := httptest.NewServer(store.handler())
	defer server.Close()

	dir := t.TempDir()
	writeFixtureDist(t, dir, "0.2.0", "installer-v0.2.0")

	cfg := config{
		Dir:            dir,
		Endpoint:       server.URL,
		Bucket:         "devingpanel-releases",
		AccessKeyID:    "test-key",
		SecretKey:      "test-secret",
		Version:        "0.2.0",
		KeepCount:      2,
		DownloadOrigin: "https://devingpanel-downloads.devinghub.com",
	}

	if err := publish(context.Background(), cfg, server.Client()); err != nil {
		t.Fatal(err)
	}

	// Verify upload order: all releases/ assets uploaded strictly before latest/ manifests.
	seenManifest := false
	for _, key := range store.puts {
		if strings.HasPrefix(key, "latest/") {
			seenManifest = true
		} else if seenManifest {
			t.Fatalf("immutable asset %s uploaded after manifest", key)
		}
	}

	asset := store.objects["releases/v0.2.0/devingpanel-setup-0.2.0-amd64.exe"]
	if asset.storageClass != "STANDARD" || asset.cacheControl != "public, max-age=31536000, immutable" || asset.meta["sha256"] == "" {
		t.Fatalf("unexpected asset headers: %+v", asset)
	}
	manifest := store.objects["latest/update-windows-amd64.json"]
	if manifest.storageClass != "STANDARD" || manifest.cacheControl != "no-cache" || manifest.meta["version"] != "0.2.0" {
		t.Fatalf("unexpected manifest headers: %+v", manifest)
	}

	// Verify pruning kept v0.2.0 and v0.1.2, removed v0.1.0 and v0.1.1, and kept latest/.
	for _, gone := range []string{"releases/v0.1.0/app.exe", "releases/v0.1.1/app.exe"} {
		if _, exists := store.objects[gone]; exists {
			t.Fatalf("expected %s to be pruned", gone)
		}
	}
	if _, exists := store.objects["releases/v0.1.2/app.exe"]; !exists {
		t.Fatal("expected releases/v0.1.2/app.exe to be retained")
	}

	// Idempotent rerun with identical files succeeds without re-uploading immutable asset.
	prevPuts := slices.Clone(store.puts)
	store.puts = nil
	if err := publish(context.Background(), cfg, server.Client()); err != nil {
		t.Fatalf("idempotent rerun failed: %v", err)
	}
	for _, key := range store.puts {
		if strings.HasPrefix(key, "releases/") {
			t.Fatalf("expected immutable asset to be skipped on identical rerun, re-uploaded %s (prev %v)", key, prevPuts)
		}
	}

	// Mutating an immutable asset with different content must be rejected.
	if err := os.WriteFile(filepath.Join(dir, "devingpanel-setup-0.2.0-amd64.exe"), []byte("tampered"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := publish(context.Background(), cfg, server.Client()); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("expected overwrite protection error, got %v", err)
	}
}
