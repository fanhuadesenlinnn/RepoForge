package config

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/fanhuadesenlinnn/RepoForge/internal/detect"
	"gopkg.in/yaml.v3"
)

// Default returns a ready-to-use Config for home with sensible defaults.
func Default(home string) *Config {
	cfg := &Config{
		Server: ServerConfig{
			Listen:           "0.0.0.0:8080",
			PublicURL:        "auto",
			Readonly:         true,
			DirectoryListing: true,
		},
	}
	applyDefaults(cfg, home)
	return cfg
}

// Load reads config/config.yaml under home. If the file does not exist, it
// returns Default(home) so users can run commands without running `init` first.
func Load(home string) (*Config, error) {
	cfg := Default(home)
	path := filepath.Join(home, "config", "config.yaml")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return cfg, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取配置文件 %s 失败: %w", path, err)
	}
	if err := yaml.Unmarshal(data, cfg); err != nil {
		return nil, fmt.Errorf("解析配置文件 %s 失败: %w", path, err)
	}
	applyDefaults(cfg, home)
	return cfg, nil
}

func applyDefaults(cfg *Config, home string) {
	home = filepath.Clean(home)
	cfg.Paths.HomeDir = home
	if cfg.Paths.ConfigDir == "" {
		cfg.Paths.ConfigDir = filepath.Join(home, "config")
	}
	if cfg.Paths.RepoDir == "" {
		cfg.Paths.RepoDir = filepath.Join(home, "repos")
	}
	if cfg.Paths.CacheDir == "" {
		cfg.Paths.CacheDir = filepath.Join(home, "cache")
	}
	if cfg.Paths.ClientDir == "" {
		cfg.Paths.ClientDir = filepath.Join(home, "client")
	}
	if cfg.Paths.LogDir == "" {
		cfg.Paths.LogDir = filepath.Join(home, "logs")
	}

	if cfg.Server.Listen == "" {
		cfg.Server.Listen = "0.0.0.0:8080"
	}
	if cfg.Server.PublicURL == "" {
		cfg.Server.PublicURL = "auto"
	}
	if cfg.Server.Root == "" {
		cfg.Server.Root = cfg.Paths.RepoDir
	}
	cfg.Server.Readonly = true
	cfg.Server.DirectoryListing = true
	if cfg.Server.Systemd.ServiceName == "" {
		cfg.Server.Systemd.ServiceName = "repoforge-server"
	}
	if cfg.Server.Systemd.ServiceFile == "" {
		cfg.Server.Systemd.ServiceFile = "/etc/systemd/system/" + cfg.Server.Systemd.ServiceName + ".service"
	}
	if cfg.Server.Systemd.Restart == "" {
		cfg.Server.Systemd.Restart = "on-failure"
	}
}

// LoadPackages reads config/packages.yaml under home. If the file does not
// exist, it returns an empty PackagesConfig so CLI package arguments still work.
func LoadPackages(home string) (*PackagesConfig, error) {
	path := filepath.Join(home, "config", "packages.yaml")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return &PackagesConfig{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取软件包列表 %s 失败: %w", path, err)
	}
	var pc PackagesConfig
	if err := yaml.Unmarshal(data, &pc); err != nil {
		return nil, fmt.Errorf("解析软件包列表 %s 失败: %w", path, err)
	}
	return &pc, nil
}

// ForProfile returns the package list for profileName, merging top-level
// `packages:` with any matching legacy `profiles:<name>.packages`.
func (pc *PackagesConfig) ForProfile(profileName string) []string {
	if pc == nil {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	add := func(items []string) {
		for _, item := range items {
			item = strings.TrimSpace(item)
			if item == "" {
				continue
			}
			if _, ok := seen[item]; ok {
				continue
			}
			seen[item] = struct{}{}
			out = append(out, item)
		}
	}
	add(pc.Packages)
	if p, ok := pc.Profiles[profileName]; ok {
		add(p.Packages)
	}
	return out
}

var unsafeNameChars = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)

// DefaultRepoName derives a clean, readable repository name from the current
// Linux host, e.g. "kylin-v10-x86_64", "rocky-9-x86_64", "debian-12-amd64".
func DefaultRepoName(sys detect.System) string {
	id := strings.ToLower(strings.TrimSpace(sys.ID))
	if id == "" {
		id = "linux"
	}
	ver := strings.TrimSpace(sys.VersionID)
	if sys.Backend == "rpm" && strings.Contains(ver, ".") {
		// e.g. Rocky 9.4 -> 9, openEuler 22.03 kept when minor matters, Kylin V10 -> v10
		if id != "openeuler" {
			ver = strings.SplitN(ver, ".", 2)[0]
		}
	}
	ver = strings.ToLower(ver)
	arch := sys.RPMArch
	if sys.Backend == "deb" {
		arch = sys.DEBArch
	}
	if arch == "" {
		arch = sys.RawArch
	}
	parts := []string{id}
	if ver != "" {
		parts = append(parts, ver)
	}
	if arch != "" {
		parts = append(parts, arch)
	}
	name := strings.Join(parts, "-")
	name = unsafeNameChars.ReplaceAllString(name, "-")
	return strings.Trim(name, "-")
}

// BuildProfile builds a ready-to-use ProfileConfig from the detected Linux
// system and global Config. Works on any RPM or DEB distribution without
// requiring a pre-written profile YAML file.
func BuildProfile(cfg *Config, sys detect.System, repoName string) (*ProfileConfig, error) {
	backend := sys.Backend
	if backend != "rpm" && backend != "deb" {
		return nil, fmt.Errorf("未识别到支持的包管理器（仅支持 RPM 的 dnf/yum 或 DEB 的 apt-get）")
	}
	name := strings.TrimSpace(repoName)
	if name == "" {
		name = DefaultRepoName(sys)
	}
	return BuildProfileForBackend(cfg, name, backend, sys.ID, sys.VersionID, archForBackend(sys, backend)), nil
}

// BuildProfileForBackend constructs a ProfileConfig for a known repository name
// and backend (used both during make and when enabling/serving discovered repos).
func BuildProfileForBackend(cfg *Config, name, backend, osID, osVer, arch string) *ProfileConfig {
	profileDir := filepath.Join(cfg.Paths.RepoDir, name)
	p := &ProfileConfig{
		Profile: name,
		Backend: backend,
		Target: TargetConfig{
			OS:      osID,
			Version: osVer,
			Arch:    arch,
		},
		Repository: RepositoryConfig{
			ProfileDir:       profileDir,
			PackageDir:       profileDir,
			CreaterepoUpdate: true,
		},
		Input: InputConfig{
			PackageDirs: append([]string{}, cfg.Make.PackageDirs...),
			Recursive:   cfg.Make.Recursive,
		},
	}

	if backend == "rpm" {
		p.Repository.MetadataTool = "createrepo_c"
		p.Online = OnlineConfig{
			Releasever:                 cfg.Make.Releasever,
			EnableRepos:                append([]string{}, cfg.Make.EnableRepos...),
			DisableRepos:               append([]string{}, cfg.Make.DisableRepos...),
			IncludeWeakDeps:            cfg.Make.IncludeWeakDeps,
			Installroot:                filepath.Join(cfg.Paths.CacheDir, "installroot", name),
			CleanInstallrootBeforeMake: true,
		}
		p.LocalRepo = LocalRepoConfig{
			RepoID:               "repoforge-local",
			RepoName:             "RepoForge Local (" + name + ")",
			RepoFile:             "/etc/yum.repos.d/repoforge-local.repo",
			BaseURL:              "file://" + profileDir,
			MakecacheAfterEnable: true,
		}
		p.ClientRepo = ClientRepoConfig{
			RepoID:   "repoforge-lan",
			RepoName: "RepoForge LAN (" + name + ")",
			Output:   filepath.Join(cfg.Paths.ClientDir, "repoforge-"+name+".repo"),
			BaseURL:  "${server.public_url}/" + name,
		}
	} else {
		aptBase := filepath.Join(cfg.Paths.CacheDir, "apt", name)
		p.Repository.MetadataTool = "dpkg-scanpackages"
		p.Online = OnlineConfig{
			IncludeRecommends:      cfg.Make.IncludeWeakDeps,
			IncludeSuggests:        false,
			APTRoot:                filepath.Join(aptBase, "root"),
			APTCache:               filepath.Join(aptBase, "cache"),
			APTState:               filepath.Join(aptBase, "state"),
			RunAPTUpdateBeforeMake: true,
		}
		p.LocalRepo = LocalRepoConfig{
			RepoID:            "repoforge-local",
			RepoName:          "RepoForge Local (" + name + ")",
			RepoFile:          "/etc/apt/sources.list.d/repoforge-local.list",
			BaseURL:           "file:" + profileDir,
			Suite:             "./",
			UpdateAfterEnable: true,
		}
		p.ClientRepo = ClientRepoConfig{
			RepoID:   "repoforge-lan",
			RepoName: "RepoForge LAN (" + name + ")",
			Output:   filepath.Join(cfg.Paths.ClientDir, "repoforge-"+name+".list"),
			BaseURL:  "${server.public_url}/" + name,
			Suite:    "./",
		}
	}

	return p
}

func archForBackend(sys detect.System, backend string) string {
	if backend == "deb" {
		return sys.DEBArch
	}
	return sys.RPMArch
}

// DiscoverRepos scans cfg.Paths.RepoDir for already-built RPM/DEB repositories.
func DiscoverRepos(cfg *Config) ([]DiscoveredRepo, error) {
	entries, err := os.ReadDir(cfg.Paths.RepoDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("扫描离线源目录 %s 失败: %w", cfg.Paths.RepoDir, err)
	}
	var repos []DiscoveredRepo
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		dir := filepath.Join(cfg.Paths.RepoDir, entry.Name())
		if backend := detectRepoBackend(dir); backend != "" {
			repos = append(repos, DiscoveredRepo{
				Name:       entry.Name(),
				Backend:    backend,
				PackageDir: dir,
			})
		}
	}
	sort.Slice(repos, func(i, j int) bool { return repos[i].Name < repos[j].Name })
	return repos, nil
}

func detectRepoBackend(dir string) string {
	if _, err := os.Stat(filepath.Join(dir, "repodata", "repomd.xml")); err == nil {
		return "rpm"
	}
	if _, err := os.Stat(filepath.Join(dir, "Packages.gz")); err == nil {
		return "deb"
	}
	if _, err := os.Stat(filepath.Join(dir, "Packages")); err == nil {
		return "deb"
	}
	// Also check if directory already contains .rpm or .deb files (partially built).
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		lower := strings.ToLower(e.Name())
		if strings.HasSuffix(lower, ".rpm") {
			return "rpm"
		}
		if strings.HasSuffix(lower, ".deb") {
			return "deb"
		}
	}
	return ""
}
