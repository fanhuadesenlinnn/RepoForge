package cmd

import (
	"fmt"
	"path/filepath"

	"github.com/fanhuadesenlinnn/RepoForge/internal/home"
	"github.com/fanhuadesenlinnn/RepoForge/internal/initialize"
	"github.com/spf13/cobra"
)

func newInitCommand() *cobra.Command {
	var force bool
	command := &cobra.Command{
		Use:     "init",
		GroupID: groupOnline,
		Short:   "初始化目录并生成唯一的 config/config.yaml 配置",
		Long: `在当前目录或 RepoForge 安装目录下创建运行目录，并生成唯一的配置文件：
  - config/config.yaml   统一管理服务端口、单机软件包、多系统/多架构源与同步模式

重复执行不会覆盖已有配置；如需重置默认配置请加 --force（不会删除已有软件包）。`,
		Example: `  repoforge init
  repoforge init --force`,
		Args: noArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			homeDir, err := home.Detect(true)
			if err != nil {
				return err
			}
			if err := initialize.Run(homeDir, force); err != nil {
				return err
			}
			fmt.Fprintf(command.OutOrStdout(), `RepoForge 初始化完成！

工作目录: %s
配置文件: %s

下一步:
  1. 直接制作指定软件/本地目录:  repoforge make vim curl ./my-rpms/
  2. 制作当前系统升级源:         repoforge make --upgrade
  3. 同步源内全部最新包:         repoforge make --sync newest
  4. 按 config.yaml 批量制作:    repoforge make
`, homeDir, filepath.Join(homeDir, "config", "config.yaml"))
			return nil
		},
	}
	command.Flags().BoolVar(&force, "force", false, "覆盖默认配置文件（不会删除已有软件包）")
	return command
}
