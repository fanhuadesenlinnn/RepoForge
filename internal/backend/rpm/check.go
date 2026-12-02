package rpm

import (
	"context"
	"fmt"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/detect"
)

// Check verifies that required RPM tools are installed for the requested mode.
func (b *Backend) Check(_ context.Context, profile *config.ProfileConfig) error {
	// Pure Go mirror mode with explicit upstream_repos doesn't need dnf/yum.
	needPkgMgr := !(len(profile.Online.UpstreamRepos) > 0 && (profile.Sync == config.SyncNewest || profile.Sync == config.SyncAll) && len(profile.Packages) == 0)
	if needPkgMgr {
		if _, err := detect.FindAny(b.runner, "dnf", "yum"); err != nil {
			return fmt.Errorf("未找到 dnf 或 yum（可在当前系统安装 dnf，或使用 --target rockylinux:9 容器模式）")
		}
	}
	tool := profile.Repository.MetadataTool
	if tool == "" {
		tool = "createrepo_c"
	}
	if _, err := detect.FindAny(b.runner, tool, "createrepo_c", "createrepo"); err != nil {
		return fmt.Errorf("%s", detect.MissingToolHint("createrepo_c", "rpm"))
	}
	return nil
}
