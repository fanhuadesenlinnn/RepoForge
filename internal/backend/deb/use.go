package deb

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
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

const debBackupDirName = ".repoforge-backup"

// EnableLocalRepo writes the DEB file: source list and refreshes ONLY this
// local source list so offline hosts never hang trying to reach online mirrors.
// When only is true, other APT source files are backed up into .repoforge-backup/.
func (b *Backend) EnableLocalRepo(ctx context.Context, _ *config.Config, profile *config.ProfileConfig, only bool) error {
	if err := b.VerifyRepo(profile); err != nil {
		return err
	}
	if only {
		if err := backupOtherAPTSources(profile.LocalRepo.RepoFile); err != nil {
			return err
		}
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
	// Refresh ONLY our local repo list so offline hosts complete in <1s without
	// timing out on unreachable public mirrors in /etc/apt/sources.list.
	if _, err := b.runner.Run(ctx, executor.Command{
		Name: "apt-get",
		Args: []string{
			"update",
			"-o", "Dir::Etc::sourcelist=" + profile.LocalRepo.RepoFile,
			"-o", "Dir::Etc::sourceparts=-",
			"-o", "APT::Get::List-Cleanup=0",
		},
		Timeout: 10 * time.Minute,
	}); err != nil {
		return fmt.Errorf("刷新 DEB 本机源缓存失败: %w", err)
	}
	return nil
}

// DisableLocalRepo disables or removes the managed DEB local repository file
// and restores any system APT sources previously backed up by `--only`.
func (b *Backend) DisableLocalRepo(_ context.Context, _ *config.Config, profile *config.ProfileConfig, remove bool) error {
	if err := restoreBackedUpAPTSources(profile.LocalRepo.RepoFile); err != nil {
		return err
	}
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

func backupOtherAPTSources(managedListFile string) error {
	listDir := filepath.Dir(managedListFile)
	aptDir := filepath.Dir(listDir)
	managedBase := filepath.Base(managedListFile)
	backupDir := filepath.Join(listDir, debBackupDirName)

	// Backup /etc/apt/sources.list if present and non-empty.
	mainList := filepath.Join(aptDir, "sources.list")
	if info, err := os.Stat(mainList); err == nil && !info.IsDir() {
		if err := fileutil.EnsureDir(backupDir, 0o755); err != nil {
			return err
		}
		if err := os.Rename(mainList, filepath.Join(backupDir, "__main_sources.list")); err != nil {
			return fmt.Errorf("备份 %s 失败: %w", mainList, err)
		}
	}

	entries, err := os.ReadDir(listDir)
	if err != nil {
		return fmt.Errorf("读取 %s 失败: %w", listDir, err)
	}
	for _, e := range entries {
		if e.IsDir() || e.Name() == managedBase {
			continue
		}
		if !strings.HasSuffix(e.Name(), ".list") && !strings.HasSuffix(e.Name(), ".sources") {
			continue
		}
		if err := fileutil.EnsureDir(backupDir, 0o755); err != nil {
			return err
		}
		src := filepath.Join(listDir, e.Name())
		dst := filepath.Join(backupDir, e.Name())
		if err := os.Rename(src, dst); err != nil {
			return fmt.Errorf("备份系统源 %s 失败: %w", src, err)
		}
	}
	return nil
}

func restoreBackedUpAPTSources(managedListFile string) error {
	listDir := filepath.Dir(managedListFile)
	aptDir := filepath.Dir(listDir)
	backupDir := filepath.Join(listDir, debBackupDirName)
	entries, err := os.ReadDir(backupDir)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取备份目录 %s 失败: %w", backupDir, err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		src := filepath.Join(backupDir, e.Name())
		dst := filepath.Join(listDir, e.Name())
		if e.Name() == "__main_sources.list" {
			dst = filepath.Join(aptDir, "sources.list")
		}
		if err := os.Rename(src, dst); err != nil {
			return fmt.Errorf("还原系统源 %s 失败: %w", dst, err)
		}
	}
	_ = os.Remove(backupDir)
	return nil
}
