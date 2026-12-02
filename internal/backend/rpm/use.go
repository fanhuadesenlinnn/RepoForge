package rpm

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/detect"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/fileutil"
	"github.com/fanhuadesenlinnn/RepoForge/internal/render"
	"github.com/fanhuadesenlinnn/RepoForge/templates"
)

type repoTemplateData struct {
	RepoID   string
	RepoName string
	BaseURL  string
}

const rpmBackupDirName = ".repoforge-backup"

// EnableLocalRepo writes the RPM file:// repository file and refreshes its cache.
// When only is true, other .repo files in the same directory are backed up into
// .repoforge-backup/ so `dnf install <pkg>` works offline without extra flags.
func (b *Backend) EnableLocalRepo(ctx context.Context, _ *config.Config, profile *config.ProfileConfig, only bool) error {
	if err := b.VerifyRepo(profile); err != nil {
		return err
	}
	if only {
		if err := backupOtherRPMRepos(profile.LocalRepo.RepoFile); err != nil {
			return err
		}
	}
	raw, err := templates.Read("rpm-local.repo.tpl")
	if err != nil {
		return err
	}
	content, err := render.Text(string(raw), repoTemplateData{
		RepoID:   profile.LocalRepo.RepoID,
		RepoName: profile.LocalRepo.RepoName,
		BaseURL:  profile.LocalRepo.BaseURL,
	})
	if err != nil {
		return err
	}
	if err := fileutil.WriteFile(profile.LocalRepo.RepoFile, content, 0o644, true); err != nil {
		return err
	}
	if !profile.LocalRepo.MakecacheAfterEnable {
		return nil
	}
	manager, err := detect.FindAny(b.runner, "dnf", "yum")
	if err != nil {
		return err
	}
	_, err = b.runner.Run(ctx, executor.Command{
		Name: manager,
		Args: []string{
			"makecache",
			"--disablerepo=*",
			"--enablerepo=" + profile.LocalRepo.RepoID,
		},
		Timeout: 30 * time.Minute,
	})
	if err != nil {
		return fmt.Errorf("刷新 RPM 本机源缓存失败: %w", err)
	}
	return nil
}

// DisableLocalRepo disables or deletes the managed RPM local repository file
// and restores any system .repo files previously backed up by `--only`.
func (b *Backend) DisableLocalRepo(_ context.Context, _ *config.Config, profile *config.ProfileConfig, remove bool) error {
	if err := restoreBackedUpRPMRepos(profile.LocalRepo.RepoFile); err != nil {
		return err
	}
	path := profile.LocalRepo.RepoFile
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("读取 RPM 本机源配置 %s 失败: %w", path, err)
	}
	if remove {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("删除 RPM 本机源配置 %s 失败: %w", path, err)
		}
		return nil
	}
	disabled := strings.ReplaceAll(string(data), "enabled=1", "enabled=0")
	return fileutil.WriteFile(path, []byte(disabled), 0o644, true)
}

// GenerateClientRepo writes a LAN HTTP .repo configuration file for clients.
func (b *Backend) GenerateClientRepo(_ *config.Config, profile *config.ProfileConfig, publicURL string) error {
	raw, err := templates.Read("rpm-client.repo.tpl")
	if err != nil {
		return err
	}
	content, err := render.Text(string(raw), repoTemplateData{
		RepoID:   profile.ClientRepo.RepoID,
		RepoName: profile.ClientRepo.RepoName,
		BaseURL:  strings.ReplaceAll(profile.ClientRepo.BaseURL, "${server.public_url}", strings.TrimRight(publicURL, "/")),
	})
	if err != nil {
		return err
	}
	return fileutil.WriteFile(profile.ClientRepo.Output, content, 0o644, true)
}

func backupOtherRPMRepos(managedRepoFile string) error {
	reposDir := filepath.Dir(managedRepoFile)
	managedBase := filepath.Base(managedRepoFile)
	backupDir := filepath.Join(reposDir, rpmBackupDirName)

	entries, err := os.ReadDir(reposDir)
	if err != nil {
		return fmt.Errorf("读取 %s 失败: %w", reposDir, err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".repo") || e.Name() == managedBase {
			continue
		}
		if err := fileutil.EnsureDir(backupDir, 0o755); err != nil {
			return err
		}
		src := filepath.Join(reposDir, e.Name())
		dst := filepath.Join(backupDir, e.Name())
		if err := os.Rename(src, dst); err != nil {
			return fmt.Errorf("备份系统源 %s 失败: %w", src, err)
		}
	}
	return nil
}

func restoreBackedUpRPMRepos(managedRepoFile string) error {
	reposDir := filepath.Dir(managedRepoFile)
	backupDir := filepath.Join(reposDir, rpmBackupDirName)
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
		dst := filepath.Join(reposDir, e.Name())
		if err := os.Rename(src, dst); err != nil {
			return fmt.Errorf("还原系统源 %s 失败: %w", dst, err)
		}
	}
	_ = os.Remove(backupDir)
	return nil
}
