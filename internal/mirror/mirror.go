// Package mirror implements a pure Go concurrent incremental mirror engine for
// RPM (repomd.xml/primary.xml.gz) and DEB (Packages.gz/Packages) repositories.
// It runs on any OS without dnf/apt/docker and supports `newest` and `all` sync modes.
package mirror

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fanhuadesenlinnn/RepoForge/internal/backend"
	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/debpkg"
)

// RemotePackage describes a package entry discovered from an upstream repository index.
type RemotePackage struct {
	Name     string
	Version  string
	Arch     string
	URL      string
	Filename string
	Size     int64
	SHA256   string
}

// Options configures a mirror run.
type Options struct {
	Backend     string // "rpm" or "deb"
	Arch        string
	Mode        config.SyncMode // SyncNewest or SyncAll
	Upstreams   []string
	TargetDir   string
	Exclude     []string
	Concurrency int
	ProgressOut io.Writer
	HTTPClient  *http.Client
}

// Result summarizes a completed mirror sync.
type Result struct {
	Total      int
	Downloaded int
	Skipped    int
}

// Sync fetches package metadata from Upstreams, selects packages according to
// Mode (`newest` or `all`) and Exclude patterns, and downloads missing files
// concurrently with atomic `.part` writes and checksum/size verification.
func Sync(ctx context.Context, opts Options) (Result, error) {
	if opts.Concurrency <= 0 {
		opts.Concurrency = 10
	}
	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Minute}
	}
	if opts.ProgressOut == nil {
		opts.ProgressOut = io.Discard
	}
	if len(opts.Upstreams) == 0 {
		return Result{}, fmt.Errorf("未配置 upstream_repos，无法执行纯 Go 镜像同步")
	}

	var all []RemotePackage
	for _, up := range opts.Upstreams {
		up = strings.TrimSpace(up)
		if up == "" {
			continue
		}
		var pkgs []RemotePackage
		var err error
		if opts.Backend == "rpm" {
			pkgs, err = fetchRPMIndex(ctx, client, up)
		} else {
			pkgs, err = fetchDEBIndex(ctx, client, up, opts.Arch)
		}
		if err != nil {
			return Result{}, err
		}
		all = append(all, pkgs...)
	}

	selected := filterAndSelect(all, opts.Backend, opts.Arch, opts.Mode, opts.Exclude)
	if len(selected) == 0 {
		return Result{}, fmt.Errorf("上游源中未找到匹配的软件包（backend=%s arch=%s）", opts.Backend, opts.Arch)
	}

	fmt.Fprintf(opts.ProgressOut, "索引解析完成：匹配 %d 个软件包，开始并发同步（并发=%d）...\n", len(selected), opts.Concurrency)

	var downloaded atomic.Int64
	var skipped atomic.Int64
	jobs := make(chan RemotePackage, len(selected))
	errCh := make(chan error, 1)
	var wg sync.WaitGroup

	workerCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	for i := 0; i < opts.Concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for pkg := range jobs {
				if workerCtx.Err() != nil {
					return
				}
				dst := filepath.Join(opts.TargetDir, pkg.Filename)
				if isAlreadyDownloaded(dst, pkg.Size, pkg.SHA256) {
					skipped.Add(1)
					continue
				}
				if err := downloadWithRetry(workerCtx, client, pkg.URL, dst, pkg.SHA256, 3); err != nil {
					select {
					case errCh <- fmt.Errorf("下载 %s 失败: %w", pkg.Filename, err):
					default:
					}
					cancel()
					return
				}
				n := downloaded.Add(1)
				if n%20 == 0 || int(n)+int(skipped.Load()) == len(selected) {
					fmt.Fprintf(opts.ProgressOut, "  进度: 已下载 %d / 跳过 %d / 总计 %d\n", n, skipped.Load(), len(selected))
				}
			}
		}()
	}

	for _, pkg := range selected {
		jobs <- pkg
	}
	close(jobs)
	wg.Wait()

	select {
	case err := <-errCh:
		return Result{}, err
	default:
	}

	return Result{
		Total:      len(selected),
		Downloaded: int(downloaded.Load()),
		Skipped:    int(skipped.Load()),
	}, nil
}

func filterAndSelect(pkgs []RemotePackage, backendName, targetArch string, mode config.SyncMode, excludes []string) []RemotePackage {
	var filtered []RemotePackage
	for _, p := range pkgs {
		if !archMatches(p.Arch, targetArch, backendName) {
			continue
		}
		if backend.MatchExclude(p.Name, p.Filename, excludes) {
			continue
		}
		filtered = append(filtered, p)
	}

	if mode != config.SyncNewest {
		// Deduplicate exact same filename across multiple upstreams.
		seen := make(map[string]struct{}, len(filtered))
		var dedup []RemotePackage
		for _, p := range filtered {
			if _, ok := seen[p.Filename]; ok {
				continue
			}
			seen[p.Filename] = struct{}{}
			dedup = append(dedup, p)
		}
		return dedup
	}

	type key struct {
		name string
		arch string
	}
	best := make(map[key]RemotePackage)
	order := make([]key, 0, len(filtered))
	for _, p := range filtered {
		k := key{name: p.Name, arch: p.Arch}
		cur, exists := best[k]
		if !exists {
			best[k] = p
			order = append(order, k)
			continue
		}
		if backend.CompareVersions(p.Version, cur.Version) > 0 {
			best[k] = p
		}
	}
	out := make([]RemotePackage, 0, len(order))
	for _, k := range order {
		out = append(out, best[k])
	}
	return out
}

func archMatches(pkgArch, targetArch, backendName string) bool {
	if targetArch == "" || pkgArch == "" {
		return true
	}
	pa := strings.ToLower(pkgArch)
	if pa == "noarch" || pa == "all" {
		return true
	}
	return config.NormalizeArchForBackend(pa, backendName) == config.NormalizeArchForBackend(targetArch, backendName)
}

func isAlreadyDownloaded(dst string, expectedSize int64, expectedSHA256 string) bool {
	info, err := os.Stat(dst)
	if err != nil || info.IsDir() {
		return false
	}
	if expectedSize > 0 && info.Size() != expectedSize {
		return false
	}
	if expectedSHA256 != "" {
		f, err := os.Open(dst)
		if err != nil {
			return false
		}
		defer f.Close()
		h := sha256.New()
		if _, err := io.Copy(h, f); err != nil {
			return false
		}
		return strings.EqualFold(hex.EncodeToString(h.Sum(nil)), expectedSHA256)
	}
	return info.Size() > 0
}

func downloadWithRetry(ctx context.Context, client *http.Client, rawURL, dst, expectedSHA256 string, attempts int) error {
	var lastErr error
	for i := 0; i < attempts; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(i) * time.Second):
			}
		}
		if err := downloadOnce(ctx, client, rawURL, dst, expectedSHA256); err != nil {
			lastErr = err
			continue
		}
		return nil
	}
	return lastErr
}

func downloadOnce(ctx context.Context, client *http.Client, rawURL, dst, expectedSHA256 string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("HTTP %d (%s)", resp.StatusCode, rawURL)
	}

	tmp := dst + ".part"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), resp.Body); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if expectedSHA256 != "" {
		got := hex.EncodeToString(h.Sum(nil))
		if !strings.EqualFold(got, expectedSHA256) {
			_ = os.Remove(tmp)
			return fmt.Errorf("SHA256 校验失败: 期望 %s, 实际 %s", expectedSHA256, got)
		}
	}
	return os.Rename(tmp, dst)
}

// --- RPM repomd.xml + primary.xml.gz ---

type repomdXML struct {
	Data []struct {
		Type     string `xml:"type,attr"`
		Location struct {
			Href string `xml:"href,attr"`
		} `xml:"location"`
	} `xml:"data"`
}

type primaryMetadata struct {
	Packages []struct {
		Type    string `xml:"type,attr"`
		Name    string `xml:"name"`
		Arch    string `xml:"arch"`
		Version struct {
			Epoch string `xml:"epoch,attr"`
			Ver   string `xml:"ver,attr"`
			Rel   string `xml:"rel,attr"`
		} `xml:"version"`
		Checksum struct {
			Type  string `xml:"type,attr"`
			Value string `xml:",chardata"`
		} `xml:"checksum"`
		Size struct {
			Package int64 `xml:"package,attr"`
		} `xml:"size"`
		Location struct {
			Href string `xml:"href,attr"`
		} `xml:"location"`
	} `xml:"package"`
}

func fetchRPMIndex(ctx context.Context, client *http.Client, baseURL string) ([]RemotePackage, error) {
	base := strings.TrimRight(baseURL, "/")
	repomdURL := base + "/repodata/repomd.xml"
	body, err := httpGetBytes(ctx, client, repomdURL)
	if err != nil {
		return nil, fmt.Errorf("获取 RPM repomd.xml 失败 (%s): %w", repomdURL, err)
	}
	var md repomdXML
	if err := xml.Unmarshal(body, &md); err != nil {
		return nil, fmt.Errorf("解析 repomd.xml 失败: %w", err)
	}
	primaryHref := ""
	for _, d := range md.Data {
		if d.Type == "primary" {
			primaryHref = d.Location.Href
			break
		}
	}
	if primaryHref == "" {
		return nil, fmt.Errorf("repomd.xml 中未找到 primary 元数据 (%s)", repomdURL)
	}

	primaryURL := base + "/" + strings.TrimLeft(primaryHref, "/")
	rawPrimary, err := httpGetBytes(ctx, client, primaryURL)
	if err != nil {
		return nil, fmt.Errorf("获取 RPM primary 元数据失败 (%s): %w", primaryURL, err)
	}

	var xmlReader io.Reader = strings.NewReader(string(rawPrimary))
	if strings.HasSuffix(strings.ToLower(primaryHref), ".gz") {
		gz, err := gzip.NewReader(strings.NewReader(string(rawPrimary)))
		if err != nil {
			return nil, fmt.Errorf("解压 primary.xml.gz 失败: %w", err)
		}
		defer gz.Close()
		xmlReader = gz
	}

	var primary primaryMetadata
	if err := xml.NewDecoder(xmlReader).Decode(&primary); err != nil {
		return nil, fmt.Errorf("解析 primary.xml 失败: %w", err)
	}

	out := make([]RemotePackage, 0, len(primary.Packages))
	for _, p := range primary.Packages {
		if p.Type != "" && p.Type != "rpm" {
			continue
		}
		ver := p.Version.Ver
		if p.Version.Rel != "" {
			ver += "-" + p.Version.Rel
		}
		if p.Version.Epoch != "" && p.Version.Epoch != "0" {
			ver = p.Version.Epoch + ":" + ver
		}
		href := strings.TrimLeft(p.Location.Href, "/")
		sha := ""
		if strings.EqualFold(p.Checksum.Type, "sha256") {
			sha = strings.TrimSpace(p.Checksum.Value)
		}
		out = append(out, RemotePackage{
			Name:     p.Name,
			Version:  ver,
			Arch:     p.Arch,
			URL:      base + "/" + href,
			Filename: filepath.Base(href),
			Size:     p.Size.Package,
			SHA256:   sha,
		})
	}
	return out, nil
}

// --- DEB Packages.gz / Packages ---

// ParseAPTSourceLine parses a Debian source line like:
//
//	deb [trusted=yes] https://mirrors.tuna.tsinghua.edu.cn/debian bookworm main contrib
//
// or a flat repo URL like:
//
//	https://example.com/repo/
func fetchDEBIndex(ctx context.Context, client *http.Client, sourceLine, arch string) ([]RemotePackage, error) {
	baseURL, suite, components := parseDEBSource(sourceLine)
	if baseURL == "" {
		return nil, fmt.Errorf("无效的 DEB 上游源配置: %q", sourceLine)
	}
	base := strings.TrimRight(baseURL, "/")

	var indexURLs []string
	if suite == "" || suite == "./" || len(components) == 0 {
		indexURLs = append(indexURLs, base+"/Packages.gz", base+"/Packages")
	} else {
		if arch == "" {
			arch = "amd64"
		}
		for _, comp := range components {
			prefix := fmt.Sprintf("%s/dists/%s/%s/binary-%s", base, suite, comp, arch)
			indexURLs = append(indexURLs, prefix+"/Packages.gz")
		}
	}

	var out []RemotePackage
	if suite == "" || suite == "./" || len(components) == 0 {
		stanzas, err := fetchDEBPackagesWithFallback(ctx, client, base+"/Packages.gz", base+"/Packages")
		if err != nil {
			return nil, err
		}
		out = append(out, stanzasToRemote(base, stanzas)...)
		return out, nil
	}

	for _, comp := range components {
		prefix := fmt.Sprintf("%s/dists/%s/%s/binary-%s", base, suite, comp, arch)
		stanzas, err := fetchDEBPackagesWithFallback(ctx, client, prefix+"/Packages.gz", prefix+"/Packages")
		if err != nil {
			return nil, err
		}
		out = append(out, stanzasToRemote(base, stanzas)...)
	}
	return out, nil
}

func fetchDEBPackagesWithFallback(ctx context.Context, client *http.Client, gzURL, plainURL string) ([]debpkg.Stanza, error) {
	if raw, err := httpGetBytes(ctx, client, gzURL); err == nil {
		gz, err := gzip.NewReader(strings.NewReader(string(raw)))
		if err != nil {
			return nil, err
		}
		defer gz.Close()
		return debpkg.ParsePackagesIndex(gz)
	}
	raw, err := httpGetBytes(ctx, client, plainURL)
	if err != nil {
		return nil, fmt.Errorf("获取 DEB Packages 索引失败 (%s): %w", plainURL, err)
	}
	return debpkg.ParsePackagesIndex(strings.NewReader(string(raw)))
}

func stanzasToRemote(base string, stanzas []debpkg.Stanza) []RemotePackage {
	out := make([]RemotePackage, 0, len(stanzas))
	for _, s := range stanzas {
		href := strings.TrimPrefix(s.Filename, "./")
		href = strings.TrimLeft(href, "/")
		if href == "" {
			continue
		}
		out = append(out, RemotePackage{
			Name:     s.Package,
			Version:  s.Version,
			Arch:     s.Architecture,
			URL:      base + "/" + href,
			Filename: filepath.Base(href),
			Size:     s.Size,
			SHA256:   s.SHA256,
		})
	}
	return out
}

func parseDEBSource(line string) (baseURL, suite string, components []string) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "deb ") {
		return line, "", nil
	}
	rest := strings.TrimSpace(strings.TrimPrefix(line, "deb "))
	if strings.HasPrefix(rest, "[") {
		if end := strings.IndexByte(rest, ']'); end > 0 {
			rest = strings.TrimSpace(rest[end+1:])
		}
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return "", "", nil
	}
	baseURL = fields[0]
	if len(fields) >= 2 {
		suite = fields[1]
	}
	if len(fields) >= 3 {
		components = fields[2:]
	}
	return baseURL, suite, components
}

func httpGetBytes(ctx context.Context, client *http.Client, rawURL string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}
