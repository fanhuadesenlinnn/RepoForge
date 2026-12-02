package container

import (
	"strings"
	"testing"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
)

func TestBuildRunArgsAndScripts(t *testing.T) {
	cfg := config.Default(t.TempDir())
	p := config.BuildProfileForBackend(cfg, "rocky-9/aarch64", "rpm", "", "", "aarch64")
	p.Target.ContainerImage = "rockylinux:9"
	p.Sync = config.SyncNewest

	script := buildContainerScript(p, []string{"vim"}, nil)
	args := BuildRunArgs(p, script)

	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "--platform linux/arm64") {
		t.Fatalf("expected --platform linux/arm64 in args: %v", args)
	}
	if !strings.Contains(script, "reposync --newest-only") {
		t.Fatalf("expected reposync --newest-only in script:\n%s", script)
	}
	if !strings.Contains(script, "createrepo_c") {
		t.Fatalf("expected createrepo_c in script:\n%s", script)
	}
}
