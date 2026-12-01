// Package cmd implements the RepoForge CLI commands.
package cmd

import (
	"context"
	"fmt"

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
		Short: "离线 Linux 软件源制作与分发工具（基于本机 dnf/yum/apt）",
		Long: `RepoForge - 离线 Linux 软件源制作与分发工具（基于本机 dnf/yum/apt）

快速上手:
  # 1. 在线机器：制作离线软件源（自动识别当前发行版和架构）
  repoforge make vim curl          # 直接指定要打包的软件（自动下载全部依赖）
  repoforge make                   # 或按 config/packages.yaml 中的列表制作
  repoforge make-upgrade           # 或制作当前系统的全量升级离线源

  # 2. 将整个 RepoForge 目录复制到离线机器后：
  sudo repoforge use               # 仅本机启用 file:// 离线源
  sudo repoforge server enable     # 或开启局域网 HTTP 源供其他机器使用`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       version.Version,
	}

	root.AddGroup(
		&cobra.Group{ID: groupOnline, Title: "在线制作（在联网机器运行）:"},
		&cobra.Group{ID: groupOffline, Title: "离线使用（在离线机器运行）:"},
		&cobra.Group{ID: groupInspect, Title: "查看与检查:"},
	)

	root.AddCommand(
		newInitCommand(),
		newMakeCommand(),
		newMakeUpgradeCommand(),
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

// resolveActiveProfile determines the target ProfileConfig.
// When preferDiscovered is true (offline commands like `use` / `list`), it first
// looks for an already-built repository under repos/ so offline hosts work
// seamlessly even if their minor OS version differs slightly from the build host.
func resolveActiveProfile(ctx context.Context, runner executor.Runner, cfg *config.Config, explicitName string, preferDiscovered bool) (*config.ProfileConfig, error) {
	sys, sysErr := detect.Current(ctx, runner)

	if preferDiscovered {
		repos, err := config.DiscoverRepos(cfg)
		if err != nil {
			return nil, err
		}
		if explicitName != "" {
			for _, r := range repos {
				if r.Name == explicitName {
					return config.BuildProfileForBackend(cfg, r.Name, r.Backend, sys.ID, sys.VersionID, archOf(sys, r.Backend)), nil
				}
			}
			if sysErr == nil {
				return config.BuildProfile(cfg, sys, explicitName)
			}
			return nil, fmt.Errorf("未找到名为 %q 的离线源（可用 repoforge list 查看已有源）", explicitName)
		}
		if len(repos) == 1 {
			r := repos[0]
			return config.BuildProfileForBackend(cfg, r.Name, r.Backend, sys.ID, sys.VersionID, archOf(sys, r.Backend)), nil
		}
		if len(repos) > 1 && sysErr == nil {
			want := config.DefaultRepoName(sys)
			for _, r := range repos {
				if r.Name == want {
					return config.BuildProfileForBackend(cfg, r.Name, r.Backend, sys.ID, sys.VersionID, archOf(sys, r.Backend)), nil
				}
			}
			// Fall back to first repo matching current host backend.
			for _, r := range repos {
				if r.Backend == sys.Backend {
					return config.BuildProfileForBackend(cfg, r.Name, r.Backend, sys.ID, sys.VersionID, archOf(sys, r.Backend)), nil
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
