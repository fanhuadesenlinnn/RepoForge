package cmd

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
)

func TestGenerateClientConfigs(t *testing.T) {
	home := t.TempDir()
	cfg := config.Default(home)

	// Prepare one RPM and one DEB repository under repos/.
	rpmDir := filepath.Join(cfg.Paths.RepoDir, "kylin-v10-x86_64", "repodata")
	if err := os.MkdirAll(rpmDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rpmDir, "repomd.xml"), []byte("<repomd/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	debDir := filepath.Join(cfg.Paths.RepoDir, "debian-12-amd64")
	if err := os.MkdirAll(debDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(debDir, "Packages.gz"), []byte("gz"), 0o644); err != nil {
		t.Fatal(err)
	}

	generated, err := generateClientConfigs(cfg, executor.New(false), "http://192.168.1.10:8080")
	if err != nil {
		t.Fatalf("generateClientConfigs() error = %v", err)
	}
	if len(generated) != 2 {
		t.Fatalf("len(generated) = %d, want 2", len(generated))
	}

	rpmFile := filepath.Join(home, "client", "repoforge-kylin-v10-x86_64.repo")
	rpmData, err := os.ReadFile(rpmFile)
	if err != nil {
		t.Fatalf("read %s: %v", rpmFile, err)
	}
	if !strings.Contains(string(rpmData), "baseurl=http://192.168.1.10:8080/kylin-v10-x86_64") {
		t.Fatalf("unexpected rpm client config:\n%s", rpmData)
	}

	debFile := filepath.Join(home, "client", "repoforge-debian-12-amd64.list")
	debData, err := os.ReadFile(debFile)
	if err != nil {
		t.Fatalf("read %s: %v", debFile, err)
	}
	if !strings.Contains(string(debData), "deb [trusted=yes] http://192.168.1.10:8080/debian-12-amd64 ./") {
		t.Fatalf("unexpected deb client config:\n%s", debData)
	}
}
