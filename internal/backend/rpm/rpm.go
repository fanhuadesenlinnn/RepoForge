// Package rpm implements the native RPM backend using dnf/yum, createrepo_c,
// and the pure Go concurrent mirror engine.
package rpm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/fanhuadesenlinnn/RepoForge/internal/backend"
	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
)

// Backend manages RPM offline repositories.
type Backend struct {
	runner executor.Runner
}

// New returns an RPM backend.
func New(runner executor.Runner) *Backend {
	return &Backend{runner: runner}
}

// Name returns "rpm".
func (b *Backend) Name() string {
	return "rpm"
}

// VerifyRepo verifies that repodata/repomd.xml exists and is non-empty.
func (b *Backend) VerifyRepo(profile *config.ProfileConfig) error {
	repomd := filepath.Join(profile.Repository.PackageDir, "repodata", "repomd.xml")
	info, err := os.Stat(repomd)
	if err != nil {
		return fmt.Errorf("未找到有效的 RPM 仓库索引 %s（请先运行 repoforge make）: %w", repomd, err)
	}
	if info.Size() == 0 {
		return fmt.Errorf("RPM 仓库索引 %s 为空", repomd)
	}
	return nil
}

// CountPackages returns package count and total size in O(N) without spawning processes.
func (b *Backend) CountPackages(profile *config.ProfileConfig) (int, int64, error) {
	return backend.CountRepoPackages(profile.Repository.PackageDir, ".rpm")
}

// ListPackages lists all .rpm files in the repository directory using batched
// `rpm -qp` calls (up to 200 files per invocation) instead of N serial forks.
func (b *Backend) ListPackages(ctx context.Context, profile *config.ProfileConfig) ([]backend.PackageInfo, error) {
	entries, err := os.ReadDir(profile.Repository.PackageDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取仓库目录 %s 失败: %w", profile.Repository.PackageDir, err)
	}

	var files []string
	sizes := make(map[string]int64)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".rpm") {
			continue
		}
		full := filepath.Join(profile.Repository.PackageDir, entry.Name())
		files = append(files, full)
		if info, err := entry.Info(); err == nil {
			sizes[entry.Name()] = info.Size()
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		return nil, nil
	}

	metaByFile := make(map[string]backend.PackageInfo, len(files))
	if _, err := b.runner.LookPath("rpm"); err == nil {
		const batchSize = 200
		for start := 0; start < len(files); start += batchSize {
			end := start + batchSize
			if end > len(files) {
				end = len(files)
			}
			batch := files[start:end]
			args := append([]string{"-qp", "--qf", "%{NAME}\t%{EPOCHNUM}:%{VERSION}-%{RELEASE}\t%{ARCH}\n"}, batch...)
			res, err := b.runner.Run(ctx, executor.Command{
				Name:    "rpm",
				Args:    args,
				Timeout: 60 * time.Second,
			})
			if err != nil {
				continue
			}
			lines := strings.Split(strings.TrimRight(res.Stdout, "\n"), "\n")
			if len(lines) == len(batch) {
				for i, line := range lines {
					parts := strings.Split(strings.TrimSpace(line), "\t")
					if len(parts) == 3 {
						base := filepath.Base(batch[i])
						ver := strings.TrimPrefix(parts[1], "0:")
						metaByFile[base] = backend.PackageInfo{
							Name:    parts[0],
							Version: ver,
							Arch:    parts[2],
							Size:    sizes[base],
							File:    base,
						}
					}
				}
			}
		}
	}

	pkgs := make([]backend.PackageInfo, 0, len(files))
	for _, full := range files {
		base := filepath.Base(full)
		if p, ok := metaByFile[base]; ok {
			pkgs = append(pkgs, p)
			continue
		}
		name, ver, arch := parseRPMFilename(base)
		pkgs = append(pkgs, backend.PackageInfo{
			Name:    name,
			Version: ver,
			Arch:    arch,
			Size:    sizes[base],
			File:    base,
		})
	}
	return pkgs, nil
}

// parseRPMFilename parses fallback metadata from "name-version-release.arch.rpm".
func parseRPMFilename(filename string) (name, version, arch string) {
	s := strings.TrimSuffix(filename, ".rpm")
	if dot := strings.LastIndexByte(s, '.'); dot > 0 {
		arch = s[dot+1:]
		s = s[:dot]
	}
	relIdx := strings.LastIndexByte(s, '-')
	if relIdx <= 0 {
		return s, "", arch
	}
	verIdx := strings.LastIndexByte(s[:relIdx], '-')
	if verIdx <= 0 {
		return s[:relIdx], s[relIdx+1:], arch
	}
	return s[:verIdx], s[verIdx+1:], arch
}
