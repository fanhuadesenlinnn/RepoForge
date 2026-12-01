package deb

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/fileutil"
	"github.com/fanhuadesenlinnn/RepoForge/internal/render"
	"github.com/fanhuadesenlinnn/RepoForge/templates"
)

type listTemplateData struct {
	BaseURL string
	Suite   string
}

// EnableLocalRepo writes the DEB file: source list and runs apt-get update.
func (b *Backend) EnableLocalRepo(ctx context.Context, _ *config.Config, profile *config.ProfileConfig) error {
	if err := b.VerifyRepo(profile); err != nil {
		return err
	}
	raw, err := templates.Read("deb-local.list.tpl")
	if err != nil {
		return err
	}
	content, err := render.Text(string(raw), listTemplateData{
		BaseURL: profile.LocalRepo.BaseURL,
		Suite:   profile.LocalRepo.Suite,
	})
	if err != nil {
		return err
	}
	if err := fileutil.WriteFile(profile.LocalRepo.RepoFile, content, 0o644, true); err != nil {
		return err
	}
	_ = os.Remove(profile.LocalRepo.RepoFile + ".disabled")
	if !profile.LocalRepo.UpdateAfterEnable {
		return nil
	}
	if _, err := b.runner.Run(ctx, executor.Command{
		Name:    "apt-get",
		Args:    []string{"update"},
		Timeout: time.Hour,
	}); err != nil {
		return fmt.Errorf("刷新 DEB 本机源缓存失败: %w", err)
	}
	return nil
}

// DisableLocalRepo disables or removes the managed DEB local repository file.
func (b *Backend) DisableLocalRepo(_ context.Context, _ *config.Config, profile *config.ProfileConfig, remove bool) error {
	path := profile.LocalRepo.RepoFile
	disabled := path + ".disabled"
	if remove {
		for _, managed := range []string{path, disabled} {
			if err := os.Remove(managed); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("删除 DEB 本机源配置 %s 失败: %w", managed, err)
			}
		}
		return nil
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("检查 DEB 本机源配置 %s 失败: %w", path, err)
	}
	_ = os.Remove(disabled)
	if err := os.Rename(path, disabled); err != nil {
		return fmt.Errorf("禁用 DEB 本机源配置 %s 失败: %w", path, err)
	}
	return nil
}

// GenerateClientRepo writes a LAN HTTP .list configuration file for clients.
func (b *Backend) GenerateClientRepo(_ *config.Config, profile *config.ProfileConfig, publicURL string) error {
	raw, err := templates.Read("deb-client.list.tpl")
	if err != nil {
		return err
	}
	content, err := render.Text(string(raw), listTemplateData{
		BaseURL: strings.ReplaceAll(profile.ClientRepo.BaseURL, "${server.public_url}", strings.TrimRight(publicURL, "/")),
		Suite:   profile.ClientRepo.Suite,
	})
	if err != nil {
		return err
	}
	return fileutil.WriteFile(profile.ClientRepo.Output, content, 0o644, true)
}
