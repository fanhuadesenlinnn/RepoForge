// Package cmd implements the RepoForge CLI commands.
package cmd

import (
	"context"
	"fmt"
	"strings"

	"github.com/fanhuadesenlinnn/RepoForge/internal/backend"
	"github.com/fanhuadesenlinnn/RepoForge/internal/backend/deb"
	"github.com/fanhuadesenlinnn/RepoForge/internal/backend/rpm"
	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/detect"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/version"
	"github.com/spf13/cobra"
)

const (
	groupOnline  = "online"
	groupOffline = "offline"
	groupInspect = "inspect"
)

// NewRootCommand constructs the root repoforge command with task-oriented help.
func NewRootCommand() *cobra.Command {
	root := &cobra.Command{
		Use:   "repoforge",
		Short: "多系统、多架构离线 Linux 软件源制作与分发工具",
		Long: `RepoForge - 多系统、多架构离线 Linux 软件源制作与分发工具

快速上手:
  # 1. 在线机器：制作离线软件源（支持指定包、本地目录、升级源、全量/最新包同步、跨系统/跨架构）
  repoforge make vim curl ./my-rpms/            # 混写软件名与本地包/目录
  repoforge make --upgrade                      # 制作当前系统升级源
  repoforge make --sync newest                  # 同步上游源全部最新包
  repoforge make --target rockylinux:9 vim curl # 容器跨系统制作（支持 Arch/任意 Linux）
  repoforge make                                # 按 config/config.yaml 批量制作多系统多架构源

  # 2. 打包瘦身导出（自动排除缓存，支持 --since 差量导出）:
  repoforge export -o offline-repo.tar.gz

  # 3. 在离线机器上启用（单进程同时托管所有系统与架构源）:
  sudo repoforge use --only                     # 仅本机启用 file:// 源（自动屏蔽公网源）
  sudo repoforge server enable                  # 开启局域网 HTTP 源（支持 /setup.sh 一行接入）`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       version.Version,
	}

	root.AddGroup(
		&cobra.Group{ID: groupOnline, Title: "在线制作与导出（在联网机器运行）:"},
		&cobra.Group{ID: groupOffline, Title: "离线使用与分发（在离线机器运行）:"},
		&cobra.Group{ID: groupInspect, Title: "查看与检查:"},
	)

	root.AddCommand(
		newInitCommand(),
		newMakeCommand(),
		newExportCommand(),
		newSnapshotCommand(),
		newUseCommand(),
		newServerCommand(),
		newListCommand(),
		newCheckCommand(),
	)
	return root
}

// Execute runs the root CLI command.
func Execute() error {
	return NewRootCommand().Execute()
}

func noArgs(_ *cobra.Command, args []string) error {
	if len(args) > 0 {
		return fmt.Errorf("此命令不接受额外参数: %v", args)
	}
	return nil
}

func backendFor(name string, runner executor.Runner) (backend.Backend, error) {
	switch name {
	case "rpm":
		return rpm.New(runner), nil
	case "deb":
		return deb.New(runner), nil
	default:
		return nil, fmt.Errorf("不支持的软件源类型: %q", name)
	}
}

// resolveActiveProfile determines the target ProfileConfig for offline commands
// (`use`), matching host OS + architecture across 2-level (<repo>/<arch>) and
// legacy 1-level (<repo>) directories.
func resolveActiveProfile(ctx context.Context, runner executor.Runner, cfg *config.Config, explicitName string, preferDiscovered bool) (*config.ProfileConfig, error) {
	sys, sysErr := detect.Current(ctx, runner)

	if preferDiscovered {
		repos, err := config.DiscoverRepos(cfg)
		if err != nil {
			return nil, err
		}
		if explicitName != "" {
			want := strings.Trim(explicitName, "/")
			hostArch := ""
			if sysErr == nil {
				hostArch = archOf(sys, sys.Backend)
			}
			for _, r := range repos {
				if r.Name == want || (hostArch != "" && r.Name == want+"/"+hostArch) {
					return config.BuildProfileForBackend(cfg, r.Name, r.Backend, sys.ID, sys.VersionID, r.Arch), nil
				}
			}
			for _, r := range repos {
				if r.RepoName == want {
					return config.BuildProfileForBackend(cfg, r.Name, r.Backend, sys.ID, sys.VersionID, r.Arch), nil
				}
			}
			if sysErr == nil {
				return config.BuildProfile(cfg, sys, explicitName)
			}
			return nil, fmt.Errorf("未找到名为 %q 的离线源（可用 repoforge list 查看已有源）", explicitName)
		}
		if len(repos) == 1 {
			r := repos[0]
			return config.BuildProfileForBackend(cfg, r.Name, r.Backend, sys.ID, sys.VersionID, r.Arch), nil
		}
		if len(repos) > 1 && sysErr == nil {
			hostArch := archOf(sys, sys.Backend)
			wantExact := config.DefaultRepoName(sys)
			for _, r := range repos {
				if r.Name == wantExact {
					return config.BuildProfileForBackend(cfg, r.Name, r.Backend, sys.ID, sys.VersionID, r.Arch), nil
				}
			}
			// Match same backend + same arch + OS ID substring.
			osID := strings.ToLower(sys.ID)
			for _, r := range repos {
				if r.Backend == sys.Backend && (r.Arch == "" || r.Arch == hostArch) && osID != "" && strings.Contains(strings.ToLower(r.Name), osID) {
					return config.BuildProfileForBackend(cfg, r.Name, r.Backend, sys.ID, sys.VersionID, r.Arch), nil
				}
			}
			// Fall back to first repo matching current host backend + arch.
			for _, r := range repos {
				if r.Backend == sys.Backend && (r.Arch == "" || r.Arch == hostArch) {
					return config.BuildProfileForBackend(cfg, r.Name, r.Backend, sys.ID, sys.VersionID, r.Arch), nil
				}
			}
		}
	}

	if sysErr != nil {
		return nil, sysErr
	}
	return config.BuildProfile(cfg, sys, explicitName)
}

func archOf(sys detect.System, backendName string) string {
	if backendName == "deb" {
		return sys.DEBArch
	}
	return sys.RPMArch
}

func formatBytes(n int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
		gb = 1024 * mb
	)
	switch {
	case n >= gb:
		return fmt.Sprintf("%.2f GiB", float64(n)/float64(gb))
	case n >= mb:
		return fmt.Sprintf("%.1f MiB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KiB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
