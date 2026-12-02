package cmd

import (
	"fmt"

	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/snapshot"
	"github.com/spf13/cobra"
)

func newSnapshotCommand() *cobra.Command {
	var outputPath string

	command := &cobra.Command{
		Use:     "snapshot",
		GroupID: groupOffline,
		Short:   "在离线机导出已装软件快照，供联网机精准制作升级源",
		Long: `在离线机器上导出当前系统的发行版、架构及全部已安装软件包清单（JSON，通常仅几十 KB）。
将该文件复制到联网机器后，执行：
  repoforge make --upgrade --from-snapshot host.snap
即可在不维护同构在线机的情况下，为目标离线机精准制作升级离线源。`,
		Example: `  repoforge snapshot -o host.snap`,
		Args:    noArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			runner := executor.New(false)
			snap, err := snapshot.Capture(command.Context(), runner)
			if err != nil {
				return err
			}
			if err := snapshot.Save(outputPath, snap); err != nil {
				return err
			}
			fmt.Fprintf(command.OutOrStdout(), "系统快照导出完成！\n  文件位置: %s\n  系统信息: %s %s (%s, %s)\n  已装包数: %d 个\n",
				outputPath, snap.OS, snap.Version, snap.Arch, snap.Backend, len(snap.Packages))
			return nil
		},
	}
	command.Flags().StringVarP(&outputPath, "output", "o", "repoforge-snapshot.json", "快照输出文件路径")
	return command
}
