package cmd

import (
	"fmt"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/detect"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/home"
	"github.com/fanhuadesenlinnn/RepoForge/internal/server"
	"github.com/spf13/cobra"
)

func newCheckCommand() *cobra.Command {
	return &cobra.Command{
		Use:     "check",
		GroupID: groupInspect,
		Short:   "检查系统环境、依赖工具与离线源状态",
		Example: `  repoforge check`,
		Args:    noArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			homeDir, err := home.Detect(false)
			if err != nil {
				return err
			}
			cfg, err := config.Load(homeDir)
			if err != nil {
				return err
			}
			runner := executor.New(false)
			out := command.OutOrStdout()

			fmt.Fprintf(out, "工作目录: %s\n", homeDir)

			sys, sysErr := detect.Current(command.Context(), runner)
			if sysErr != nil {
				fmt.Fprintf(out, "当前系统: 探测失败 (%v)\n", sysErr)
			} else {
				fmt.Fprintf(out, "当前系统: %s (%s, %s, backend=%s)\n",
					sys.PrettyName, sys.ID, sys.RawArch, sys.Backend)
				profile, err := config.BuildProfile(cfg, sys, "")
				if err != nil {
					fmt.Fprintf(out, "工具检查: [WARN] %v\n", err)
				} else if b, err := backendFor(profile.Backend, runner); err == nil {
					if err := b.Check(command.Context(), profile); err != nil {
						fmt.Fprintf(out, "工具检查: [缺少依赖] %v\n", err)
					} else {
						fmt.Fprintln(out, "工具检查: [OK] 包管理器与索引工具齐全")
					}
				}
			}

			repos, err := config.DiscoverRepos(cfg)
			if err != nil {
				return err
			}
			fmt.Fprintf(out, "已有离线源: %d 个\n", len(repos))
			for _, r := range repos {
				b, err := backendFor(r.Backend, runner)
				if err != nil {
					continue
				}
				profile := config.BuildProfileForBackend(cfg, r.Name, r.Backend, "", "", "")
				state := "OK"
				if err := b.VerifyRepo(profile); err != nil {
					state = "索引缺失"
				}
				fmt.Fprintf(out, "  - %-24s (%s)  [%s]  %s\n", r.Name, r.Backend, state, r.PackageDir)
			}

			fmt.Fprintf(out, "HTTP 服务: %s（监听 %s）\n",
				server.NewManager(runner).Status(command.Context(), cfg), cfg.Server.Listen)
			return nil
		},
	}
}
