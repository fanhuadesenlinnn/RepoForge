package cmd

import (
	"fmt"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/home"
	"github.com/fanhuadesenlinnn/RepoForge/internal/privilege"
	"github.com/spf13/cobra"
)

func newUseCommand() *cobra.Command {
	var repoName string
	var disable bool
	var remove bool

	command := &cobra.Command{
		Use:     "use",
		GroupID: groupOffline,
		Short:   "在本机启用或禁用 file:// 离线软件源（需 root）",
		Long: `在离线机器上写入本机 file:// 软件源配置并刷新缓存，不修改系统其他已有源文件。
禁用或删除时仅处理 RepoForge 自己创建的配置文件。`,
		Example: `  sudo repoforge use                    # 启用本机离线源
  sudo repoforge use --disable          # 禁用本机离线源
  sudo repoforge use --disable --remove # 禁用并删除配置文件`,
		Args: noArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			if remove && !disable {
				return fmt.Errorf("--remove 必须与 --disable 一起使用")
			}
			homeDir, err := home.Detect(false)
			if err != nil {
				return err
			}
			cfg, err := config.Load(homeDir)
			if err != nil {
				return err
			}
			if err := privilege.RequireRoot("repoforge use 需要写入系统软件源目录", "sudo repoforge use"); err != nil {
				return err
			}

			runner := executor.New(false)
			profile, err := resolveActiveProfile(command.Context(), runner, cfg, repoName, true)
			if err != nil {
				return err
			}
			b, err := backendFor(profile.Backend, runner)
			if err != nil {
				return err
			}

			if disable {
				if err := b.DisableLocalRepo(command.Context(), cfg, profile, remove); err != nil {
					return err
				}
				if remove {
					fmt.Fprintf(command.OutOrStdout(), "已删除本机离线源配置: %s\n", profile.LocalRepo.RepoFile)
				} else {
					fmt.Fprintf(command.OutOrStdout(), "已禁用本机离线源配置: %s\n", profile.LocalRepo.RepoFile)
				}
				return nil
			}

			if err := b.EnableLocalRepo(command.Context(), cfg, profile); err != nil {
				return err
			}

			installHint := fmt.Sprintf(`sudo dnf install --disablerepo="*" --enablerepo="%s" <软件包名>`, profile.LocalRepo.RepoID)
			if profile.Backend == "deb" {
				installHint = "sudo apt-get install <软件包名>"
			}
			fmt.Fprintf(command.OutOrStdout(), `已启用本机离线源 [%s]！
  配置文件: %s
  源目录:   %s

现在可以直接离线安装软件:
  %s
`, profile.Profile, profile.LocalRepo.RepoFile, profile.Repository.PackageDir, installHint)
			return nil
		},
	}
	command.Flags().StringVar(&repoName, "name", "", "指定要启用的离线源名称（默认自动选择）")
	command.Flags().BoolVar(&disable, "disable", false, "禁用本机离线源")
	command.Flags().BoolVar(&remove, "remove", false, "与 --disable 配合，彻底删除配置文件")
	return command
}
