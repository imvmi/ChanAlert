package update

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestNewer(t *testing.T) {
	for _, c := range []struct {
		latest, current string
		want            bool
	}{
		{"v0.0.5", "v0.0.4", true},
		{"v0.0.4", "v0.0.4", false},
		{"v0.0.4", "v0.0.5", false},
		{"v0.1.0", "v0.0.9", true},
		{"v1.0.0", "v0.99.99", true},
		{"v0.0.10", "v0.0.9", true},
		{"v0.0.5", "v0.0.5-0.20261214000000-abcdef123456", true},
		{"v0.0.5", "v0.0.5-0.20261214000000-abcdef123456+dirty", true},
		{"v0.0.5", "dev", true},
		{"nightly", "v0.0.1", false},
	} {
		if got := Newer(c.latest, c.current); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.latest, c.current, got, c.want)
		}
	}
}

func tarGz(t *testing.T, files map[string][]byte) []byte {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: 0o755})
	for name, b := range files {
		tw.WriteHeader(&tar.Header{Name: "./" + name, Typeflag: tar.TypeReg, Mode: 0o755, Size: int64(len(b))})
		tw.Write(b)
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func zipOf(t *testing.T, files map[string][]byte) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, b := range files {
		w, _ := zw.Create(name)
		w.Write(b)
	}
	zw.Close()
	return buf.Bytes()
}

func TestExtract(t *testing.T) {
	bin := []byte("binary")
	files := map[string][]byte{"README.md": []byte("readme"), binaryName(): bin}
	for _, asset := range []string{"x.tar.gz", "x.zip"} {
		var archive []byte
		if strings.HasSuffix(asset, ".zip") {
			archive = zipOf(t, files)
		} else {
			archive = tarGz(t, files)
		}
		got, err := extract(asset, archive)
		if err != nil || !bytes.Equal(got, bin) {
			t.Errorf("%s: got %q, %v", asset, got, err)
		}
		if _, err := extract(asset, tarGz(t, map[string][]byte{"README.md": nil})); err == nil {
			t.Errorf("%s: want error for archive without binary", asset)
		}
	}
}

// fakeRelease 起一个假的 GitHub API，发布 tag 版本，程序文件为 bin。
func fakeRelease(t *testing.T, tag string, bin []byte, corrupt bool) {
	asset := AssetName()
	var archive []byte
	if strings.HasSuffix(asset, ".zip") {
		archive = zipOf(t, map[string][]byte{binaryName(): bin})
	} else {
		archive = tarGz(t, map[string][]byte{binaryName(): bin})
	}
	sum := sha256.Sum256(archive)
	if corrupt {
		sum[0] ^= 1
	}
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	mux.HandleFunc("/repos/"+Repo+"/releases/latest", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"tag_name": tag, "html_url": "https://example/r", "assets": []map[string]any{
			{"name": asset, "size": len(archive), "browser_download_url": srv.URL + "/dl/" + asset},
			{"name": "SHA256SUMS", "size": 100, "browser_download_url": srv.URL + "/dl/SHA256SUMS"},
		}})
	})
	mux.HandleFunc("/dl/"+asset, func(w http.ResponseWriter, r *http.Request) { w.Write(archive) })
	mux.HandleFunc("/dl/SHA256SUMS", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  other.zip\n%s  %s\n", strings.Repeat("0", 64), hex.EncodeToString(sum[:]), asset)
	})
	oldAPI, oldVer, oldExe := api, Version, Executable
	api = srv.URL
	t.Cleanup(func() { api, Version, Executable = oldAPI, oldVer, oldExe })
}

func TestApply(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("用 shell 脚本冒充程序文件")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "chanalert")
	os.WriteFile(exe, []byte("#!/bin/sh\necho v0.0.4\n"), 0o755)
	newBin := []byte("#!/bin/sh\necho v0.0.5\n")

	fakeRelease(t, "v0.0.5", newBin, false)
	Version = "v0.0.4"
	Executable = func() (string, error) { return exe, nil }
	rel, err := Latest(context.Background())
	if err != nil || !rel.Newer || rel.Latest != "v0.0.5" {
		t.Fatalf("Latest = %+v, %v", rel, err)
	}
	v, err := Apply(context.Background())
	if err != nil || v != "v0.0.5" {
		t.Fatalf("Apply = %q, %v", v, err)
	}
	if b, _ := os.ReadFile(exe); !bytes.Equal(b, newBin) {
		t.Fatalf("程序文件没有被替换：%q", b)
	}
	if st, _ := os.Stat(exe); st.Mode().Perm()&0o100 == 0 {
		t.Fatalf("丢了执行权限：%v", st.Mode())
	}
	if left, _ := filepath.Glob(filepath.Join(dir, ".chanalert-update-*")); len(left) > 0 {
		t.Fatalf("临时文件没清理：%v", left)
	}
}

func TestApplyRejects(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("用 shell 脚本冒充程序文件")
	}
	orig := []byte("#!/bin/sh\necho v0.0.4\n")
	for name, c := range map[string]struct {
		bin     string
		corrupt bool
		want    string
	}{
		"checksum":      {"#!/bin/sh\necho v0.0.5\n", true, "SHA256"},
		"wrong version": {"#!/bin/sh\necho v0.0.3\n", false, "不符"},
		"not runnable":  {"#!/bin/sh\nexit 2\n", false, "无法在本机运行"},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			exe := filepath.Join(dir, "chanalert")
			os.WriteFile(exe, orig, 0o755)
			fakeRelease(t, "v0.0.5", []byte(c.bin), c.corrupt)
			Version = "v0.0.4"
			Executable = func() (string, error) { return exe, nil }
			_, err := Apply(context.Background())
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Apply err = %v, want %q", err, c.want)
			}
			if b, _ := os.ReadFile(exe); !bytes.Equal(b, orig) {
				t.Fatalf("失败时不应替换程序文件")
			}
			if left, _ := filepath.Glob(filepath.Join(dir, ".chanalert-update-*")); len(left) > 0 {
				t.Fatalf("临时文件没清理：%v", left)
			}
		})
	}
	// 已是最新版本
	fakeRelease(t, "v0.0.4", orig, false)
	Version = "v0.0.4"
	if _, err := Apply(context.Background()); err == nil || !strings.Contains(err.Error(), "已经是最新") {
		t.Fatalf("err = %v", err)
	}
}
