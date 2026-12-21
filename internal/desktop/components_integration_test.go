//go:build integration

package desktop

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// 使用临时源码和本机工具，不下载依赖，不连接用户主机。
func TestApplicationToolchains(t *testing.T) {
	for _, kind := range []string{"go", "java", "node", "static"} {
		t.Run(kind, func(t *testing.T) {
			dir := t.TempDir()
			c := sampleComponent(kind)
			write := func(name, source string) {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(source), 0600); err != nil {
					t.Fatal(err)
				}
			}
			switch kind {
			case "go":
				write("main.go", "package main\nfunc main(){println(42)}\n")
				c.Command = "go build -o dist/app main.go"
			case "java":
				write("Main.java", "public class Main {public static void main(String[] args){System.out.println(42);}}")
				c.Command = "javac Main.java && jar cfe app.jar Main Main.class"
				c.Output = "app.jar"
			case "node", "static":
				write("build.js", `const fs=require('fs');fs.mkdirSync('dist');fs.writeFileSync('dist/server.js','console.log(42)');fs.writeFileSync('dist/index.html','42')`)
				c.Command = "node build.js"
			}
			cache := newBuildCache()
			defer cache.close()
			log := func(s string) { t.Log(s) }
			bundle, err := cache.build(t.Context(), dir, c, "linux/amd64", nil, log)
			if err != nil || bundle.size < 1 {
				t.Fatal(err)
			}
			switch kind {
			case "go":
				other, err := cache.build(t.Context(), dir, c, "linux/arm64", nil, log)
				if err != nil || other.digest == bundle.digest {
					t.Fatal("different target architectures must get different ELF files", err)
				}
			case "java", "node":
				cmd := exec.Command("java", "-jar", "app.jar")
				if kind == "node" {
					cmd = exec.Command("node", "dist/server.js")
				}
				configureBackgroundCommand(cmd)
				cmd.Dir = dir
				data, err := cmd.Output()
				if err != nil || strings.TrimSpace(string(data)) != "42" {
					t.Fatal(err, string(data))
				}
			}
		})
	}
}
