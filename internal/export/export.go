// Package export creates lean portable archives of RepoForge (excluding cache
// and logs) and supports manifest-based incremental delta exports.
package export

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/fanhuadesenlinnn/RepoForge/internal/fileutil"
)

// FileEntry records a file's size and SHA256 in an export manifest.
type FileEntry struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Manifest tracks all package files included in an export so subsequent runs
// can produce minimal delta archives with `--since`.
type Manifest struct {
	CreatedAt string               `json:"created_at"`
	Files     map[string]FileEntry `json:"files"`
}

// Options configures a RepoForge export run.
type Options struct {
	HomeDir       string
	OutputPath    string
	RepoFilter    string // optional: only export a specific repo/arch under repos/
	SinceManifest string // optional: previous manifest.json for delta export
	ManifestOut   string // optional: write new manifest.json here
}

// Result summarizes an export operation.
type Result struct {
	OutputPath    string
	ManifestPath  string
	IncludedFiles int
	SkippedFiles  int
	ArchiveSize   int64
}

// Run exports a clean portable tar.gz archive of RepoForge (bin/, config/,
// client/, repos/ — excluding cache/ and logs/).
func Run(opts Options) (Result, error) {
	if opts.HomeDir == "" {
		return Result{}, fmt.Errorf("未指定 RepoForge 工作目录")
	}
	if opts.OutputPath == "" {
		return Result{}, fmt.Errorf("未指定输出归档路径")
	}

	var prev *Manifest
	if opts.SinceManifest != "" {
		m, err := LoadManifest(opts.SinceManifest)
		if err != nil {
			return Result{}, err
		}
		prev = m
	}

	if err := fileutil.EnsureDir(filepath.Dir(opts.OutputPath), 0o755); err != nil {
		return Result{}, err
	}

	tmpPath := opts.OutputPath + ".tmp"
	outFile, err := os.Create(tmpPath)
	if err != nil {
		return Result{}, fmt.Errorf("创建归档文件 %s 失败: %w", opts.OutputPath, err)
	}
	defer func() {
		if outFile != nil {
			outFile.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	gz, err := gzip.NewWriterLevel(outFile, gzip.BestSpeed)
	if err != nil {
		return Result{}, err
	}
	tw := tar.NewWriter(gz)

	newManifest := &Manifest{
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
		Files:     make(map[string]FileEntry),
	}

	// Collect files to include (always skip cache/ and logs/).
	includeRoots := []string{"bin", "config", "client", "repos", ".repoforge-home", "README.md", "CHANGELOG.md"}
	var relPaths []string
	for _, root := range includeRoots {
		fullRoot := filepath.Join(opts.HomeDir, root)
		info, err := os.Stat(fullRoot)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			relPaths = append(relPaths, root)
			continue
		}
		err = filepath.WalkDir(fullRoot, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if d.Name() == "partial" || d.Name() == ".git" {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(d.Name(), ".part") || strings.HasSuffix(d.Name(), ".tmp") {
				return nil
			}
			rel, err := filepath.Rel(opts.HomeDir, path)
			if err != nil {
				return err
			}
			relSlash := filepath.ToSlash(rel)
			if opts.RepoFilter != "" && strings.HasPrefix(relSlash, "repos/") {
				wantPrefix := "repos/" + strings.Trim(filepath.ToSlash(opts.RepoFilter), "/") + "/"
				if !strings.HasPrefix(relSlash, wantPrefix) {
					return nil
				}
			}
			relPaths = append(relPaths, relSlash)
			return nil
		})
		if err != nil {
			return Result{}, err
		}
	}
	sort.Strings(relPaths)

	var res Result
	for _, rel := range relPaths {
		full := filepath.Join(opts.HomeDir, filepath.FromSlash(rel))
		info, err := os.Stat(full)
		if err != nil {
			return Result{}, err
		}

		isPkg := isPackageFile(rel)
		if isPkg {
			sum, err := fileSHA256(full)
			if err != nil {
				return Result{}, err
			}
			entry := FileEntry{Size: info.Size(), SHA256: sum}
			newManifest.Files[rel] = entry
			if prev != nil {
				if old, ok := prev.Files[rel]; ok && old.Size == entry.Size && old.SHA256 == entry.SHA256 {
					res.SkippedFiles++
					continue
				}
			}
		}

		if err := addFileToTar(tw, full, "repoforge/"+rel, info); err != nil {
			return Result{}, err
		}
		res.IncludedFiles++
	}

	if err := tw.Close(); err != nil {
		return Result{}, err
	}
	if err := gz.Close(); err != nil {
		return Result{}, err
	}
	if err := outFile.Close(); err != nil {
		return Result{}, err
	}
	outFile = nil

	if err := os.Rename(tmpPath, opts.OutputPath); err != nil {
		return Result{}, err
	}
	if stat, err := os.Stat(opts.OutputPath); err == nil {
		res.ArchiveSize = stat.Size()
	}
	res.OutputPath = opts.OutputPath

	if opts.ManifestOut != "" {
		if err := SaveManifest(opts.ManifestOut, newManifest); err != nil {
			return Result{}, err
		}
		res.ManifestPath = opts.ManifestOut
	}
	return res, nil
}

func isPackageFile(rel string) bool {
	lower := strings.ToLower(rel)
	return strings.HasSuffix(lower, ".rpm") || strings.HasSuffix(lower, ".deb")
}

func fileSHA256(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func addFileToTar(tw *tar.Writer, fullPath, tarName string, info os.FileInfo) error {
	hdr, err := tar.FileInfoHeader(info, "")
	if err != nil {
		return err
	}
	hdr.Name = tarName
	if err := tw.WriteHeader(hdr); err != nil {
		return err
	}
	f, err := os.Open(fullPath)
	if err != nil {
		return err
	}
	defer f.Close()
	_, err = io.Copy(tw, f)
	return err
}

// SaveManifest writes a Manifest to JSON.
func SaveManifest(path string, m *Manifest) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return fileutil.WriteFile(path, data, 0o644, true)
}

// LoadManifest reads a Manifest JSON file.
func LoadManifest(path string) (*Manifest, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取导出清单 %s 失败: %w", path, err)
	}
	var m Manifest
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, fmt.Errorf("解析导出清单 %s 失败: %w", path, err)
	}
	if m.Files == nil {
		m.Files = make(map[string]FileEntry)
	}
	return &m, nil
}
