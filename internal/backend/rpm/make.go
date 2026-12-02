package rpm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/fanhuadesenlinnn/RepoForge/internal/backend"
	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/detect"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/fileutil"
	"github.com/fanhuadesenlinnn/RepoForge/internal/mirror"
	"github.com/fanhuadesenlinnn/RepoForge/internal/snapshot"
)

// Make executes the unified RPM build flow:
//  1. Optional sync phase (`upgrade`, `newest`, or `all`);
//  2. Optional packages/local-files/local-dirs download & dependency resolution;
//  3. Optional automatic pruning of older duplicate versions;
//  4. Single metadata index generation via createrepo_c (multi-core + cachedir).
func (b *Backend) Make(ctx context.Context, cfg *config.Config, profile *config.ProfileConfig, rawPackages []string) error {
	if err := b.Check(ctx, profile); err != nil {
		return err
	}

	allInputs := append([]string{}, rawPackages...)
	allInputs = append(allInputs, profile.Input.PackageDirs...)
	allInputs = append(allInputs, profile.Input.PackageFiles...)

	pkgNames, localFiles, err := backend.ClassifyInputs(allInputs, ".rpm", profile.Input.Recursive)
	if err != nil {
		return err
	}
	if profile.Sync == config.SyncNone && len(pkgNames) == 0 && len(localFiles) == 0 {
		return fmt.Errorf("未指定要制作的软件包（可直接运行 repoforge make vim curl，或在 config/config.yaml 中配置 packages / sync）")
	}

	if err := fileutil.EnsureDir(profile.Repository.PackageDir, 0o755); err != nil {
		return err
	}

	// Prepare custom upstream reposdir when configured (enables cross-distro direct mode on Arch etc.).
	customReposDir, err := prepareCustomRPMReposDir(cfg, profile)
	if err != nil {
		return err
	}

	// Phase 1: Sync mode (upgrade / newest / all).
	switch profile.Sync {
	case config.SyncNewest, config.SyncAll:
		if len(profile.Online.UpstreamRepos) > 0 {
			res, err := mirror.Sync(ctx, mirror.Options{
				Backend:     "rpm",
				Arch:        profile.Target.Arch,
				Mode:        profile.Sync,
				Upstreams:   profile.Online.UpstreamRepos,
				TargetDir:   profile.Repository.PackageDir,
				Exclude:     profile.Online.Exclude,
				Concurrency: profile.Online.ParallelDownloads,
				ProgressOut: os.Stdout,
			})
			if err != nil {
				return fmt.Errorf("同步 RPM 上游源失败: %w", err)
			}
			fmt.Fprintf(os.Stdout, "上游源同步完成：总计 %d，新下载 %d，跳过已有 %d\n", res.Total, res.Downloaded, res.Skipped)
		} else {
			if err := b.runReposync(ctx, profile, customReposDir); err != nil {
				return err
			}
		}

	case config.SyncUpgrade:
		if profile.Online.SnapshotFile != "" {
			snap, err := snapshot.Load(profile.Online.SnapshotFile)
			if err != nil {
				return err
			}
			pkgNames = append(pkgNames, snap.PackageNames()...)
		} else {
			if err := b.runUpgradeDownload(ctx, profile, customReposDir); err != nil {
				return err
			}
		}
	}

	// Phase 2: Local package imports + named package dependency downloads.
	repoPkgs, err := backend.CopyPackagesToRepo(localFiles, profile.Repository.PackageDir)
	if err != nil {
		return err
	}

	if len(pkgNames) > 0 || len(repoPkgs) > 0 {
		if err := b.runPackageDownload(ctx, cfg, profile, customReposDir, pkgNames, repoPkgs); err != nil {
			return err
		}
	}

	// Phase 3: Auto-prune older duplicate versions (unless keep_old is true or sync=all).
	if !profile.Online.KeepOld && profile.Sync != config.SyncAll {
		if pkgs, listErr := b.ListPackages(ctx, profile); listErr == nil {
			if removed, pruneErr := backend.PruneOldPackages(profile.Repository.PackageDir, pkgs); pruneErr == nil && removed > 0 {
				fmt.Fprintf(os.Stdout, "已自动清理 %d 个旧版本 RPM 包\n", removed)
			}
		}
	}

	// Phase 4: Generate metadata once.
	return b.generateMetadata(ctx, profile)
}

func (b *Backend) runPackageDownload(ctx context.Context, cfg *config.Config, profile *config.ProfileConfig, customReposDir string, packages, repoPkgs []string) error {
	if profile.Online.CleanInstallrootBeforeMake || profile.Online.RefreshMetadata {
		if err := fileutil.RemoveAllWithin(cfg.Paths.CacheDir, profile.Online.Installroot); err != nil {
			return err
		}
	} else {
		// Preserve dnf metadata cache inside installroot, only reset virtual rpmdb
		// so all transitive dependencies are solved from scratch.
		_ = os.RemoveAll(filepath.Join(profile.Online.Installroot, "var", "lib", "rpm"))
		_ = os.RemoveAll(filepath.Join(profile.Online.Installroot, "usr", "lib", "sysimage", "rpm"))
	}
	if err := fileutil.EnsureDir(profile.Online.Installroot, 0o755); err != nil {
		return err
	}

	manager, err := detect.FindAny(b.runner, "dnf", "yum")
	if err != nil {
		return err
	}
	args := rpmDownloadArgs(profile, customReposDir, packages, repoPkgs)
	if _, err := b.runner.Run(ctx, executor.Command{
		Name:        manager,
		Args:        args,
		Timeout:     2 * time.Hour,
		ProgressOut: os.Stdout,
		ProgressErr: os.Stderr,
	}); err != nil {
		return fmt.Errorf("下载 RPM 软件包及依赖失败: %w", err)
	}
	return nil
}

func (b *Backend) runUpgradeDownload(ctx context.Context, profile *config.ProfileConfig, customReposDir string) error {
	manager, err := detect.FindAny(b.runner, "dnf", "yum")
	if err != nil {
		return err
	}
	args := rpmUpgradeDownloadArgs(manager, profile, customReposDir)
	if _, err := b.runner.Run(ctx, executor.Command{
		Name:        manager,
		Args:        args,
		Timeout:     2 * time.Hour,
		ProgressOut: os.Stdout,
		ProgressErr: os.Stderr,
	}); err != nil {
		return fmt.Errorf("下载当前系统升级所需 RPM 包失败: %w", err)
	}
	return nil
}

func (b *Backend) runReposync(ctx context.Context, profile *config.ProfileConfig, customReposDir string) error {
	manager, err := detect.FindAny(b.runner, "dnf", "yum")
	if err != nil {
		return err
	}
	args := []string{"reposync", "--download-path=" + profile.Repository.PackageDir, "--norepopath"}
	if profile.Sync == config.SyncNewest {
		args = append(args, "--newest-only")
		if !profile.Online.KeepOld {
			args = append(args, "--delete")
		}
	}
	if customReposDir != "" {
		args = append(args, "--setopt=reposdir="+customReposDir)
	}
	if profile.Online.Releasever != "" {
		args = append(args, "--releasever="+profile.Online.Releasever)
	}
	if profile.Target.Arch != "" {
		args = append(args, "--arch="+profile.Target.Arch, "--arch=noarch")
	}
	for _, name := range profile.Online.DisableRepos {
		args = append(args, "--disablerepo="+name)
	}
	for _, name := range profile.Online.EnableRepos {
		args = append(args, "--enablerepo="+name)
	}
	if profile.Online.ParallelDownloads > 0 {
		args = append(args, fmt.Sprintf("--setopt=max_parallel_downloads=%d", profile.Online.ParallelDownloads))
	}
	if _, err := b.runner.Run(ctx, executor.Command{
		Name:        manager,
		Args:        args,
		Timeout:     4 * time.Hour,
		ProgressOut: os.Stdout,
		ProgressErr: os.Stderr,
	}); err != nil {
		return fmt.Errorf("执行 RPM reposync 失败（请确认已安装 dnf-plugins-core 或在 config.yaml 中配置 upstream_repos）: %w", err)
	}
	return nil
}

func (b *Backend) generateMetadata(ctx context.Context, profile *config.ProfileConfig) error {
	tool, err := detect.FindAny(b.runner, profile.Repository.MetadataTool, "createrepo_c", "createrepo")
	if err != nil {
		return fmt.Errorf("%s", detect.MissingToolHint("createrepo_c", "rpm"))
	}
	var args []string
	if profile.Repository.CreaterepoUpdate {
		args = append(args, "--update")
	}
	if filepath.Base(tool) == "createrepo_c" {
		workers := runtime.NumCPU()
		if workers < 2 {
			workers = 2
		}
		args = append(args, "--workers", strconv.Itoa(workers))
		if profile.Repository.CreaterepoCache != "" {
			if err := fileutil.EnsureDir(profile.Repository.CreaterepoCache, 0o755); err == nil {
				args = append(args, "--cachedir", profile.Repository.CreaterepoCache)
			}
		}
	}
	args = append(args, profile.Repository.PackageDir)
	if _, err := b.runner.Run(ctx, executor.Command{
		Name:    tool,
		Args:    args,
		Timeout: time.Hour,
	}); err != nil {
		return fmt.Errorf("生成 RPM 软件源索引失败: %w", err)
	}
	return b.VerifyRepo(profile)
}

func rpmDownloadArgs(profile *config.ProfileConfig, customReposDir string, packages, rpmFiles []string) []string {
	args := []string{"--installroot=" + profile.Online.Installroot}
	if customReposDir != "" {
		args = append(args, "--setopt=reposdir="+customReposDir)
	}
	if profile.Target.Arch != "" && customReposDir != "" {
		args = append(args, "--forcearch="+profile.Target.Arch)
	}
	if profile.Online.Releasever != "" {
		args = append(args, "--releasever="+profile.Online.Releasever)
	}
	for _, name := range profile.Online.DisableRepos {
		args = append(args, "--disablerepo="+name)
	}
	for _, name := range profile.Online.EnableRepos {
		args = append(args, "--enablerepo="+name)
	}
	if profile.Online.NoGPGCheck || customReposDir != "" {
		args = append(args, "--nogpgcheck")
	}
	if profile.Online.RefreshMetadata {
		args = append(args, "--refresh")
	}
	args = append(args,
		"install",
		"-y",
		"--downloadonly",
		"--downloaddir", profile.Repository.PackageDir,
		fmt.Sprintf("--setopt=install_weak_deps=%t", profile.Online.IncludeWeakDeps),
	)
	if profile.Online.ParallelDownloads > 0 {
		args = append(args, fmt.Sprintf("--setopt=max_parallel_downloads=%d", profile.Online.ParallelDownloads))
	}
	for _, ex := range profile.Online.Exclude {
		args = append(args, "--exclude="+ex)
	}
	args = append(args, packages...)
	args = append(args, rpmFiles...)
	return args
}

func rpmUpgradeDownloadArgs(manager string, profile *config.ProfileConfig, customReposDir string) []string {
	var args []string
	if customReposDir != "" {
		args = append(args, "--setopt=reposdir="+customReposDir)
	}
	if profile.Online.Releasever != "" {
		args = append(args, "--releasever="+profile.Online.Releasever)
	}
	for _, name := range profile.Online.DisableRepos {
		args = append(args, "--disablerepo="+name)
	}
	for _, name := range profile.Online.EnableRepos {
		args = append(args, "--enablerepo="+name)
	}
	if profile.Online.NoGPGCheck {
		args = append(args, "--nogpgcheck")
	}
	if profile.Online.RefreshMetadata {
		args = append(args, "--refresh")
	}

	action := "upgrade"
	if filepath.Base(manager) == "yum" {
		action = "update"
	}
	args = append(args,
		action,
		"-y",
		"--best",
		"--downloadonly",
		"--downloaddir", profile.Repository.PackageDir,
		fmt.Sprintf("--setopt=install_weak_deps=%t", profile.Online.IncludeWeakDeps),
	)
	if profile.Online.ParallelDownloads > 0 {
		args = append(args, fmt.Sprintf("--setopt=max_parallel_downloads=%d", profile.Online.ParallelDownloads))
	}
	for _, ex := range profile.Online.Exclude {
		args = append(args, "--exclude="+ex)
	}
	return args
}

// prepareCustomRPMReposDir creates a temporary repos.d directory from
// profile.Online.UpstreamRepos (URLs, .repo files, or directories).
func prepareCustomRPMReposDir(cfg *config.Config, profile *config.ProfileConfig) (string, error) {
	if len(profile.Online.UpstreamRepos) == 0 {
		return "", nil
	}
	key := config.SanitizeName(strings.ReplaceAll(profile.Profile, "/", "-"))
	reposDir := filepath.Join(cfg.Paths.CacheDir, "rpm-repos.d", key)
	if err := os.RemoveAll(reposDir); err != nil {
		return "", err
	}
	if err := fileutil.EnsureDir(reposDir, 0o755); err != nil {
		return "", err
	}

	var generated strings.Builder
	urlIdx := 0
	for _, entry := range profile.Online.UpstreamRepos {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.HasPrefix(entry, "http://") || strings.HasPrefix(entry, "https://") || strings.HasPrefix(entry, "file://") {
			urlIdx++
			fmt.Fprintf(&generated, "[repoforge-upstream-%d]\nname=RepoForge Upstream %d\nbaseurl=%s\nenabled=1\ngpgcheck=0\n\n",
				urlIdx, urlIdx, entry)
			continue
		}
		info, err := os.Stat(entry)
		if err != nil {
			return "", fmt.Errorf("无法访问自定义 RPM 源 %s: %w", entry, err)
		}
		if info.IsDir() {
			files, err := os.ReadDir(entry)
			if err != nil {
				return "", err
			}
			for _, f := range files {
				if !f.IsDir() && strings.HasSuffix(f.Name(), ".repo") {
					data, err := os.ReadFile(filepath.Join(entry, f.Name()))
					if err != nil {
						return "", err
					}
					if err := fileutil.WriteFile(filepath.Join(reposDir, f.Name()), data, 0o644, true); err != nil {
						return "", err
					}
				}
			}
		} else {
			data, err := os.ReadFile(entry)
			if err != nil {
				return "", err
			}
			if err := fileutil.WriteFile(filepath.Join(reposDir, filepath.Base(entry)), data, 0o644, true); err != nil {
				return "", err
			}
		}
	}
	if generated.Len() > 0 {
		if err := fileutil.WriteFile(filepath.Join(reposDir, "repoforge-upstream.repo"), []byte(generated.String()), 0o644, true); err != nil {
			return "", err
		}
	}
	return reposDir, nil
}
