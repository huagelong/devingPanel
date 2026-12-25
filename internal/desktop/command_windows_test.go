package desktop

import (
	"strings"
	"testing"
)

func TestDecodeCodePage936(t *testing.T) {
	gbk := []byte("Copy-Item : \xd5\xd2\xb2\xbb\xb5\xbd\xc2\xb7\xbe\xb6")
	got := string(decodeCodePage(936, gbk))
	want := "Copy-Item : 找不到路径"
	if got != want {
		t.Fatalf("decodeCodePage(936) = %q, want %q", got, want)
	}
}

func TestWindowsOEMCodePage(t *testing.T) {
	cp := windowsOEMCodePage()
	if cp == 0 {
		t.Fatal("windowsOEMCodePage() returned 0")
	}
	if reg := readRegistryCodePage("OEMCP"); reg != 0 && reg != 65001 && cp == 65001 {
		t.Fatalf("windowsOEMCodePage() = %d, expected real system OEMCP %d", cp, reg)
	}
}

func TestFilteredBuildTextMixedUTF8AndGBK(t *testing.T) {
	raw := []byte("✨ built\r\nCopy-Item : \xd5\xd2\xb2\xbb\xb5\xbd\xc2\xb7\xbe\xb6\r\n")
	got := filteredBuildText(raw, nil)
	if !strings.Contains(got, "✨ built") {
		t.Fatalf("expected UTF-8 line preserved, got %q", got)
	}
	if windowsOEMCodePage() == 936 && !strings.Contains(got, "Copy-Item : 找不到路径") {
		t.Fatalf("expected GBK line decoded, got %q", got)
	}
}
