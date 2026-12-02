package cmd

import (
	"fmt"

	"github.com/fanhuadesenlinnn/RepoForge/internal/export"
	"github.com/fanhuadesenlinnn/RepoForge/internal/home"
	"github.com/spf13/cobra"
)

func newExportCommand() *cobra.Command {
	var outputPath string
	var repoFilter string
	var sinceManifest string
	var manifestOut string

	command := &cobra.Command{
		Use:     "export",
		GroupID: groupOnline,
		Short:   "瘦身打包离线源（自动排除缓存，支持 --since 增量差量导出）",
		Long: `将 bin/、config/、client/ 与 repos/ 打包为可直接复制到离线机器的 .tar.gz 归档，
自动排除 cache/ 与 logs/ 等临时文件。

支持增量差量导出：
  第 1 次：repoforge export -o full.tar.gz --manifest v1.json
  第 2 次：repoforge export -o delta.tar.gz --since v1.json --manifest v2.json
第 2 次归档只会包含新增或变更的软件包以及最新仓库索引，传输体积大幅缩小。`,
		Example: `  repoforge export -o offline-repo.tar.gz
  repoforge export -o rocky9.tar.gz --repo rocky-9/x86_64
  repoforge export -o delta.tar.gz --since prev.json --manifest next.json`,
		Args: noArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			homeDir, err := home.Detect(false)
			if err != nil {
				return err
			}
			res, err := export.Run(export.Options{
				HomeDir:       homeDir,
				OutputPath:    outputPath,
				RepoFilter:    repoFilter,
				SinceManifest: sinceManifest,
				ManifestOut:   manifestOut,
			})
			if err != nil {
				return err
			}
			out := command.OutOrStdout()
			fmt.Fprintf(out, "离线源打包完成！\n  归档文件: %s (%s)\n  包含文件: %d 个\n",
				res.OutputPath, formatBytes(res.ArchiveSize), res.IncludedFiles)
			if res.SkippedFiles > 0 {
				fmt.Fprintf(out, "  增量跳过: %d 个已存在且未变更的软件包\n", res.SkippedFiles)
			}
			if res.ManifestPath != "" {
				fmt.Fprintf(out, "  导出清单: %s（下次可通过 --since 制作差量包）\n", res.ManifestPath)
			}
			return nil
		},
	}

	command.Flags().StringVarP(&outputPath, "output", "o", "repoforge-offline.tar.gz", "输出归档文件路径")
	command.Flags().StringVar(&repoFilter, "repo", "", "仅导出指定仓库或架构（如 rocky-9 或 rocky-9/x86_64）")
	command.Flags().StringVar(&sinceManifest, "since", "", "上次导出的 manifest.json，仅打包新增或变更的软件包")
	command.Flags().StringVar(&manifestOut, "manifest", "", "输出本次导出的 manifest.json 供下次差量导出使用")
	return command
}
