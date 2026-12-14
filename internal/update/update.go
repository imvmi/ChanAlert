// Package update 从 GitHub Release 下载与当前系统、架构匹配的新版本，替换正在运行的程序文件。
//
// 发布包由 CI 生成（.github/scripts/package-release.sh）：chanalert-<os>-<arch>.tar.gz（Windows 为 .zip），
// 里面是 chanalert（chanalert.exe）和 README.md，另有 SHA256SUMS。下载后先校验哈希，再让新程序
// 跑一次 -version 确认能在本机执行，最后在同一目录里原子替换。重启见 Restart。
package update

import (
	"archive/tar"
	"archive/zip"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Repo 是发布新版本的 GitHub 仓库。
const Repo = "imvmi/ChanAlert"

// Version 在发布构建时由 -ldflags "-X github.com/imvmi/ChanAlert/internal/update.Version=v1.2.3" 写入。
var Version = ""

const maxArchive = 200 << 20 // 发布包大小上限

var api = "https://api.github.com" // 测试时替换

// Current 返回当前程序的版本：发布构建写入的标签；没有时取 Go 记录的模块版本；本地编译为 "dev"。
func Current() string {
	if Version != "" {
		return Version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
		return bi.Main.Version
	}
	return "dev"
}

// AssetName 是当前系统、架构对应的发布包文件名。
func AssetName() string {
	ext := ".tar.gz"
	if runtime.GOOS == "windows" {
		ext = ".zip"
	}
	return "chanalert-" + runtime.GOOS + "-" + runtime.GOARCH + ext
}

func binaryName() string {
	if runtime.GOOS == "windows" {
		return "chanalert.exe"
	}
	return "chanalert"
}

// Release 是最新发布版本的信息。
type Release struct {
	Current   string    `json:"current"`
	Latest    string    `json:"latest"`
	Newer     bool      `json:"newer"` // 最新版本比当前版本新（当前为本地编译时也为 true）
	Published time.Time `json:"published"`
	Notes     string    `json:"notes"`
	URL       string    `json:"url"`
	Asset     string    `json:"asset"`
	Size      int64     `json:"size"`
	assetURL  string
	sumsURL   string
}

type ghRelease struct {
	TagName     string    `json:"tag_name"`
	Body        string    `json:"body"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
	Assets      []struct {
		Name string `json:"name"`
		Size int64  `json:"size"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

var client = &http.Client{} // 走 HTTPS_PROXY 等环境变量；超时由 ctx 控制

func get(ctx context.Context, url string, accept string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", "ChanAlert/"+Current())
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连不上 GitHub：%w", err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
			return nil, fmt.Errorf("GitHub 拒绝了请求（%s），可能是访问次数超限，过一小时再试", resp.Status)
		}
		return nil, fmt.Errorf("GitHub 返回 %s", resp.Status)
	}
	return resp, nil
}

// Latest 查询最新发布版本。
func Latest(ctx context.Context) (*Release, error) {
	resp, err := get(ctx, api+"/repos/"+Repo+"/releases/latest", "application/vnd.github+json")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var g ghRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&g); err != nil {
		return nil, fmt.Errorf("读取发布信息失败：%w", err)
	}
	r := &Release{Current: Current(), Latest: g.TagName, Published: g.PublishedAt, Notes: g.Body, URL: g.HTMLURL, Asset: AssetName()}
	for _, a := range g.Assets {
		switch a.Name {
		case r.Asset:
			r.assetURL, r.Size = a.URL, a.Size
		case "SHA256SUMS":
			r.sumsURL = a.URL
		}
	}
	r.Newer = Newer(r.Latest, r.Current)
	return r, nil
}

// Newer 报告 latest 是否比 current 新。current 不是 vX.Y.Z 形式（本地编译）时总是 true。
func Newer(latest, current string) bool {
	l, lok := parse(latest)
	c, cok := parse(current)
	if !lok {
		return false
	}
	if !cok {
		return true
	}
	for i := range 3 {
		if l.n[i] != c.n[i] {
			return l.n[i] > c.n[i]
		}
	}
	// 核心版本相同：正式版比预发布版（含 Go 的伪版本 v1.2.3-0.2026…）新
	return l.pre == "" && c.pre != ""
}

type semver struct {
	n   [3]int
	pre string
}

func parse(v string) (semver, bool) {
	var s semver
	v, ok := strings.CutPrefix(v, "v")
	if !ok {
		return s, false
	}
	v, _, _ = strings.Cut(v, "+")
	v, s.pre, _ = strings.Cut(v, "-")
	parts := strings.Split(v, ".")
	if len(parts) != 3 {
		return s, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return s, false
		}
		s.n[i] = n
	}
	return s, true
}

var busy sync.Mutex

// ErrBusy 表示已有一个更新在进行。
var ErrBusy = errors.New("正在更新，请稍候")

// Apply 下载最新版本并替换当前程序文件，返回安装的版本。不重启；替换成功后调用 Restart。
func Apply(ctx context.Context) (string, error) {
	if !busy.TryLock() {
		return "", ErrBusy
	}
	defer busy.Unlock()
	r, err := Latest(ctx)
	if err != nil {
		return "", err
	}
	if !r.Newer {
		return "", fmt.Errorf("已经是最新版本 %s", r.Current)
	}
	if r.assetURL == "" {
		return "", fmt.Errorf("%s 没有 %s 的发布包", r.Latest, r.Asset)
	}
	if r.sumsURL == "" {
		return "", fmt.Errorf("%s 没有 SHA256SUMS，无法校验，已放弃", r.Latest)
	}
	exe, err := Executable()
	if err != nil {
		return "", err
	}
	want, err := checksum(ctx, r.sumsURL, r.Asset)
	if err != nil {
		return "", err
	}
	archive, err := download(ctx, r.assetURL)
	if err != nil {
		return "", err
	}
	if sum := sha256.Sum256(archive); hex.EncodeToString(sum[:]) != want {
		return "", fmt.Errorf("%s 的 SHA256 与 SHA256SUMS 不符，可能下载不完整，已放弃", r.Asset)
	}
	bin, err := extract(r.Asset, archive)
	if err != nil {
		return "", err
	}
	if err := install(ctx, exe, bin, r.Latest); err != nil {
		return "", err
	}
	return r.Latest, nil
}

// Executable 返回当前程序文件的真实路径（解开符号链接，替换的是链接指向的文件）。
// 取启动后第一次调用时的结果：Linux 上替换文件后 /proc/self/exe 会指向已删除的旧文件。
var Executable = sync.OnceValues(func() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("找不到当前程序文件：%w", err)
	}
	if p, err := filepath.EvalSymlinks(exe); err == nil {
		exe = p
	}
	return exe, nil
})

func checksum(ctx context.Context, url, name string) (string, error) {
	resp, err := get(ctx, url, "application/octet-stream")
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	sc := bufio.NewScanner(io.LimitReader(resp.Body, 1<<16))
	for sc.Scan() {
		// sha256sum 格式："<hex>  <文件名>"，二进制模式文件名前有 *
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && len(f[0]) == 64 {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("SHA256SUMS 里没有 %s", name)
}

func download(ctx context.Context, url string) ([]byte, error) {
	resp, err := get(ctx, url, "application/octet-stream")
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, maxArchive+1))
	if err != nil {
		return nil, fmt.Errorf("下载中断：%w", err)
	}
	if len(b) > maxArchive {
		return nil, fmt.Errorf("发布包超过 %d MB，已放弃", maxArchive>>20)
	}
	return b, nil
}

// extract 从发布包里取出程序文件。
func extract(asset string, archive []byte) ([]byte, error) {
	want := binaryName()
	if strings.HasSuffix(asset, ".zip") {
		zr, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
		if err != nil {
			return nil, fmt.Errorf("解压失败：%w", err)
		}
		for _, f := range zr.File {
			if path.Base(f.Name) == want && !f.FileInfo().IsDir() {
				rc, err := f.Open()
				if err != nil {
					return nil, fmt.Errorf("解压失败：%w", err)
				}
				defer rc.Close()
				return readBin(rc)
			}
		}
		return nil, fmt.Errorf("发布包里没有 %s", want)
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, fmt.Errorf("解压失败：%w", err)
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("发布包里没有 %s", want)
		}
		if err != nil {
			return nil, fmt.Errorf("解压失败：%w", err)
		}
		if h.Typeflag == tar.TypeReg && path.Base(h.Name) == want {
			return readBin(tr)
		}
	}
}

func readBin(r io.Reader) ([]byte, error) {
	b, err := io.ReadAll(io.LimitReader(r, maxArchive+1))
	if err != nil {
		return nil, fmt.Errorf("解压失败：%w", err)
	}
	if len(b) > maxArchive || len(b) == 0 {
		return nil, fmt.Errorf("发布包里的程序文件大小异常")
	}
	return b, nil
}

// install 把新程序写到旧程序旁边，确认能运行后替换旧程序。
func install(ctx context.Context, exe string, bin []byte, version string) error {
	dir := filepath.Dir(exe)
	mode := os.FileMode(0o755)
	if st, err := os.Stat(exe); err == nil {
		mode = st.Mode().Perm() | 0o100
	}
	tmp, err := os.CreateTemp(dir, ".chanalert-update-*"+filepath.Ext(exe))
	if err != nil {
		return fmt.Errorf("程序所在目录 %s 不可写，无法自动更新：%w", dir, err)
	}
	name := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			os.Remove(name)
		}
	}()
	if _, err := tmp.Write(bin); err != nil {
		tmp.Close()
		return fmt.Errorf("写入新程序失败：%w", err)
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return fmt.Errorf("写入新程序失败：%w", err)
	}
	tmp.Close()
	if err := os.Chmod(name, mode); err != nil {
		return fmt.Errorf("设置执行权限失败：%w", err)
	}
	// 先让新程序自报版本，确认它能在本机运行，免得替换后起不来
	vctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	// 用 -version 而不是 version：不认识它的旧版本会因为未知参数立即退出，而不是启动网页服务
	cmd := exec.CommandContext(vctx, name, "-version")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("新程序无法在本机运行，已放弃更新：%w", err)
	}
	if got := strings.TrimSpace(string(out)); got != version {
		return fmt.Errorf("新程序自报版本 %q，与发布版本 %s 不符，已放弃更新", got, version)
	}
	if err := replace(exe, name); err != nil {
		return err
	}
	ok = true
	return nil
}

// replace 用 name 替换 exe。Unix 上直接重命名（正在运行的进程不受影响）；
// Windows 不能覆盖正在运行的 exe，但可以改名，所以先把旧文件改成 .old。
func replace(exe, name string) error {
	if runtime.GOOS == "windows" {
		old := exe + ".old"
		os.Remove(old)
		if err := os.Rename(exe, old); err != nil {
			return fmt.Errorf("替换程序文件失败：%w", err)
		}
		if err := os.Rename(name, exe); err != nil {
			os.Rename(old, exe)
			return fmt.Errorf("替换程序文件失败：%w", err)
		}
		return nil
	}
	if err := os.Rename(name, exe); err != nil {
		return fmt.Errorf("替换程序文件失败：%w", err)
	}
	return nil
}

// Cleanup 删除 Windows 上次更新留下的旧程序文件。启动时调用。
func Cleanup() {
	if runtime.GOOS != "windows" {
		return
	}
	if exe, err := Executable(); err == nil {
		os.Remove(exe + ".old")
	}
}
