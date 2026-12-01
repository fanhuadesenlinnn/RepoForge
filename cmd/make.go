package cmd

import (
	"fmt"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/home"
	"github.com/spf13/cobra"
)

func newMakeCommand() *cobra.Command {
	var repoName string
	var fromDirs []string
	var weakDeps bool

	command := &cobra.Command{
		Use:     "make [packages...]",
		GroupID: groupOnline,
		Short:   "下载指定软件及全部依赖，生成离线软件源",
		Long: `使用本机包管理器（dnf/yum 或 apt-get）下载指定软件及其完整依赖，
并在本地生成可直接用于离线安装的软件源索引（createrepo_c / dpkg-scanpackages）。

软件包来源（可组合使用）：
  1. 命令行直接传入：repoforge make vim curl
  2. 未传参数时自动读取 config/packages.yaml 中的 packages 列表
  3. 已有本地包目录：通过 --from-dir 或 config.yaml 中的 make.package_dirs 补齐缺失依赖`,
		Example: `  repoforge make vim curl                 # 直接制作指定软件
  repoforge make                          # 按 config/packages.yaml 制作
  repoforge make --from-dir ./my-rpms     # 将已有 rpm/deb 拷入并自动补齐依赖
  repoforge make nginx --name web-offline # 自定义输出仓库名称`,
		Args: cobra.ArbitraryArgs,
		RunE: func(command *cobra.Command, args []string) error {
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
			if len(fromDirs) > 0 {
				profile.Input.PackageDirs = append(profile.Input.PackageDirs, fromDirs...)
			}
			if command.Flags().Changed("weak-deps") {
				profile.Online.IncludeWeakDeps = weakDeps
				profile.Online.IncludeRecommends = weakDeps
			}

			packages := args
			if len(packages) == 0 && len(profile.Input.PackageDirs) == 0 {
				pc, err := config.LoadPackages(homeDir)
				if err != nil {
					return err
				}
				packages = pc.ForProfile(profile.Profile)
			}

			b, err := backendFor(profile.Backend, runner)
			if err != nil {
				return err
			}

			fmt.Fprintf(command.OutOrStdout(), "开始制作离线源 [%s] (%s)\n", profile.Profile, profile.Backend)
			if len(packages) > 0 {
				fmt.Fprintf(command.OutOrStdout(), "  软件包: %v\n", packages)
			}
			if len(profile.Input.PackageDirs) > 0 {
				fmt.Fprintf(command.OutOrStdout(), "  本地包目录: %v\n", profile.Input.PackageDirs)
			}
			fmt.Fprintf(command.OutOrStdout(), "  输出目录: %s\n\n", profile.Repository.PackageDir)

			if err := b.Make(command.Context(), cfg, profile, packages); err != nil {
				return err
			}

			pkgs, _ := b.ListPackages(command.Context(), profile)
			var totalSize int64
			for _, p := range pkgs {
				totalSize += p.Size
			}

			fmt.Fprintf(command.OutOrStdout(), `
离线源制作完成！
  仓库名称: %s
  包含包数: %d 个（总计 %s）
  输出位置: %s

下一步（复制到离线机器后执行）:
  - 仅本机使用:       sudo repoforge use
  - 局域网多机共享:   sudo repoforge server enable
`, profile.Profile, len(pkgs), formatBytes(totalSize), profile.Repository.PackageDir)
			return nil
		},
	}
	command.Flags().StringVar(&repoName, "name", "", "自定义离线源名称（默认自动按当前系统与架构命名）")
	command.Flags().StringSliceVar(&fromDirs, "from-dir", nil, "已有本地 rpm/deb 包目录（可重复指定），自动拷入并补齐依赖")
	command.Flags().BoolVar(&weakDeps, "weak-deps", false, "同时下载弱依赖/推荐依赖")
	return command
}
