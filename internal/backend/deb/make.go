package deb

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fanhuadesenlinnn/RepoForge/internal/backend"
	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/debpkg"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/fileutil"
	"github.com/fanhuadesenlinnn/RepoForge/internal/mirror"
	"github.com/fanhuadesenlinnn/RepoForge/internal/snapshot"
)

const aptListsFreshness = 10 * time.Minute

// Make executes the unified DEB build flow:
//  1. Optional sync phase (`upgrade`, `newest`, or `all`);
//  2. Optional packages/local-files/local-dirs download & dependency resolution;
//  3. Optional automatic pruning of older duplicate versions;
//  4. Single multi-core pure Go Packages / Packages.gz generation.
func (b *Backend) Make(ctx context.Context, _ *config.Config, profile *config.ProfileConfig, rawPackages []string) error {
	if err := b.Check(ctx, profile); err != nil {
		return err
	}

	allInputs := append([]string{}, rawPackages...)
	allInputs = append(allInputs, profile.Input.PackageDirs...)
	allInputs = append(allInputs, profile.Input.PackageFiles...)

	pkgNames, localFiles, err := backend.ClassifyInputs(allInputs, ".deb", profile.Input.Recursive)
	if err != nil {
		return err
	}
	if profile.Sync == config.SyncNone && len(pkgNames) == 0 && len(localFiles) == 0 {
		return fmt.Errorf("未指定要制作的软件包（可直接运行 repoforge make vim curl，或在 config/config.yaml 中配置 packages / sync）")
	}

	if err := fileutil.EnsureDir(profile.Repository.PackageDir, 0o755); err != nil {
		return err
	}

	// Phase 1: Sync mode (upgrade / newest / all).
	switch profile.Sync {
	case config.SyncNewest, config.SyncAll:
		upstreams := profile.Online.UpstreamRepos
		if len(upstreams) == 0 {
			upstreams = readHostAPTSources()
		}
		if len(upstreams) == 0 {
			return fmt.Errorf("未找到可用的 DEB 上游源（请在 config.yaml 中配置 upstream_repos）")
		}
		res, err := mirror.Sync(ctx, mirror.Options{
			Backend:     "deb",
			Arch:        profile.Target.Arch,
			Mode:        profile.Sync,
			Upstreams:   upstreams,
			TargetDir:   profile.Repository.PackageDir,
			Exclude:     profile.Online.Exclude,
			Concurrency: profile.Online.ParallelDownloads,
			ProgressOut: os.Stdout,
		})
		if err != nil {
			return fmt.Errorf("同步 DEB 上游源失败: %w", err)
		}
		fmt.Fprintf(os.Stdout, "上游源同步完成：总计 %d，新下载 %d，跳过已有 %d\n", res.Total, res.Downloaded, res.Skipped)

	case config.SyncUpgrade:
		if profile.Online.SnapshotFile != "" {
			snap, err := snapshot.Load(profile.Online.SnapshotFile)
			if err != nil {
				return err
			}
			pkgNames = append(pkgNames, snap.PackageNames()...)
		} else {
			if err := b.runUpgradeDownload(ctx, profile); err != nil {
				return err
			}
		}
	}

	// Phase 2: Local package imports + named package dependency downloads.
	if _, err := backend.CopyPackagesToRepo(localFiles, profile.Repository.PackageDir); err != nil {
		return err
	}
	debNames, err := debPackageNames(ctx, b.runner, localFiles)
	if err != nil {
		return err
	}
	allPackages := append([]string{}, pkgNames...)
	allPackages = append(allPackages, debNames...)

	if len(allPackages) > 0 {
		if err := b.runPackageDownload(ctx, profile, allPackages); err != nil {
			return err
		}
	}

	// Phase 3: Auto-prune older duplicate versions (unless keep_old is true or sync=all).
	if !profile.Online.KeepOld && profile.Sync != config.SyncAll {
		if pkgs, listErr := b.ListPackages(ctx, profile); listErr == nil {
			if removed, pruneErr := backend.PruneOldPackages(profile.Repository.PackageDir, pkgs); pruneErr == nil && removed > 0 {
				fmt.Fprintf(os.Stdout, "已自动清理 %d 个旧版本 DEB 包\n", removed)
			}
		}
	}

	// Phase 4: Generate Packages & Packages.gz once using pure Go multi-core indexer.
	return b.generateMetadata(ctx, profile)
}

func (b *Backend) runPackageDownload(ctx context.Context, profile *config.ProfileConfig, allPackages []string) error {
	if err := prepareAPT(profile); err != nil {
		return err
	}
	customSourceList, err := prepareCustomAPTSources(profile)
	if err != nil {
		return err
	}
	options := aptOptions(profile, customSourceList)

	if profile.Online.RunAPTUpdateBeforeMake && (profile.Online.RefreshMetadata || !isAPTListsFresh(profile.Online.APTState)) {
		if _, err := b.runner.Run(ctx, executor.Command{
			Name:    "apt-get",
			Args:    append([]string{"update"}, options...),
			Timeout: time.Hour,
		}); err != nil {
			return fmt.Errorf("更新隔离 apt 软件包列表失败: %w", err)
		}
		markAPTListsFresh(profile.Online.APTState)
	}

	args := []string{"install", "--download-only", "-y"}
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
	return nil
}

func (b *Backend) runUpgradeDownload(ctx context.Context, profile *config.ProfileConfig) error {
	if err := fileutil.EnsureDir(filepath.Join(profile.Repository.PackageDir, "partial"), 0o755); err != nil {
		return err
	}
	args := []string{"upgrade", "--with-new-pkgs", "--download-only", "-y"}
	if profile.Online.FullUpgrade {
		args = []string{"dist-upgrade", "--download-only", "-y"}
	}
	args = append(args, "-o", "Dir::Cache::archives="+profile.Repository.PackageDir)
	if _, err := b.runner.Run(ctx, executor.Command{
		Name:        "apt-get",
		Args:        args,
		Timeout:     2 * time.Hour,
		ProgressOut: os.Stdout,
		ProgressErr: os.Stderr,
	}); err != nil {
		return fmt.Errorf("下载当前系统升级所需 DEB 包失败: %w", err)
	}
	return nil
}

func (b *Backend) generateMetadata(ctx context.Context, profile *config.ProfileConfig) error {
	if err := debpkg.GenerateIndex(ctx, b.runner, profile.Repository.PackageDir); err != nil {
		return fmt.Errorf("生成 DEB Packages 索引失败: %w", err)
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
		control, err := debpkg.ReadControl(ctx, runner, f)
		if err != nil {
			return nil, fmt.Errorf("提取 DEB 包名失败 %s: %w", f, err)
		}
		name := debpkg.ParseField(control, "Package")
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

func prepareCustomAPTSources(profile *config.ProfileConfig) (string, error) {
	if len(profile.Online.UpstreamRepos) == 0 {
		return "", nil
	}
	var lines []string
	for _, entry := range profile.Online.UpstreamRepos {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if strings.HasPrefix(entry, "deb ") {
			lines = append(lines, entry)
			continue
		}
		if strings.HasPrefix(entry, "http://") || strings.HasPrefix(entry, "https://") || strings.HasPrefix(entry, "file:") {
			lines = append(lines, "deb [trusted=yes] "+entry+" ./")
			continue
		}
		data, err := os.ReadFile(entry)
		if err != nil {
			return "", fmt.Errorf("无法读取自定义 DEB 源文件 %s: %w", entry, err)
		}
		lines = append(lines, strings.TrimSpace(string(data)))
	}
	outPath := filepath.Join(profile.Online.APTState, "repoforge-sources.list")
	if err := fileutil.WriteFile(outPath, []byte(strings.Join(lines, "\n")+"\n"), 0o644, true); err != nil {
		return "", err
	}
	return outPath, nil
}

// aptOptions isolates dpkg status and cache/lists so all transitive dependencies
// are downloaded. When customSourceList is non-empty, host /etc/apt/sources.list
// is bypassed (enabling cross-distro direct builds on Arch Linux etc.).
func aptOptions(profile *config.ProfileConfig, customSourceList string) []string {
	opts := []string{
		"-o", "Dir::State=" + profile.Online.APTState,
		"-o", "Dir::State::status=" + filepath.Join(profile.Online.APTRoot, "var", "lib", "dpkg", "status"),
		"-o", "Dir::Cache=" + profile.Online.APTCache,
		"-o", "Dir::Cache::archives=" + profile.Repository.PackageDir,
	}
	if customSourceList != "" {
		opts = append(opts,
			"-o", "Dir::Etc::sourcelist="+customSourceList,
			"-o", "Dir::Etc::sourceparts=-",
		)
		if profile.Target.Arch != "" {
			opts = append(opts, "-o", "APT::Architecture="+profile.Target.Arch)
		}
		if profile.Online.NoGPGCheck {
			opts = append(opts, "-o", "Acquire::AllowInsecureRepositories=true")
		}
	}
	return opts
}

func isAPTListsFresh(aptState string) bool {
	stamp := filepath.Join(aptState, ".last-update")
	info, err := os.Stat(stamp)
	if err != nil {
		return false
	}
	return time.Since(info.ModTime()) < aptListsFreshness
}

func markAPTListsFresh(aptState string) {
	stamp := filepath.Join(aptState, ".last-update")
	_ = fileutil.WriteFile(stamp, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o644, true)
}

func readHostAPTSources() []string {
	var paths []string
	if _, err := os.Stat("/etc/apt/sources.list"); err == nil {
		paths = append(paths, "/etc/apt/sources.list")
	}
	if entries, err := os.ReadDir("/etc/apt/sources.list.d"); err == nil {
		for _, e := range entries {
			if !e.IsDir() && strings.HasSuffix(e.Name(), ".list") {
				paths = append(paths, filepath.Join("/etc/apt/sources.list.d", e.Name()))
			}
		}
	}
	var sources []string
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(f)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if strings.HasPrefix(line, "deb ") {
				sources = append(sources, line)
			}
		}
		_ = f.Close()
	}
	return sources
}
