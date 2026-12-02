package cmd

import (
	"fmt"
	"strings"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/container"
	"github.com/fanhuadesenlinnn/RepoForge/internal/detect"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/home"
	"github.com/spf13/cobra"
)

func newMakeCommand() *cobra.Command {
	var repoFilter string
	var backendFlag string
	var arches []string
	var targetImage string
	var upstreams []string
	var releasever string
	var syncMode string
	var upgrade bool
	var fullUpgrade bool
	var snapshotFile string
	var fromDirs []string
	var weakDeps bool
	var keepOld bool
	var refresh bool
	var excludes []string
	var dryRun bool

	command := &cobra.Command{
		Use:     "make [packages-or-paths...]",
		GroupID: groupOnline,
		Short:   "制作离线软件源（支持指定包、本地目录、升级源、全量/最新包同步、多系统多架构）",
		Long: `统一离线源制作命令，支持：
  1. 混写软件名、本地 .rpm/.deb 文件与本地目录（自动识别并补齐依赖）
  2. 整合系统升级源（--upgrade，支持离线机快照 --from-snapshot）
  3. 全量或最新包镜像同步（--sync newest | --sync all）
  4. 多系统与多架构批量制作（在 config/config.yaml 的 repos: 中配置，按 repos/<name>/<arch>/ 分目录存放）
  5. 跨发行版制作：支持在 Arch Linux 等任意系统上通过 --backend + --upstream 无容器直连，或通过 --target 调用 Docker/Podman 容器`,
		Example: `  repoforge make vim curl ./my-rpms/                     # 混写软件名与本地包目录
  repoforge make                                         # 按 config/config.yaml 制作（支持多系统多架构）
  repoforge make --upgrade                               # 制作当前系统升级离线源
  repoforge make --upgrade --from-snapshot host.snap     # 按离线机快照制作精准升级源
  repoforge make --sync newest                           # 同步上游源全部最新包
  repoforge make --sync all                              # 同步上游源所有包（含历史版本）
  repoforge make --target rockylinux:9 --arch aarch64 vim # 容器跨系统跨架构制作
  repoforge make --backend rpm --arch x86_64 --upstream https://mirrors.tuna.tsinghua.edu.cn/rocky/9/BaseOS/x86_64/os/ vim`,
		Args: cobra.ArbitraryArgs,
		RunE: func(command *cobra.Command, args []string) error {
			homeDir, err := home.Detect(true)
			if err != nil {
				return err
			}
			cfg, err := config.Load(homeDir)
			if err != nil {
				return err
			}
			runner := executor.New(false)
			sys, _ := detect.Current(command.Context(), runner)

			// Build target profiles:
			// If CLI overrides specify ad-hoc build flags/args and cfg.Repos is empty (or ad-hoc flags set),
			// construct a single spec; otherwise expand cfg.Repos / cfg.Make.
			useAdhoc := len(cfg.Repos) == 0 ||
				len(args) > 0 ||
				len(fromDirs) > 0 ||
				backendFlag != "" ||
				targetImage != "" ||
				len(upstreams) > 0 ||
				upgrade ||
				syncMode != "" ||
				snapshotFile != ""

			var profiles []*config.ProfileConfig
			if useAdhoc && len(cfg.Repos) == 0 {
				spec := cfg.Make
				applyCLIOverrides(command, &spec, repoFilter, backendFlag, arches, targetImage, upstreams, releasever, syncMode, upgrade, fullUpgrade, weakDeps, keepOld, excludes, args, fromDirs)
				profiles, err = config.ExpandSpec(cfg, spec, sys)
				if err != nil {
					return err
				}
			} else if len(cfg.Repos) > 0 && (backendFlag != "" || targetImage != "" || len(upstreams) > 0) {
				// Explicit cross-distro ad-hoc run even when cfg.Repos exists.
				spec := config.RepoSpec{}
				applyCLIOverrides(command, &spec, repoFilter, backendFlag, arches, targetImage, upstreams, releasever, syncMode, upgrade, fullUpgrade, weakDeps, keepOld, excludes, args, fromDirs)
				profiles, err = config.ExpandSpec(cfg, spec, sys)
				if err != nil {
					return err
				}
			} else {
				profiles, err = config.ExpandAllRepos(cfg, sys)
				if err != nil {
					return err
				}
				if repoFilter != "" {
					want := strings.Trim(repoFilter, "/")
					var filtered []*config.ProfileConfig
					for _, p := range profiles {
						if p.Profile == want || p.RepoName == want {
							filtered = append(filtered, p)
						}
					}
					if len(filtered) == 0 {
						return fmt.Errorf("配置中未找到匹配的仓库 %q", repoFilter)
					}
					profiles = filtered
				}
				// Apply runtime flag overrides onto matched repo profiles.
				for _, p := range profiles {
					if len(args) > 0 {
						p.Packages = append([]string{}, args...)
					}
					if len(fromDirs) > 0 {
						p.Packages = append(p.Packages, fromDirs...)
					}
					if command.Flags().Changed("sync") || command.Flags().Changed("upgrade") {
						mode, err := config.NormalizeSyncMode(syncMode, upgrade)
						if err != nil {
							return err
						}
						p.Sync = mode
					}
					if command.Flags().Changed("full-upgrade") {
						p.Online.FullUpgrade = fullUpgrade
					}
					if command.Flags().Changed("weak-deps") {
						p.Online.IncludeWeakDeps = weakDeps
						p.Online.IncludeRecommends = weakDeps
					}
					if command.Flags().Changed("keep-old") {
						p.Online.KeepOld = keepOld
					}
					if len(excludes) > 0 {
						p.Online.Exclude = append(p.Online.Exclude, excludes...)
					}
				}
			}

			// Legacy packages.yaml compatibility fallback when no packages & sync=none.
			if len(profiles) == 1 && len(profiles[0].Packages) == 0 && profiles[0].Sync == config.SyncNone {
				if legacy, exists, lerr := config.LoadLegacyPackages(homeDir); lerr == nil && exists {
					if pkgs := legacy.ForProfile(profiles[0].Profile); len(pkgs) > 0 {
						fmt.Fprintln(command.OutOrStdout(), "[提示] 检测到旧版 config/packages.yaml，已自动读取；建议迁移到唯一的 config/config.yaml。")
						profiles[0].Packages = pkgs
					}
				}
			}

			for _, p := range profiles {
				p.Online.RefreshMetadata = refresh
				if snapshotFile != "" {
					p.Online.SnapshotFile = snapshotFile
					if p.Sync == config.SyncNone {
						p.Sync = config.SyncUpgrade
					}
				}
			}

			out := command.OutOrStdout()
			if dryRun {
				fmt.Fprintf(out, "[Dry-Run] 计划制作 %d 个离线源：\n", len(profiles))
				for _, p := range profiles {
					modeStr := "本机原生"
					if p.Target.ContainerImage != "" {
						modeStr = "容器(" + p.Target.ContainerImage + ")"
					} else if len(p.Online.UpstreamRepos) > 0 {
						modeStr = "自定义上游直连"
					}
					fmt.Fprintf(out, "  - %-24s backend=%s arch=%s sync=%s mode=%s\n    输出目录: %s\n",
						p.Profile, p.Backend, p.Target.Arch, p.Sync, modeStr, p.Repository.PackageDir)
					if len(p.Packages) > 0 {
						fmt.Fprintf(out, "    目标输入: %v\n", p.Packages)
					}
					if len(p.Online.UpstreamRepos) > 0 {
						fmt.Fprintf(out, "    上游源:   %v\n", p.Online.UpstreamRepos)
					}
				}
				return nil
			}

			for i, p := range profiles {
				if i > 0 {
					fmt.Fprintln(out, "\n────────────────────────────────────────")
				}
				fmt.Fprintf(out, "开始制作离线源 [%s] (%s, arch=%s, sync=%s)\n", p.Profile, p.Backend, p.Target.Arch, p.Sync)
				if p.Target.ContainerImage != "" {
					fmt.Fprintf(out, "  容器镜像: %s\n", p.Target.ContainerImage)
				}
				if len(p.Packages) > 0 {
					fmt.Fprintf(out, "  目标输入: %v\n", p.Packages)
				}
				fmt.Fprintf(out, "  输出目录: %s\n\n", p.Repository.PackageDir)

				if p.Target.ContainerImage != "" {
					if err := container.Make(command.Context(), runner, p, p.Packages); err != nil {
						return err
					}
				} else {
					b, err := backendFor(p.Backend, runner)
					if err != nil {
						return err
					}
					if err := b.Make(command.Context(), cfg, p, p.Packages); err != nil {
						return err
					}
				}

				b, _ := backendFor(p.Backend, runner)
				cnt, totalSize, _ := b.CountPackages(p)
				fmt.Fprintf(out, "\n离线源 [%s] 制作完成！包含 %d 个包（总计 %s），输出: %s\n",
					p.Profile, cnt, formatBytes(totalSize), p.Repository.PackageDir)
			}

			fmt.Fprint(out, `
下一步:
  - 瘦身导出到离线机:  repoforge export -o offline-repo.tar.gz
  - 离线机本机启用:    sudo repoforge use --only
  - 局域网多源托管:    sudo repoforge server enable
`)
			return nil
		},
	}

	command.Flags().StringVar(&repoFilter, "repo", "", "指定仓库名称或过滤配置中的仓库（如 rocky-9 或 rocky-9/aarch64）")
	command.Flags().StringVar(&repoFilter, "name", "", "同 --repo（兼容别名）")
	command.Flags().StringVar(&backendFlag, "backend", "", "显式指定源格式（rpm 或 deb，用于 Arch 等跨系统直连）")
	command.Flags().StringSliceVar(&arches, "arch", nil, "目标架构（可多选，如 x86_64,aarch64 或 amd64,arm64）")
	command.Flags().StringVar(&targetImage, "target", "", "容器镜像（方案 A 跨系统制作，如 rockylinux:9、debian:12）")
	command.Flags().StringSliceVar(&upstreams, "upstream", nil, "自定义上游源 URL / .repo / APT 源行（可重复指定）")
	command.Flags().StringVar(&releasever, "releasever", "", "RPM 源的 $releasever 版本号（如 9）")
	command.Flags().StringVar(&syncMode, "sync", "", "同步模式：none | upgrade | newest | all")
	command.Flags().BoolVar(&upgrade, "upgrade", false, "制作当前系统（或快照）的升级离线源（等同 --sync upgrade）")
	command.Flags().BoolVar(&fullUpgrade, "full-upgrade", false, "DEB 升级时使用 dist-upgrade（包含新内核/依赖变更）")
	command.Flags().StringVar(&snapshotFile, "from-snapshot", "", "离线机导出的快照 JSON 文件，用于精准制作升级源")
	command.Flags().StringSliceVar(&fromDirs, "from-dir", nil, "本地包目录（可直接作为位置参数或写入 config.yaml 的 packages）")
	command.Flags().BoolVar(&weakDeps, "weak-deps", false, "同时下载弱依赖/推荐依赖")
	command.Flags().BoolVar(&keepOld, "keep-old", false, "保留旧版本包，不自动清理历史重复版本")
	command.Flags().BoolVar(&refresh, "refresh", false, "强制刷新上游元数据缓存")
	command.Flags().StringSliceVar(&excludes, "exclude", nil, "排除匹配的包（glob 模式，如 *-debuginfo）")
	command.Flags().BoolVar(&dryRun, "dry-run", false, "仅预览将要制作的仓库与参数，不执行实际下载")
	return command
}

func applyCLIOverrides(
	cmd *cobra.Command,
	spec *config.RepoSpec,
	repoName, backendFlag string,
	arches []string,
	targetImage string,
	upstreams []string,
	releasever, syncMode string,
	upgrade, fullUpgrade, weakDeps, keepOld bool,
	excludes, args, fromDirs []string,
) {
	if repoName != "" {
		spec.Name = repoName
	}
	if backendFlag != "" {
		spec.Backend = backendFlag
	}
	if len(arches) > 0 {
		spec.Arch = config.StringOrSlice(arches)
	}
	if targetImage != "" {
		spec.Target = targetImage
	}
	if len(upstreams) > 0 {
		spec.UpstreamRepos = upstreams
	}
	if releasever != "" {
		spec.Releasever = releasever
	}
	if cmd.Flags().Changed("sync") {
		spec.Sync = syncMode
	}
	if cmd.Flags().Changed("upgrade") {
		spec.Upgrade = upgrade
	}
	if cmd.Flags().Changed("full-upgrade") {
		spec.FullUpgrade = fullUpgrade
	}
	if cmd.Flags().Changed("weak-deps") {
		v := weakDeps
		spec.IncludeWeakDeps = &v
	}
	if cmd.Flags().Changed("keep-old") {
		v := keepOld
		spec.KeepOld = &v
	}
	if len(excludes) > 0 {
		spec.Exclude = append(spec.Exclude, excludes...)
	}
	if len(args) > 0 {
		spec.Packages = append([]string{}, args...)
	}
	if len(fromDirs) > 0 {
		spec.Packages = append(spec.Packages, fromDirs...)
	}
}
