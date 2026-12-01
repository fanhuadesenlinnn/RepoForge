// Package deb implements the native DEB backend using apt-get and dpkg-scanpackages.
package deb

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

// Backend manages DEB offline repositories using host apt-get and dpkg-scanpackages.
type Backend struct {
	runner executor.Runner
}

// New returns a DEB backend.
func New(runner executor.Runner) *Backend {
	return &Backend{runner: runner}
}

// Name returns "deb".
func (b *Backend) Name() string {
	return "deb"
}

// VerifyRepo verifies that Packages and Packages.gz exist.
func (b *Backend) VerifyRepo(profile *config.ProfileConfig) error {
	for _, name := range []string{"Packages", "Packages.gz"} {
		path := filepath.Join(profile.Repository.PackageDir, name)
		info, err := os.Stat(path)
		if err != nil {
			return fmt.Errorf("未找到有效的 DEB 仓库索引 %s（请先运行 repoforge make）: %w", path, err)
		}
		if name == "Packages.gz" && info.Size() == 0 {
			return fmt.Errorf("DEB 仓库索引 %s 为空", path)
		}
	}
	return nil
}

// ListPackages lists all .deb files in the repository directory.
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
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".deb") {
			continue
		}
		full := filepath.Join(profile.Repository.PackageDir, entry.Name())
		files = append(files, full)
		if info, err := entry.Info(); err == nil {
			sizes[entry.Name()] = info.Size()
		}
	}
	sort.Strings(files)

	hasDpkgDeb := false
	if _, err := b.runner.LookPath("dpkg-deb"); err == nil {
		hasDpkgDeb = true
	}

	pkgs := make([]backend.PackageInfo, 0, len(files))
	for _, full := range files {
		base := filepath.Base(full)
		pkg := backend.PackageInfo{
			Name: strings.TrimSuffix(base, ".deb"),
			Size: sizes[base],
			File: base,
		}
		if hasDpkgDeb {
			res, err := b.runner.Run(ctx, executor.Command{
				Name:    "dpkg-deb",
				Args:    []string{"-W", "-f", "${Package}\t${Version}\t${Architecture}\n", full},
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
