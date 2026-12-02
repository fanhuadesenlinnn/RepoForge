// Package deb implements the DEB backend using apt-get, the built-in pure Go
// concurrent Packages indexer, and the pure Go concurrent mirror engine.
package deb

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/fanhuadesenlinnn/RepoForge/internal/backend"
	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/debpkg"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
)

// Backend manages DEB offline repositories.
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

// CountPackages returns package count and total size in O(N) without spawning processes.
func (b *Backend) CountPackages(profile *config.ProfileConfig) (int, int64, error) {
	return backend.CountRepoPackages(profile.Repository.PackageDir, ".deb")
}

// ListPackages lists all .deb files in the repository directory.
// Fast path: parses the already-generated Packages index file in memory (<1ms).
// Fallback: reads control metadata via pure Go / dpkg-deb when no index exists.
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
		files = append(files, entry.Name())
		if info, err := entry.Info(); err == nil {
			sizes[entry.Name()] = info.Size()
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		return nil, nil
	}

	indexed := make(map[string]debpkg.Stanza, len(files))
	if f, err := os.Open(filepath.Join(profile.Repository.PackageDir, "Packages")); err == nil {
		if stanzas, parseErr := debpkg.ParsePackagesIndex(f); parseErr == nil {
			for _, s := range stanzas {
				indexed[filepath.Base(s.Filename)] = s
			}
		}
		_ = f.Close()
	}

	pkgs := make([]backend.PackageInfo, 0, len(files))
	for _, base := range files {
		if s, ok := indexed[base]; ok && s.Package != "" {
			pkgs = append(pkgs, backend.PackageInfo{
				Name:    s.Package,
				Version: s.Version,
				Arch:    s.Architecture,
				Size:    sizes[base],
				File:    base,
			})
			continue
		}
		pkg := backend.PackageInfo{
			Name: strings.TrimSuffix(base, ".deb"),
			Size: sizes[base],
			File: base,
		}
		if control, err := debpkg.ReadControl(ctx, b.runner, filepath.Join(profile.Repository.PackageDir, base)); err == nil {
			if n := debpkg.ParseField(control, "Package"); n != "" {
				pkg.Name = n
			}
			pkg.Version = debpkg.ParseField(control, "Version")
			pkg.Arch = debpkg.ParseField(control, "Architecture")
		}
		pkgs = append(pkgs, pkg)
	}
	return pkgs, nil
}
