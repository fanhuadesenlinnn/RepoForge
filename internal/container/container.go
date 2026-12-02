// Package container implements Scheme A: cross-distro and cross-architecture
// offline repository building via Docker or Podman containers.
package container

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fanhuadesenlinnn/RepoForge/internal/backend"
	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/debpkg"
	"github.com/fanhuadesenlinnn/RepoForge/internal/detect"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/fileutil"
	"github.com/fanhuadesenlinnn/RepoForge/internal/snapshot"
)

// FindRuntime returns "docker" or "podman" if installed.
func FindRuntime(runner executor.Runner) (string, error) {
	rt, err := detect.FindAny(runner, "docker", "podman")
	if err != nil {
		return "", fmt.Errorf("未找到 docker 或 podman，无法启用 --target 容器跨发行版制作")
	}
	return rt, nil
}

// Make builds an offline repository inside a target distribution container,
// mounting profile.Repository.PackageDir directly so downloaded packages and
// metadata are written straight to the host's repos/<name>/<arch>/ directory.
func Make(ctx context.Context, runner executor.Runner, profile *config.ProfileConfig, rawPackages []string) error {
	runtimeBin, err := FindRuntime(runner)
	if err != nil {
		return err
	}
	if profile.Target.ContainerImage == "" {
		return fmt.Errorf("未指定容器镜像（--target）")
	}

	ext := ".rpm"
	if profile.Backend == "deb" {
		ext = ".deb"
	}

	allInputs := append([]string{}, rawPackages...)
	allInputs = append(allInputs, profile.Input.PackageDirs...)
	allInputs = append(allInputs, profile.Input.PackageFiles...)

	pkgNames, localFiles, err := backend.ClassifyInputs(allInputs, ext, profile.Input.Recursive)
	if err != nil {
		return err
	}
	if profile.Sync == config.SyncUpgrade && profile.Online.SnapshotFile != "" {
		snap, err := snapshot.Load(profile.Online.SnapshotFile)
		if err != nil {
			return err
		}
		pkgNames = append(pkgNames, snap.PackageNames()...)
	}
	if profile.Sync == config.SyncNone && len(pkgNames) == 0 && len(localFiles) == 0 {
		return fmt.Errorf("未指定要制作的软件包（请传入软件名、本地路径，或指定 --sync）")
	}

	if err := fileutil.EnsureDir(profile.Repository.PackageDir, 0o755); err != nil {
		return err
	}
	imported, err := backend.CopyPackagesToRepo(localFiles, profile.Repository.PackageDir)
	if err != nil {
		return err
	}
	var containerLocalFiles []string
	for _, dst := range imported {
		containerLocalFiles = append(containerLocalFiles, "/out/"+filepath.Base(dst))
	}

	script := buildContainerScript(profile, pkgNames, containerLocalFiles)
	args := BuildRunArgs(profile, script)

	fmt.Fprintf(os.Stdout, "启动容器 [%s] (%s) 制作离线源...\n", profile.Target.ContainerImage, runtimeBin)
	if _, err := runner.Run(ctx, executor.Command{
		Name:        runtimeBin,
		Args:        args,
		Timeout:     4 * time.Hour,
		ProgressOut: os.Stdout,
		ProgressErr: os.Stderr,
	}); err != nil {
		return fmt.Errorf("容器内制作离线源失败: %w", err)
	}

	// For DEB, generate Packages & Packages.gz on the host using our pure Go
	// multi-core indexer so the container never needs dpkg-dev installed.
	if profile.Backend == "deb" {
		if err := debpkg.GenerateIndex(ctx, runner, profile.Repository.PackageDir); err != nil {
			return fmt.Errorf("生成 DEB 索引失败: %w", err)
		}
	}
	return nil
}

// BuildRunArgs constructs the `docker/podman run` arguments.
func BuildRunArgs(profile *config.ProfileConfig, script string) []string {
	args := []string{"run", "--rm"}
	if plat := config.DockerPlatformForArch(profile.Target.Arch); plat != "" {
		args = append(args, "--platform", plat)
	}
	absOut, err := filepath.Abs(profile.Repository.PackageDir)
	if err != nil {
		absOut = profile.Repository.PackageDir
	}
	args = append(args, "-v", absOut+":/out")
	args = append(args, profile.Target.ContainerImage, "sh", "-c", script)
	return args
}

func buildContainerScript(profile *config.ProfileConfig, pkgNames, containerLocalFiles []string) string {
	if profile.Backend == "deb" {
		return buildDEBScript(profile, pkgNames, containerLocalFiles)
	}
	return buildRPMScript(profile, pkgNames, containerLocalFiles)
}

func buildRPMScript(profile *config.ProfileConfig, pkgNames, containerLocalFiles []string) string {
	var b strings.Builder
	b.WriteString("set -e\n")
	b.WriteString("MGR=$(command -v dnf || command -v yum)\n")
	b.WriteString("mkdir -p /tmp/rf-root /out\n")

	if len(profile.Online.UpstreamRepos) > 0 {
		b.WriteString("mkdir -p /tmp/rf-repos.d\n")
		b.WriteString("cat > /tmp/rf-repos.d/upstream.repo <<'EOF'\n")
		for i, u := range profile.Online.UpstreamRepos {
			fmt.Fprintf(&b, "[rf-up-%d]\nname=RF Upstream %d\nbaseurl=%s\nenabled=1\ngpgcheck=0\n\n", i+1, i+1, u)
		}
		b.WriteString("EOF\n")
		b.WriteString("REPO_OPT=\"--setopt=reposdir=/tmp/rf-repos.d --nogpgcheck\"\n")
	} else {
		b.WriteString("REPO_OPT=\"\"\n")
	}

	parallelOpt := fmt.Sprintf("--setopt=max_parallel_downloads=%d", max(profile.Online.ParallelDownloads, 10))
	weakOpt := fmt.Sprintf("--setopt=install_weak_deps=%t", profile.Online.IncludeWeakDeps)

	switch profile.Sync {
	case config.SyncNewest:
		fmt.Fprintf(&b, "$MGR $REPO_OPT reposync --newest-only --norepopath --download-path=/out %s\n", parallelOpt)
	case config.SyncAll:
		fmt.Fprintf(&b, "$MGR $REPO_OPT reposync --norepopath --download-path=/out %s\n", parallelOpt)
	case config.SyncUpgrade:
		if profile.Online.SnapshotFile == "" {
			fmt.Fprintf(&b, "$MGR $REPO_OPT upgrade -y --best --downloadonly --downloaddir=/out %s %s\n", weakOpt, parallelOpt)
		}
	}

	targets := append([]string{}, pkgNames...)
	targets = append(targets, containerLocalFiles...)
	if len(targets) > 0 {
		quoted := make([]string, 0, len(targets))
		for _, t := range targets {
			quoted = append(quoted, shellQuote(t))
		}
		fmt.Fprintf(&b, "$MGR $REPO_OPT --installroot=/tmp/rf-root install -y --downloadonly --downloaddir=/out %s %s %s\n",
			weakOpt, parallelOpt, strings.Join(quoted, " "))
	}

	b.WriteString("if ! command -v createrepo_c >/dev/null 2>&1 && ! command -v createrepo >/dev/null 2>&1; then $MGR install -y createrepo_c || $MGR install -y createrepo; fi\n")
	b.WriteString("CR=$(command -v createrepo_c || command -v createrepo)\n")
	b.WriteString("$CR --update /out\n")
	return b.String()
}

func buildDEBScript(profile *config.ProfileConfig, pkgNames, containerLocalFiles []string) string {
	var b strings.Builder
	b.WriteString("set -e\n")
	b.WriteString("export DEBIAN_FRONTEND=noninteractive\n")
	b.WriteString("mkdir -p /tmp/rf-apt/root/var/lib/dpkg /tmp/rf-apt/state/lists/partial /tmp/rf-apt/cache/archives/partial /out/partial\n")
	b.WriteString(": > /tmp/rf-apt/root/var/lib/dpkg/status\n")

	if len(profile.Online.UpstreamRepos) > 0 {
		b.WriteString("cat > /tmp/rf-apt/sources.list <<'EOF'\n")
		for _, u := range profile.Online.UpstreamRepos {
			if strings.HasPrefix(u, "deb ") {
				b.WriteString(u + "\n")
			} else {
				b.WriteString("deb [trusted=yes] " + u + " ./\n")
			}
		}
		b.WriteString("EOF\n")
		b.WriteString("SRC_OPT=\"-o Dir::Etc::sourcelist=/tmp/rf-apt/sources.list -o Dir::Etc::sourceparts=-\"\n")
	} else {
		b.WriteString("SRC_OPT=\"\"\n")
	}

	b.WriteString("APT_OPTS=\"$SRC_OPT -o Dir::State=/tmp/rf-apt/state -o Dir::State::status=/tmp/rf-apt/root/var/lib/dpkg/status -o Dir::Cache=/tmp/rf-apt/cache -o Dir::Cache::archives=/out\"\n")

	if profile.Sync == config.SyncUpgrade && profile.Online.SnapshotFile == "" {
		b.WriteString("apt-get update $SRC_OPT\n")
		if profile.Online.FullUpgrade {
			b.WriteString("apt-get dist-upgrade --download-only -y $SRC_OPT -o Dir::Cache::archives=/out\n")
		} else {
			b.WriteString("apt-get upgrade --with-new-pkgs --download-only -y $SRC_OPT -o Dir::Cache::archives=/out\n")
		}
	}

	if len(pkgNames) > 0 || len(containerLocalFiles) > 0 {
		b.WriteString("apt-get update $APT_OPTS\n")
		var quoted []string
		for _, p := range pkgNames {
			quoted = append(quoted, shellQuote(p))
		}
		if len(containerLocalFiles) > 0 {
			for _, f := range containerLocalFiles {
				quoted = append(quoted, fmt.Sprintf("$(dpkg-deb -f %s Package)", shellQuote(f)))
			}
		}
		fmt.Fprintf(&b, "apt-get install --download-only -y $APT_OPTS -o APT::Install-Recommends=%t -o APT::Install-Suggests=false %s\n",
			profile.Online.IncludeRecommends, strings.Join(quoted, " "))
	}
	return b.String()
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'"
}
