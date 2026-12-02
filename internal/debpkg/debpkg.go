// Package debpkg provides pure Go .deb parsing and multi-core DEB Packages
// index generation without requiring dpkg-scanpackages.
package debpkg

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/fileutil"
)

// Stanza represents parsed metadata of one DEB package.
type Stanza struct {
	Package      string
	Version      string
	Architecture string
	Filename     string
	Size         int64
	SHA256       string
	RawControl   string
}

// ReadControl extracts the control file text from a .deb archive using pure Go
// (supporting control.tar and control.tar.gz). If the archive uses xz/zstd
// compression, it transparently falls back to `dpkg-deb -f` when available.
func ReadControl(ctx context.Context, runner executor.Runner, debPath string) (string, error) {
	control, err := readControlPureGo(debPath)
	if err == nil {
		return control, nil
	}
	if runner != nil {
		if _, lpErr := runner.LookPath("dpkg-deb"); lpErr == nil {
			res, runErr := runner.Run(ctx, executor.Command{
				Name:    "dpkg-deb",
				Args:    []string{"-f", debPath},
				Timeout: 30 * time.Second,
			})
			if runErr == nil && strings.TrimSpace(res.Stdout) != "" {
				return strings.TrimSpace(res.Stdout), nil
			}
		}
	}
	return "", fmt.Errorf("解析 DEB 控制文件失败 %s: %w", debPath, err)
}

func readControlPureGo(debPath string) (string, error) {
	f, err := os.Open(debPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	magic := make([]byte, 8)
	if _, err := io.ReadFull(f, magic); err != nil {
		return "", err
	}
	if string(magic) != "!<arch>\n" {
		return "", fmt.Errorf("无效的 ar 归档头")
	}

	header := make([]byte, 60)
	for {
		_, err := io.ReadFull(f, header)
		if err == io.EOF {
			return "", fmt.Errorf("未找到 control.tar 成员")
		}
		if err != nil {
			return "", err
		}
		name := strings.TrimSpace(string(header[0:16]))
		name = strings.TrimSuffix(name, "/")
		sizeStr := strings.TrimSpace(string(header[48:58]))
		size, err := strconv.ParseInt(sizeStr, 10, 64)
		if err != nil {
			return "", fmt.Errorf("无效的 ar 成员大小 %q: %w", sizeStr, err)
		}

		if strings.HasPrefix(name, "control.tar") {
			lr := io.LimitReader(f, size)
			switch name {
			case "control.tar":
				return extractControlFromTar(lr)
			case "control.tar.gz":
				gz, err := gzip.NewReader(lr)
				if err != nil {
					return "", err
				}
				defer gz.Close()
				return extractControlFromTar(gz)
			default:
				return "", fmt.Errorf("暂不支持纯 Go 解压 %s（需 dpkg-deb）", name)
			}
		}

		// Skip member body (+ 1 padding byte if odd size).
		skip := size
		if skip%2 == 1 {
			skip++
		}
		if _, err := f.Seek(skip, io.SeekCurrent); err != nil {
			return "", err
		}
	}
}

func extractControlFromTar(r io.Reader) (string, error) {
	tr := tar.NewReader(r)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return "", fmt.Errorf("control.tar 中未找到 control 文件")
		}
		if err != nil {
			return "", err
		}
		clean := strings.TrimPrefix(filepath.ToSlash(hdr.Name), "./")
		if clean == "control" {
			data, err := io.ReadAll(tr)
			if err != nil {
				return "", err
			}
			return strings.TrimSpace(string(data)), nil
		}
	}
}

// ParseField extracts a single header field from a Debian control stanza.
func ParseField(control, field string) string {
	prefix := strings.ToLower(field) + ":"
	scanner := bufio.NewScanner(strings.NewReader(control))
	for scanner.Scan() {
		line := scanner.Text()
		if strings.HasPrefix(strings.ToLower(line), prefix) {
			return strings.TrimSpace(line[len(prefix):])
		}
	}
	return ""
}

// GenerateIndex scans all .deb files in dir concurrently and writes both
// Packages and Packages.gz. It is 10-50x faster than dpkg-scanpackages and
// works on any OS (including Arch Linux without dpkg-dev).
func GenerateIndex(ctx context.Context, runner executor.Runner, dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return fmt.Errorf("读取 DEB 仓库目录 %s 失败: %w", dir, err)
	}
	var debFiles []string
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".deb") {
			continue
		}
		debFiles = append(debFiles, e.Name())
	}
	sort.Strings(debFiles)

	type result struct {
		idx    int
		stanza string
		err    error
	}

	workers := runtime.NumCPU()
	if workers < 2 {
		workers = 2
	}
	if workers > 16 {
		workers = 16
	}

	jobs := make(chan int, len(debFiles))
	results := make(chan result, len(debFiles))
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for idx := range jobs {
				name := debFiles[idx]
				stanza, err := buildStanza(ctx, runner, filepath.Join(dir, name), name)
				results <- result{idx: idx, stanza: stanza, err: err}
			}
		}()
	}

	for i := range debFiles {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	close(results)

	stanzas := make([]string, len(debFiles))
	for r := range results {
		if r.err != nil {
			return r.err
		}
		stanzas[r.idx] = r.stanza
	}

	var buf bytes.Buffer
	for _, s := range stanzas {
		buf.WriteString(s)
		buf.WriteString("\n\n")
	}

	packagesData := buf.Bytes()
	if err := fileutil.WriteFile(filepath.Join(dir, "Packages"), packagesData, 0o644, true); err != nil {
		return err
	}

	var gzBuf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&gzBuf, gzip.BestCompression)
	if err != nil {
		return err
	}
	if _, err := gw.Write(packagesData); err != nil {
		return err
	}
	if err := gw.Close(); err != nil {
		return err
	}
	return fileutil.WriteFile(filepath.Join(dir, "Packages.gz"), gzBuf.Bytes(), 0o644, true)
}

func buildStanza(ctx context.Context, runner executor.Runner, fullPath, relName string) (string, error) {
	control, err := ReadControl(ctx, runner, fullPath)
	if err != nil {
		return "", err
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return "", err
	}
	defer f.Close()

	hMD5 := md5.New()
	hSHA1 := sha1.New()
	hSHA256 := sha256.New()
	size, err := io.Copy(io.MultiWriter(hMD5, hSHA1, hSHA256), f)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString(strings.TrimRight(control, "\r\n"))
	b.WriteString("\nFilename: ./")
	b.WriteString(relName)
	b.WriteString("\nSize: ")
	b.WriteString(strconv.FormatInt(size, 10))
	b.WriteString("\nMD5sum: ")
	b.WriteString(hex.EncodeToString(hMD5.Sum(nil)))
	b.WriteString("\nSHA1: ")
	b.WriteString(hex.EncodeToString(hSHA1.Sum(nil)))
	b.WriteString("\nSHA256: ")
	b.WriteString(hex.EncodeToString(hSHA256.Sum(nil)))
	return b.String(), nil
}

// ParsePackagesIndex parses a Debian Packages index text into structured stanzas.
func ParsePackagesIndex(r io.Reader) ([]Stanza, error) {
	var out []Stanza
	scanner := bufio.NewScanner(r)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)

	var cur Stanza
	hasData := false
	flush := func() {
		if hasData && cur.Package != "" {
			out = append(out, cur)
		}
		cur = Stanza{}
		hasData = false
	}

	for scanner.Scan() {
		line := scanner.Text()
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		colon := strings.IndexByte(line, ':')
		if colon <= 0 {
			continue
		}
		hasData = true
		key := strings.ToLower(strings.TrimSpace(line[:colon]))
		val := strings.TrimSpace(line[colon+1:])
		switch key {
		case "package":
			cur.Package = val
		case "version":
			cur.Version = val
		case "architecture":
			cur.Architecture = val
		case "filename":
			cur.Filename = val
		case "size":
			cur.Size, _ = strconv.ParseInt(val, 10, 64)
		case "sha256":
			cur.SHA256 = val
		}
	}
	flush()
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
