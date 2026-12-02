package deb

import (
	"context"
	"fmt"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/detect"
)

// Check verifies that required DEB tools are available for the requested mode.
// Metadata indexing is handled by RepoForge's built-in pure Go concurrent
// indexer, so dpkg-scanpackages is no longer required.
func (b *Backend) Check(_ context.Context, profile *config.ProfileConfig) error {
	// Pure Go mirror mode with explicit upstream_repos doesn't need apt-get.
	needAPT := !((profile.Sync == config.SyncNewest || profile.Sync == config.SyncAll) && len(profile.Packages) == 0)
	if needAPT {
		if _, err := detect.FindAny(b.runner, "apt-get"); err != nil {
			return fmt.Errorf("未找到 apt-get（可在当前系统安装 apt，或使用 --target debian:12 容器模式）")
		}
	}
	return nil
}
