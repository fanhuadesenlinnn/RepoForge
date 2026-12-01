package deb

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/fileutil"
)

// MakeUpgrade downloads DEB packages required to upgrade the current system
// using the host's installed dpkg status, then regenerates Packages indexes.
func (b *Backend) MakeUpgrade(ctx context.Context, _ *config.Config, profile *config.ProfileConfig) error {
	if err := b.Check(ctx, profile); err != nil {
		return err
	}
	for _, dir := range []string{
		profile.Repository.PackageDir,
		filepath.Join(profile.Repository.PackageDir, "partial"),
	} {
		if err := fileutil.EnsureDir(dir, 0o755); err != nil {
			return err
		}
	}
	if _, err := b.runner.Run(ctx, executor.Command{
		Name:        "apt-get",
		Args:        []string{"upgrade", "--download-only", "-y", "-o", "Dir::Cache::archives=" + profile.Repository.PackageDir},
		Timeout:     2 * time.Hour,
		ProgressOut: os.Stdout,
		ProgressErr: os.Stderr,
	}); err != nil {
		return fmt.Errorf("下载当前系统升级所需 DEB 包失败: %w", err)
	}
	return b.generateMetadata(ctx, profile)
}
