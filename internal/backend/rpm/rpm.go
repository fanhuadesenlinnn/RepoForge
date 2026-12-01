// Package rpm implements the native RPM backend using dnf/yum and createrepo_c.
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

// Backend manages RPM offline repositories using host dnf/yum and createrepo_c.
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

// ListPackages lists all .rpm files in the repository directory.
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

	hasRPM := false
	if _, err := b.runner.LookPath("rpm"); err == nil {
		hasRPM = true
	}

	pkgs := make([]backend.PackageInfo, 0, len(files))
	for _, full := range files {
		base := filepath.Base(full)
		pkg := backend.PackageInfo{
			Name: strings.TrimSuffix(base, ".rpm"),
			Size: sizes[base],
			File: base,
		}
		if hasRPM {
			res, err := b.runner.Run(ctx, executor.Command{
				Name:    "rpm",
				Args:    []string{"-qp", "--qf", "%{NAME}\t%{VERSION}-%{RELEASE}\t%{ARCH}\n", full},
				Timeout: 10 * time.Second,
			})
			if err == nil {
				parts := strings.Split(strings.TrimSpace(res.Stdout), "\t")
				if len(parts) == 3 {
					pkg.Name = parts[0]
					pkg.Version = parts[1]
					pkg.Arch = parts[2]
				}
			}
		}
		pkgs = append(pkgs, pkg)
	}
	return pkgs, nil
}
