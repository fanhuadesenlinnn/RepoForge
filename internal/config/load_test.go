package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fanhuadesenlinnn/RepoForge/internal/detect"
)

func TestLoadWithoutInitUsesDefaults(t *testing.T) {
	home := t.TempDir()
	cfg, err := Load(home)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Server.Listen != "0.0.0.0:8080" {
		t.Fatalf("Listen = %q, want 0.0.0.0:8080", cfg.Server.Listen)
	}
	if cfg.Paths.RepoDir != filepath.Join(home, "repos") {
		t.Fatalf("RepoDir = %q", cfg.Paths.RepoDir)
	}
}

func TestLoadPackagesFlatAndLegacy(t *testing.T) {
	home := t.TempDir()
	cfgDir := filepath.Join(home, "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := `
packages:
  - vim
  - curl
profiles:
  rocky-9-x86_64:
    packages:
      - curl
      - wget
`
	if err := os.WriteFile(filepath.Join(cfgDir, "packages.yaml"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	pc, err := LoadPackages(home)
	if err != nil {
		t.Fatalf("LoadPackages() error = %v", err)
	}
	got := pc.ForProfile("rocky-9-x86_64")
	if len(got) != 3 || got[0] != "vim" || got[1] != "curl" || got[2] != "wget" {
		t.Fatalf("ForProfile() = %v, want [vim curl wget]", got)
	}
}

func TestBuildProfileAndDiscoverRepos(t *testing.T) {
	home := t.TempDir()
	cfg := Default(home)
	sys := detect.System{
		OS:      detect.OS{ID: "kylin", VersionID: "V10"},
		RPMArch: "x86_64",
		Backend: "rpm",
	}
	p, err := BuildProfile(cfg, sys, "")
	if err != nil {
		t.Fatalf("BuildProfile() error = %v", err)
	}
	if p.Profile != "kylin-v10-x86_64" {
		t.Fatalf("Profile = %q, want kylin-v10-x86_64", p.Profile)
	}
	if p.LocalRepo.RepoFile != "/etc/yum.repos.d/repoforge-local.repo" {
		t.Fatalf("RepoFile = %q", p.LocalRepo.RepoFile)
	}

	// Simulate built RPM and DEB repos.
	if err := os.MkdirAll(filepath.Join(cfg.Paths.RepoDir, "kylin-v10-x86_64", "repodata"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.Paths.RepoDir, "kylin-v10-x86_64", "repodata", "repomd.xml"), []byte("<repomd/>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cfg.Paths.RepoDir, "debian-12-amd64"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfg.Paths.RepoDir, "debian-12-amd64", "Packages.gz"), []byte("gz"), 0o644); err != nil {
		t.Fatal(err)
	}

	repos, err := DiscoverRepos(cfg)
	if err != nil {
		t.Fatalf("DiscoverRepos() error = %v", err)
	}
	if len(repos) != 2 {
		t.Fatalf("len(repos) = %d, want 2", len(repos))
	}
	if repos[0].Name != "debian-12-amd64" || repos[0].Backend != "deb" {
		t.Fatalf("repos[0] = %+v", repos[0])
	}
	if repos[1].Name != "kylin-v10-x86_64" || repos[1].Backend != "rpm" {
		t.Fatalf("repos[1] = %+v", repos[1])
	}
}
