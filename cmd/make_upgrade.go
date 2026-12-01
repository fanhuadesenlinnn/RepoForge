package cmd

import (
	"fmt"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/home"
	"github.com/spf13/cobra"
)

func newMakeUpgradeCommand() *cobra.Command {
	var repoName string

	command := &cobra.Command{
		Use:     "make-upgrade",
		GroupID: groupOnline,
		Short:   "下载当前系统可升级包，生成系统升级离线源",
		Long: `根据当前系统已安装的软件包状态，调用 dnf/yum 或 apt-get 的 upgrade --downloadonly
下载全部可升级的软件包，并生成离线软件源索引。

提示：请使用与离线目标机相同发行版、版本、架构且已装包尽量一致的在线机器制作。`,
		Example: `  repoforge make-upgrade
  repoforge make-upgrade --name kylin-upgrade-2026`,
		Args: noArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			homeDir, err := home.Detect(true)
			if err != nil {
				return err
			}
			cfg, err := config.Load(homeDir)
			if err != nil {
				return err
			}
			runner := executor.New(false)
			profile, err := resolveActiveProfile(command.Context(), runner, cfg, repoName, false)
			if err != nil {
				return err
			}
			b, err := backendFor(profile.Backend, runner)
			if err != nil {
				return err
			}

			fmt.Fprintf(command.OutOrStdout(), "开始制作系统升级离线源 [%s] (%s)\n  输出目录: %s\n\n",
				profile.Profile, profile.Backend, profile.Repository.PackageDir)

			if err := b.MakeUpgrade(command.Context(), cfg, profile); err != nil {
				return err
			}

			pkgs, _ := b.ListPackages(command.Context(), profile)
			var totalSize int64
			for _, p := range pkgs {
				totalSize += p.Size
			}

			upgradeCmd := "sudo dnf upgrade --disablerepo=\"*\" --enablerepo=\"repoforge-local\""
			if profile.Backend == "deb" {
				upgradeCmd = "sudo apt-get upgrade"
			}
			fmt.Fprintf(command.OutOrStdout(), `
系统升级离线源制作完成！
  仓库名称: %s
  包含包数: %d 个（总计 %s）
  输出位置: %s

下一步（复制到离线机器后执行）:
  sudo repoforge use
  %s
`, profile.Profile, len(pkgs), formatBytes(totalSize), profile.Repository.PackageDir, upgradeCmd)
			return nil
		},
	}
	command.Flags().StringVar(&repoName, "name", "", "自定义升级源名称（默认自动按当前系统与架构命名）")
	return command
}
