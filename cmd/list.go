package cmd

import (
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/home"
	"github.com/spf13/cobra"
)

func newListCommand() *cobra.Command {
	var repoName string

	command := &cobra.Command{
		Use:     "list",
		GroupID: groupInspect,
		Short:   "列出本地所有系统与架构离线源中的软件包",
		Example: `  repoforge list
  repoforge list --name rocky-9
  repoforge list --name rocky-9/aarch64`,
		Args: noArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			homeDir, err := home.Detect(false)
			if err != nil {
				return err
			}
			cfg, err := config.Load(homeDir)
			if err != nil {
				return err
			}
			repos, err := config.DiscoverRepos(cfg)
			if err != nil {
				return err
			}
			if repoName != "" {
				want := strings.Trim(repoName, "/")
				var filtered []config.DiscoveredRepo
				for _, r := range repos {
					if r.Name == want || r.RepoName == want {
						filtered = append(filtered, r)
					}
				}
				repos = filtered
			}
			if len(repos) == 0 {
				fmt.Fprintln(command.OutOrStdout(), "暂无已制作的离线源（请先运行 repoforge make）。")
				return nil
			}

			runner := executor.New(false)
			for i, r := range repos {
				if i > 0 {
					fmt.Fprintln(command.OutOrStdout())
				}
				b, err := backendFor(r.Backend, runner)
				if err != nil {
					continue
				}
				profile := config.BuildProfileForBackend(cfg, r.Name, r.Backend, "", "", r.Arch)
				pkgs, err := b.ListPackages(command.Context(), profile)
				if err != nil {
					return err
				}
				var totalSize int64
				for _, p := range pkgs {
					totalSize += p.Size
				}
				fmt.Fprintf(command.OutOrStdout(), "仓库: %s (%s)  共 %d 个包  总计 %s\n目录: %s\n",
					r.Name, r.Backend, len(pkgs), formatBytes(totalSize), r.PackageDir)
				if len(pkgs) == 0 {
					continue
				}
				tw := tabwriter.NewWriter(command.OutOrStdout(), 0, 4, 2, ' ', 0)
				fmt.Fprintln(tw, "NAME\tVERSION\tARCH\tSIZE\tFILE")
				for _, p := range pkgs {
					fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", p.Name, p.Version, p.Arch, formatBytes(p.Size), p.File)
				}
				_ = tw.Flush()
			}
			return nil
		},
	}
	command.Flags().StringVar(&repoName, "name", "", "只列出指定离线源的软件包（支持 rocky-9 或 rocky-9/x86_64）")
	return command
}
