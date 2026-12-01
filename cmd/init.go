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
		Short:   "初始化目录并生成示例配置",
		Long: `在当前目录或 RepoForge 安装目录下创建运行目录，并生成 2 个极简示例配置：
  - config/packages.yaml   要打包的软件列表
  - config/config.yaml     服务端口与可选制作参数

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
配置文件:
  - %s   （填写要打包的软件名）
  - %s   （端口等可选项，默认即可）

下一步:
  1. 直接制作指定软件:   repoforge make vim curl
  2. 或编辑软件包列表后: repoforge make
  3. 或制作系统升级源:   repoforge make-upgrade
`, homeDir,
				filepath.Join(homeDir, "config", "packages.yaml"),
				filepath.Join(homeDir, "config", "config.yaml"))
			return nil
		},
	}
	command.Flags().BoolVar(&force, "force", false, "覆盖默认配置文件（不会删除已有软件包）")
	return command
}
