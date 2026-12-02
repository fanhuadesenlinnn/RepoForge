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
	if cfg.Defaults.ParallelDownloads != 10 {
		t.Fatalf("ParallelDownloads = %d, want 10", cfg.Defaults.ParallelDownloads)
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
  rocky-9/x86_64:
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
	got := pc.ForProfile("rocky-9/x86_64")
	if len(got) != 3 || got[0] != "vim" || got[1] != "curl" || got[2] != "wget" {
		t.Fatalf("ForProfile() = %v, want [vim curl wget]", got)
	}
}

func TestBuildProfileAndDiscoverReposMultiArchAndLegacy(t *testing.T) {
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
	if p.Profile != "kylin-v10/x86_64" {
		t.Fatalf("Profile = %q, want kylin-v10/x86_64", p.Profile)
	}
	if p.Repository.PackageDir != filepath.Join(cfg.Paths.RepoDir, "kylin-v10", "x86_64") {
		t.Fatalf("PackageDir = %q", p.Repository.PackageDir)
	}
	if p.LocalRepo.RepoFile != "/etc/yum.repos.d/repoforge-local.repo" {
		t.Fatalf("RepoFile = %q", p.LocalRepo.RepoFile)
	}

	// Simulate 2-level multi-arch RPM repos and legacy 1-level DEB repo.
	for _, arch := range []string{"x86_64", "aarch64"} {
		dir := filepath.Join(cfg.Paths.RepoDir, "kylin-v10", arch, "repodata")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "repomd.xml"), []byte("<repomd/>"), 0o644); err != nil {
			t.Fatal(err)
		}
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
	if len(repos) != 3 {
		t.Fatalf("len(repos) = %d, want 3 (%+v)", len(repos), repos)
	}
	if repos[0].Name != "debian-12-amd64" || repos[0].Backend != "deb" || repos[0].Arch != "amd64" {
		t.Fatalf("repos[0] = %+v", repos[0])
	}
	if repos[1].Name != "kylin-v10/aarch64" || repos[1].Backend != "rpm" || repos[1].Arch != "aarch64" {
		t.Fatalf("repos[1] = %+v", repos[1])
	}
	if repos[2].Name != "kylin-v10/x86_64" || repos[2].Backend != "rpm" || repos[2].Arch != "x86_64" {
		t.Fatalf("repos[2] = %+v", repos[2])
	}
}

func TestExpandAllReposMultiSystemMultiArch(t *testing.T) {
	home := t.TempDir()
	cfgDir := filepath.Join(home, "config")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	raw := `
defaults:
  parallel_downloads: 16
  exclude: ["*-debuginfo"]
repos:
  - name: rocky-9
    backend: rpm
    arch: [x86_64, arm64]
    releasever: "9"
    sync: newest
    upstream_repos:
      - https://mirror.example/rocky/$releasever/BaseOS/$arch/os/
  - name: debian-12
    backend: deb
    arch: amd64
    target: debian:12
    packages: [vim, curl]
`
	if err := os.WriteFile(filepath.Join(cfgDir, "config.yaml"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(home)
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	profiles, err := ExpandAllRepos(cfg, detect.System{})
	if err != nil {
		t.Fatalf("ExpandAllRepos() error = %v", err)
	}
	if len(profiles) != 3 {
		t.Fatalf("len(profiles) = %d, want 3", len(profiles))
	}
	if profiles[0].Profile != "rocky-9/x86_64" || profiles[0].Sync != SyncNewest {
		t.Fatalf("profiles[0] = %+v", profiles[0])
	}
	if profiles[0].Online.UpstreamRepos[0] != "https://mirror.example/rocky/9/BaseOS/x86_64/os/" {
		t.Fatalf("expanded URL = %q", profiles[0].Online.UpstreamRepos[0])
	}
	if profiles[1].Profile != "rocky-9/aarch64" || profiles[1].Target.Arch != "aarch64" {
		t.Fatalf("profiles[1] = %+v (arm64 should normalize to aarch64 for rpm)", profiles[1])
	}
	if profiles[2].Profile != "debian-12/amd64" || profiles[2].Target.ContainerImage != "debian:12" {
		t.Fatalf("profiles[2] = %+v", profiles[2])
	}
}
