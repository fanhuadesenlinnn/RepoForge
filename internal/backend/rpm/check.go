package rpm

import (
	"context"
	"fmt"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/detect"
)

// Check verifies that required RPM tools (dnf/yum and createrepo_c) are installed.
func (b *Backend) Check(_ context.Context, profile *config.ProfileConfig) error {
	if _, err := detect.FindAny(b.runner, "dnf", "yum"); err != nil {
		return fmt.Errorf("未找到 dnf 或 yum，当前系统可能不是 RPM 发行版")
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
