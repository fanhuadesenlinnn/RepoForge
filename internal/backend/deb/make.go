package deb

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fanhuadesenlinnn/RepoForge/internal/backend"
	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/fileutil"
)

// Make downloads DEB packages and dependencies into an isolated APT state, then
// generates Packages and Packages.gz indexes.
func (b *Backend) Make(ctx context.Context, _ *config.Config, profile *config.ProfileConfig, packages []string) error {
	if err := b.Check(ctx, profile); err != nil {
		return err
	}

	inputPkgs, err := backend.CollectPackageFiles(profile.Input.PackageDirs, ".deb", profile.Input.Recursive)
	if err != nil {
		return err
	}
	if len(packages) == 0 && len(inputPkgs) == 0 {
		return fmt.Errorf("未指定要制作的软件包（可直接运行 repoforge make vim curl，或在 config/packages.yaml 中填写）")
	}

	if err := prepareAPT(profile); err != nil {
		return err
	}
	if _, err := backend.CopyPackagesToRepo(inputPkgs, profile.Repository.PackageDir); err != nil {
		return err
	}

	debNames, err := debPackageNames(ctx, b.runner, inputPkgs)
	if err != nil {
		return err
	}
	allPackages := append([]string{}, packages...)
	allPackages = append(allPackages, debNames...)

	options := aptOptions(profile)
	if profile.Online.RunAPTUpdateBeforeMake {
		if _, err := b.runner.Run(ctx, executor.Command{
			Name:    "apt-get",
			Args:    append([]string{"update"}, options...),
			Timeout: time.Hour,
		}); err != nil {
			return fmt.Errorf("更新隔离 apt 软件包列表失败: %w", err)
		}
	}

	args := []string{"install", "--download-only", "--reinstall", "-y"}
	args = append(args, options...)
	args = append(args,
		"-o", fmt.Sprintf("APT::Install-Recommends=%t", profile.Online.IncludeRecommends),
		"-o", fmt.Sprintf("APT::Install-Suggests=%t", profile.Online.IncludeSuggests),
	)
	args = append(args, allPackages...)
	if _, err := b.runner.Run(ctx, executor.Command{
		Name:        "apt-get",
		Args:        args,
		Timeout:     2 * time.Hour,
		ProgressOut: os.Stdout,
		ProgressErr: os.Stderr,
	}); err != nil {
		return fmt.Errorf("下载 DEB 软件包及依赖失败: %w", err)
	}

	return b.generateMetadata(ctx, profile)
}

func (b *Backend) generateMetadata(ctx context.Context, profile *config.ProfileConfig) error {
	tool := profile.Repository.MetadataTool
	if tool == "" {
		tool = "dpkg-scanpackages"
	}
	index, err := b.runner.Run(ctx, executor.Command{
		Name:    tool,
		Args:    []string{".", "/dev/null"},
		Dir:     profile.Repository.PackageDir,
		Timeout: time.Hour,
	})
	if err != nil {
		return fmt.Errorf("生成 DEB Packages 索引失败: %w", err)
	}
	packagesData := []byte(index.Stdout)
	if err := fileutil.WriteFile(filepath.Join(profile.Repository.PackageDir, "Packages"), packagesData, 0o644, true); err != nil {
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
	if err := fileutil.WriteFile(filepath.Join(profile.Repository.PackageDir, "Packages.gz"), gzBuf.Bytes(), 0o644, true); err != nil {
		return err
	}
	return b.VerifyRepo(profile)
}

func debPackageNames(ctx context.Context, runner executor.Runner, files []string) ([]string, error) {
	if len(files) == 0 {
		return nil, nil
	}
	var names []string
	seen := make(map[string]struct{})
	for _, f := range files {
		result, err := runner.Run(ctx, executor.Command{
			Name:    "dpkg-deb",
			Args:    []string{"-f", f, "Package"},
			Timeout: 30 * time.Second,
		})
		if err != nil {
			return nil, fmt.Errorf("提取 DEB 包名失败 %s: %w", f, err)
		}
		name := strings.TrimSpace(result.Stdout)
		if name == "" {
			return nil, fmt.Errorf("DEB 文件中未找到 Package 字段: %s", f)
		}
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		names = append(names, name)
	}
	return names, nil
}

func prepareAPT(profile *config.ProfileConfig) error {
	directories := []string{
		filepath.Join(profile.Online.APTRoot, "var", "lib", "dpkg"),
		filepath.Join(profile.Online.APTState, "lists", "partial"),
		filepath.Join(profile.Online.APTCache, "archives", "partial"),
		filepath.Join(profile.Repository.PackageDir, "partial"),
		profile.Repository.PackageDir,
	}
	for _, path := range directories {
		if err := fileutil.EnsureDir(path, 0o755); err != nil {
			return err
		}
	}
	for _, path := range []string{
		filepath.Join(profile.Online.APTRoot, "var", "lib", "dpkg", "status"),
		filepath.Join(profile.Online.APTState, "status"),
	} {
		if err := fileutil.WriteFile(path, nil, 0o644, false); err != nil {
			return err
		}
	}
	return nil
}

// aptOptions isolates dpkg status and cache/lists so all transitive dependencies
// are downloaded, while reusing host /etc/apt sources and GPG keyrings directly.
func aptOptions(profile *config.ProfileConfig) []string {
	return []string{
		"-o", "Dir::State=" + profile.Online.APTState,
		"-o", "Dir::State::status=" + filepath.Join(profile.Online.APTRoot, "var", "lib", "dpkg", "status"),
		"-o", "Dir::Cache=" + profile.Online.APTCache,
		"-o", "Dir::Cache::archives=" + profile.Repository.PackageDir,
	}
}
