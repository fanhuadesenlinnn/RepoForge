package cmd

import (
	"fmt"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/container"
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
		Short:   "检查系统环境、跨平台工具与离线源完整性",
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
			fmt.Fprintf(out, "缓存目录: %s（与分发目录隔离）\n", cfg.Paths.CacheDir)

			sys, sysErr := detect.Current(command.Context(), runner)
			if sysErr != nil {
				fmt.Fprintf(out, "当前系统: 探测失败 (%v)\n", sysErr)
			} else {
				fmt.Fprintf(out, "当前系统: %s (%s, %s, backend=%s)\n",
					sys.PrettyName, sys.ID, sys.RawArch, sys.Backend)
				profile, err := config.BuildProfile(cfg, sys, "")
				if err != nil {
					fmt.Fprintf(out, "本机原生工具: [不可用] %v\n", err)
				} else if b, err := backendFor(profile.Backend, runner); err == nil {
					if err := b.Check(command.Context(), profile); err != nil {
						fmt.Fprintf(out, "本机原生工具: [缺少依赖] %v\n", err)
					} else {
						fmt.Fprintln(out, "本机原生工具: [OK] 包管理器与索引能力齐全")
					}
				}
			}

			if rt, err := container.FindRuntime(runner); err == nil {
				fmt.Fprintf(out, "容器引擎: [OK] %s（支持 --target 跨系统/跨架构制作）\n", rt)
			} else {
				fmt.Fprintln(out, "容器引擎: [未安装] 未检测到 docker/podman（仍可使用本机原生或自定义上游直连）")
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
				profile := config.BuildProfileForBackend(cfg, r.Name, r.Backend, "", "", r.Arch)
				state := "OK"
				if err := b.VerifyRepo(profile); err != nil {
					state = "索引缺失"
				}
				cnt, sz, _ := b.CountPackages(profile)
				fmt.Fprintf(out, "  - %-26s (%s)  [%s]  %d 包 (%s)  %s\n",
					r.Name, r.Backend, state, cnt, formatBytes(sz), r.PackageDir)
			}

			fmt.Fprintf(out, "HTTP 服务: %s（监听 %s）\n",
				server.NewManager(runner).Status(command.Context(), cfg), cfg.Server.Listen)
			return nil
		},
	}
}
