package cmd

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/home"
	"github.com/fanhuadesenlinnn/RepoForge/internal/privilege"
	"github.com/fanhuadesenlinnn/RepoForge/internal/server"
	"github.com/spf13/cobra"
)

func newServerCommand() *cobra.Command {
	command := &cobra.Command{
		Use:     "server",
		GroupID: groupOffline,
		Short:   "启停局域网只读 HTTP 多源托管服务",
		Long: `单个进程同时托管 repos/ 下的所有系统、所有格式（RPM + DEB）与所有架构软件源。
内置首页总览与 /setup.sh 一行命令自动接入（自动识别客户端系统与架构），并同步生成静态 .repo / .list 客户端配置。`,
		Example: `  repoforge server start        # 前台启动多源 HTTP 服务
  sudo repoforge server enable  # 安装并启动 systemd 常驻服务
  repoforge server status       # 查看服务状态与局域网接入方式`,
	}
	command.AddCommand(
		newServerStartCommand(),
		newServerEnableCommand(),
		newServerStopCommand(),
		newServerDisableCommand(),
		newServerStatusCommand(),
	)
	return command
}

func newServerStartCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "start",
		Short: "前台启动只读 HTTP 多源服务",
		Args:  noArgs,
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
			publicURL, _, urlErr := server.ResolvePublicURL(cfg.Server)
			if urlErr == nil {
				generated, _ := generateClientConfigs(cfg, runner, publicURL)
				printServerGuide(command.OutOrStdout(), cfg, publicURL, generated)
			} else {
				fmt.Fprintf(command.OutOrStdout(), "启动只读 HTTP 软件源服务: http://%s\n目录: %s\n", cfg.Server.Listen, cfg.Server.Root)
			}

			ctx, stop := signal.NotifyContext(command.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			return server.Serve(ctx, cfg.Server.Listen, cfg.Server.Root, cfg.Server.DirectoryListing)
		},
	}
}

func newServerEnableCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "enable",
		Short: "安装并启动 systemd 常驻 HTTP 多源服务（需 root）",
		Args:  noArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			homeDir, err := home.Detect(false)
			if err != nil {
				return err
			}
			cfg, err := config.Load(homeDir)
			if err != nil {
				return err
			}
			if err := privilege.RequireRoot("repoforge server enable 需要安装 systemd 服务", "sudo repoforge server enable"); err != nil {
				return err
			}
			executable, err := os.Executable()
			if err != nil {
				return fmt.Errorf("定位 repoforge 可执行文件失败: %w", err)
			}
			executable, _ = filepath.Abs(executable)

			runner := executor.New(false)
			if err := server.NewManager(runner).Enable(command.Context(), cfg, executable); err != nil {
				return err
			}
			publicURL, _, urlErr := server.ResolvePublicURL(cfg.Server)
			fmt.Fprintf(command.OutOrStdout(), "已安装并启动 systemd 服务: %s\n", cfg.Server.Systemd.ServiceName)
			if urlErr == nil {
				generated, _ := generateClientConfigs(cfg, runner, publicURL)
				printServerGuide(command.OutOrStdout(), cfg, publicURL, generated)
			}
			return nil
		},
	}
}

func newServerStopCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "stop",
		Short: "停止 systemd HTTP 服务（需 root）",
		Args:  noArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			homeDir, err := home.Detect(false)
			if err != nil {
				return err
			}
			cfg, err := config.Load(homeDir)
			if err != nil {
				return err
			}
			if err := privilege.RequireRoot("repoforge server stop 需要管理 systemd 服务", "sudo repoforge server stop"); err != nil {
				return err
			}
			if err := server.NewManager(executor.New(false)).Stop(command.Context(), cfg); err != nil {
				return err
			}
			fmt.Fprintf(command.OutOrStdout(), "已停止服务: %s\n", cfg.Server.Systemd.ServiceName)
			return nil
		},
	}
}

func newServerDisableCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "disable",
		Short: "禁用并删除 systemd HTTP 服务（需 root）",
		Args:  noArgs,
		RunE: func(command *cobra.Command, _ []string) error {
			homeDir, err := home.Detect(false)
			if err != nil {
				return err
			}
			cfg, err := config.Load(homeDir)
			if err != nil {
				return err
			}
			if err := privilege.RequireRoot("repoforge server disable 需要管理 systemd 服务", "sudo repoforge server disable"); err != nil {
				return err
			}
			if err := server.NewManager(executor.New(false)).Disable(command.Context(), cfg); err != nil {
				return err
			}
			fmt.Fprintf(command.OutOrStdout(), "已禁用并删除服务: %s\n", cfg.Server.Systemd.ServiceName)
			return nil
		},
	}
}

func newServerStatusCommand() *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "查看 HTTP 多源服务状态、局域网地址与托管的离线源",
		Args:  noArgs,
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
			status := server.NewManager(runner).Status(context.Background(), cfg)
			publicURL, _, urlErr := server.ResolvePublicURL(cfg.Server)

			fmt.Fprintf(command.OutOrStdout(), "服务名称: %s\n", cfg.Server.Systemd.ServiceName)
			fmt.Fprintf(command.OutOrStdout(), "服务状态: %s\n", status)
			fmt.Fprintf(command.OutOrStdout(), "监听地址: %s\n", cfg.Server.Listen)
			fmt.Fprintf(command.OutOrStdout(), "源根目录: %s\n", cfg.Server.Root)
			if urlErr == nil {
				base := strings.TrimRight(publicURL, "/")
				fmt.Fprintf(command.OutOrStdout(), "访问地址: %s\n", base)
				fmt.Fprintf(command.OutOrStdout(), "一行接入: curl -fsSL %s/setup.sh | sudo sh\n", base)
			}
			repos, _ := config.DiscoverRepos(cfg)
			if len(repos) == 0 {
				fmt.Fprintln(command.OutOrStdout(), "托管源:   (暂无，请先运行 repoforge make)")
			} else {
				fmt.Fprintf(command.OutOrStdout(), "托管源 (%d 个，单进程同时提供):\n", len(repos))
				for _, r := range repos {
					if urlErr == nil {
						fmt.Fprintf(command.OutOrStdout(), "  - %-26s (%s/%s)  %s/%s\n", r.Name, r.Backend, r.Arch, strings.TrimRight(publicURL, "/"), r.URLPath)
					} else {
						fmt.Fprintf(command.OutOrStdout(), "  - %-26s (%s/%s)\n", r.Name, r.Backend, r.Arch)
					}
				}
			}
			return nil
		},
	}
}

type generatedClient struct {
	Repo    config.DiscoveredRepo
	OutFile string
}

func generateClientConfigs(cfg *config.Config, runner executor.Runner, publicURL string) ([]generatedClient, error) {
	repos, err := config.DiscoverRepos(cfg)
	if err != nil {
		return nil, err
	}
	var out []generatedClient
	for _, r := range repos {
		b, err := backendFor(r.Backend, runner)
		if err != nil {
			continue
		}
		profile := config.BuildProfileForBackend(cfg, r.Name, r.Backend, "", "", r.Arch)
		if err := b.GenerateClientRepo(cfg, profile, publicURL); err != nil {
			return out, err
		}
		out = append(out, generatedClient{Repo: r, OutFile: profile.ClientRepo.Output})
	}
	return out, nil
}

func printServerGuide(w io.Writer, cfg *config.Config, publicURL string, clients []generatedClient) {
	base := strings.TrimRight(publicURL, "/")
	fmt.Fprintf(w, "\n局域网多源 HTTP 服务已就绪:\n  监听地址: %s\n  访问地址: %s\n  源根目录: %s\n",
		cfg.Server.Listen, base, cfg.Server.Root)
	fmt.Fprintf(w, "\n内网客户端一行命令自动接入（自动识别 RPM/DEB 与系统架构）:\n  curl -fsSL %s/setup.sh | sudo sh\n", base)
	if len(clients) == 0 {
		fmt.Fprintln(w, "\n提示: 当前 repos/ 下还没有已制作的离线源，后续新增源无需重启服务即可生效。")
		return
	}
	fmt.Fprintf(w, "\n已托管 %d 个软件源（同时已生成静态客户端配置）:\n", len(clients))
	for _, c := range clients {
		if c.Repo.Backend == "rpm" {
			fmt.Fprintf(w, "  - %-24s (%s) -> %s/%s  [配置: %s]\n", c.Repo.Name, c.Repo.Backend, base, c.Repo.URLPath, c.OutFile)
		} else {
			fmt.Fprintf(w, "  - %-24s (%s) -> %s/%s  [配置: %s]\n", c.Repo.Name, c.Repo.Backend, base, c.Repo.URLPath, c.OutFile)
		}
	}
}
