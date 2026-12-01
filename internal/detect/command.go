package detect

import (
	"fmt"
	"strings"

	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
)

// FindAny returns the first available command name from candidates.
func FindAny(runner executor.Runner, candidates ...string) (string, error) {
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if _, err := runner.LookPath(candidate); err == nil {
			return candidate, nil
		}
	}
	return "", fmt.Errorf("未找到所需命令（需要以下任一工具: %s）", strings.Join(candidates, ", "))
}

// MissingToolHint returns a clear, actionable installation hint when a required
// system tool is missing.
func MissingToolHint(tool, backend string) string {
	switch tool {
	case "createrepo_c", "createrepo":
		return "缺少 createrepo_c，请先安装: sudo dnf install -y createrepo_c（或 sudo yum install -y createrepo_c）"
	case "dpkg-scanpackages":
		return "缺少 dpkg-scanpackages，请先安装: sudo apt-get update && sudo apt-get install -y dpkg-dev"
	case "dpkg-deb":
		return "缺少 dpkg-deb，请确认当前系统为 Debian/Ubuntu 且已安装 dpkg"
	}
	if backend == "rpm" {
		return fmt.Sprintf("缺少 %s，请使用 dnf/yum 安装后重试", tool)
	}
	if backend == "deb" {
		return fmt.Sprintf("缺少 %s，请使用 apt-get 安装后重试", tool)
	}
	return fmt.Sprintf("缺少所需工具 %s", tool)
}
