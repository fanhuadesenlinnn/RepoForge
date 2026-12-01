package deb

import (
	"context"
	"fmt"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/detect"
)

// Check verifies that required DEB tools (apt-get and dpkg-scanpackages) are installed.
func (b *Backend) Check(_ context.Context, profile *config.ProfileConfig) error {
	if _, err := detect.FindAny(b.runner, "apt-get"); err != nil {
		return fmt.Errorf("未找到 apt-get，当前系统可能不是 Debian/Ubuntu 发行版")
	}
	tool := profile.Repository.MetadataTool
	if tool == "" {
		tool = "dpkg-scanpackages"
	}
	if _, err := detect.FindAny(b.runner, tool); err != nil {
		return fmt.Errorf("%s", detect.MissingToolHint("dpkg-scanpackages", "deb"))
	}
	return nil
}
