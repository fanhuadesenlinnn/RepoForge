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
		Defaults: DefaultsConfig{
			ParallelDownloads: 10,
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
		// Isolate build caches outside the portable RepoForge directory so
		// copying /opt/repoforge to an offline host doesn't carry cache bloat.
		if userCache, err := os.UserCacheDir(); err == nil && userCache != "" {
			cfg.Paths.CacheDir = filepath.Join(userCache, "repoforge")
		} else {
			cfg.Paths.CacheDir = filepath.Join(os.TempDir(), "repoforge-cache")
		}
	}
	if cfg.Paths.ClientDir == "" {
		cfg.Paths.ClientDir = filepath.Join(home, "client")
	}
	if cfg.Paths.LogDir == "" {
		cfg.Paths.LogDir = filepath.Join(home, "logs")
	}

	if cfg.Defaults.ParallelDownloads <= 0 {
		cfg.Defaults.ParallelDownloads = 10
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

// LoadLegacyPackages reads legacy config/packages.yaml if present.
// Returns (nil, false, nil) when the legacy file does not exist.
func LoadLegacyPackages(home string) (*PackagesConfig, bool, error) {
	path := filepath.Join(home, "config", "packages.yaml")
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, false, nil
	}
	if err != nil {
		return nil, true, fmt.Errorf("读取旧版软件包列表 %s 失败: %w", path, err)
	}
	var pc PackagesConfig
	if err := yaml.Unmarshal(data, &pc); err != nil {
		return nil, true, fmt.Errorf("解析旧版软件包列表 %s 失败: %w", path, err)
	}
	return &pc, true, nil
}

// LoadPackages reads config/packages.yaml under home (kept for backward compatibility).
func LoadPackages(home string) (*PackagesConfig, error) {
	pc, exists, err := LoadLegacyPackages(home)
	if err != nil {
		return nil, err
	}
	if !exists {
		return &PackagesConfig{}, nil
	}
	return pc, nil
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

// SanitizeName cleans a repository name segment.
func SanitizeName(name string) string {
	name = strings.TrimSpace(name)
	name = unsafeNameChars.ReplaceAllString(name, "-")
	return strings.Trim(name, "-")
}

// NormalizeArchForBackend normalizes common architecture aliases for the given backend.
// RPM uses x86_64 / aarch64; DEB uses amd64 / arm64.
func NormalizeArchForBackend(arch, backend string) string {
	a := strings.ToLower(strings.TrimSpace(arch))
	switch a {
	case "x86_64", "amd64", "x64":
		if backend == "deb" {
			return "amd64"
		}
		return "x86_64"
	case "aarch64", "arm64":
		if backend == "deb" {
			return "arm64"
		}
		return "aarch64"
	default:
		return a
	}
}

// DockerPlatformForArch maps an architecture string to a Docker/Podman --platform value.
func DockerPlatformForArch(arch string) string {
	switch strings.ToLower(strings.TrimSpace(arch)) {
	case "x86_64", "amd64", "x64":
		return "linux/amd64"
	case "aarch64", "arm64":
		return "linux/arm64"
	default:
		return ""
	}
}

// InferBackendFromImage guesses "rpm" or "deb" from a container image name.
func InferBackendFromImage(image string) string {
	lower := strings.ToLower(image)
	for _, kw := range []string{"debian", "ubuntu", "kali", "uos", "deepin", "mint"} {
		if strings.Contains(lower, kw) {
			return "deb"
		}
	}
	for _, kw := range []string{"rocky", "centos", "almalinux", "alma", "rhel", "fedora", "kylin", "openeuler", "anolis", "opencloudos", "oraclelinux"} {
		if strings.Contains(lower, kw) {
			return "rpm"
		}
	}
	return ""
}

// DefaultRepoBaseName derives a clean OS/version repository name (without arch),
// e.g. "kylin-v10", "rocky-9", "debian-12".
func DefaultRepoBaseName(sys detect.System) string {
	id := strings.ToLower(strings.TrimSpace(sys.ID))
	if id == "" {
		id = "linux"
	}
	ver := strings.TrimSpace(sys.VersionID)
	if sys.Backend == "rpm" && strings.Contains(ver, ".") {
		if id != "openeuler" {
			ver = strings.SplitN(ver, ".", 2)[0]
		}
	}
	ver = strings.ToLower(ver)
	parts := []string{id}
	if ver != "" {
		parts = append(parts, ver)
	}
	return SanitizeName(strings.Join(parts, "-"))
}

// DefaultRepoName derives a repository identifier from the current Linux host.
// It uses the multi-arch path format "<os>-<ver>/<arch>", e.g. "rocky-9/x86_64".
func DefaultRepoName(sys detect.System) string {
	base := DefaultRepoBaseName(sys)
	arch := archForBackend(sys, sys.Backend)
	if arch != "" {
		return base + "/" + arch
	}
	return base
}

// ExpandRepoURL substitutes $arch, ${arch}, $basearch, ${basearch},
// $releasever, ${releasever} in an upstream repository URL or APT source line.
func ExpandRepoURL(raw, arch, releasever string) string {
	r := strings.NewReplacer(
		"${arch}", arch,
		"$arch", arch,
		"${basearch}", arch,
		"$basearch", arch,
		"${releasever}", releasever,
		"$releasever", releasever,
	)
	return r.Replace(raw)
}

// BuildProfile builds a ready-to-use ProfileConfig from the detected Linux
// system and global Config for single-repo usage.
func BuildProfile(cfg *Config, sys detect.System, repoName string) (*ProfileConfig, error) {
	spec := cfg.Make
	if strings.TrimSpace(repoName) != "" {
		spec.Name = strings.TrimSpace(repoName)
	}
	profiles, err := ExpandSpec(cfg, spec, sys)
	if err != nil {
		return nil, err
	}
	return profiles[0], nil
}

// ExpandAllRepos expands either cfg.Repos (if configured) or cfg.Make into
// concrete per-architecture ProfileConfig targets.
func ExpandAllRepos(cfg *Config, sys detect.System) ([]*ProfileConfig, error) {
	specs := cfg.Repos
	if len(specs) == 0 {
		specs = []RepoSpec{cfg.Make}
	}
	var all []*ProfileConfig
	for _, spec := range specs {
		expanded, err := ExpandSpec(cfg, spec, sys)
		if err != nil {
			return nil, err
		}
		all = append(all, expanded...)
	}
	return all, nil
}

// ExpandSpec expands one RepoSpec (which may have multiple architectures) into
// concrete ProfileConfig instances, each with its own repos/<name>/<arch> directory.
func ExpandSpec(cfg *Config, spec RepoSpec, sys detect.System) ([]*ProfileConfig, error) {
	backend := strings.ToLower(strings.TrimSpace(spec.Backend))
	if backend == "" && spec.Target != "" {
		backend = InferBackendFromImage(spec.Target)
	}
	if backend == "" {
		backend = sys.Backend
	}
	if backend != "rpm" && backend != "deb" {
		return nil, fmt.Errorf("未识别到支持的包管理器（请在 config.yaml 中指定 backend: rpm/deb，或指定 target 容器镜像）")
	}

	syncMode, err := NormalizeSyncMode(spec.Sync, spec.Upgrade)
	if err != nil {
		return nil, err
	}

	arches := []string(spec.Arch)
	if len(arches) == 0 {
		hostArch := archForBackend(sys, backend)
		if hostArch != "" {
			arches = []string{hostArch}
		} else {
			arches = []string{""}
		}
	}

	baseName := strings.TrimSpace(spec.Name)
	if baseName == "" {
		if spec.Target != "" {
			baseName = SanitizeName(strings.ReplaceAll(strings.ReplaceAll(spec.Target, "/", "-"), ":", "-"))
		} else {
			baseName = DefaultRepoBaseName(sys)
		}
	}

	// Merge global defaults with per-spec overrides.
	includeWeak := cfg.Defaults.IncludeWeakDeps
	if spec.IncludeWeakDeps != nil {
		includeWeak = *spec.IncludeWeakDeps
	}
	keepOld := cfg.Defaults.KeepOld
	if spec.KeepOld != nil {
		keepOld = *spec.KeepOld
	}
	recursive := cfg.Defaults.Recursive
	if spec.Recursive != nil {
		recursive = *spec.Recursive
	}
	noGPGCheck := cfg.Defaults.NoGPGCheck
	if spec.NoGPGCheck != nil {
		noGPGCheck = *spec.NoGPGCheck
	}
	parallel := spec.ParallelDownloads
	if parallel <= 0 {
		parallel = cfg.Defaults.ParallelDownloads
	}
	if parallel <= 0 {
		parallel = 10
	}
	excludes := append([]string{}, cfg.Defaults.Exclude...)
	excludes = append(excludes, spec.Exclude...)

	// Merge legacy package_dirs into unified packages slice.
	mergedPkgs := make([]string, 0, len(spec.Packages)+len(spec.PackageDirs))
	mergedPkgs = append(mergedPkgs, spec.Packages...)
	mergedPkgs = append(mergedPkgs, spec.PackageDirs...)

	var out []*ProfileConfig
	for _, rawArch := range arches {
		arch := NormalizeArchForBackend(rawArch, backend)
		profileID := baseName
		if arch != "" && !strings.Contains(baseName, "/") {
			profileID = baseName + "/" + arch
		}
		p := BuildProfileForBackend(cfg, profileID, backend, sys.ID, sys.VersionID, arch)
		p.Target.ContainerImage = strings.TrimSpace(spec.Target)
		p.Sync = syncMode
		p.Packages = append([]string{}, mergedPkgs...)
		p.Input.Recursive = recursive
		p.Online.Releasever = strings.TrimSpace(spec.Releasever)
		p.Online.IncludeWeakDeps = includeWeak
		p.Online.IncludeRecommends = includeWeak
		p.Online.KeepOld = keepOld
		p.Online.FullUpgrade = spec.FullUpgrade
		p.Online.NoGPGCheck = noGPGCheck
		p.Online.ParallelDownloads = parallel
		p.Online.Exclude = append([]string{}, excludes...)
		p.Online.EnableRepos = append([]string{}, spec.EnableRepos...)
		p.Online.DisableRepos = append([]string{}, spec.DisableRepos...)
		if len(spec.UpstreamRepos) > 0 {
			expanded := make([]string, 0, len(spec.UpstreamRepos))
			for _, u := range spec.UpstreamRepos {
				expanded = append(expanded, ExpandRepoURL(strings.TrimSpace(u), arch, p.Online.Releasever))
			}
			p.Online.UpstreamRepos = expanded
		}
		out = append(out, p)
	}
	return out, nil
}

// BuildProfileForBackend constructs a ProfileConfig for a known repository
// identifier (either "<repo>/<arch>" or legacy "<repo>") and backend.
func BuildProfileForBackend(cfg *Config, profileID, backend, osID, osVer, arch string) *ProfileConfig {
	profileID = strings.Trim(filepath.ToSlash(profileID), "/")
	repoName := profileID
	if parts := strings.SplitN(profileID, "/", 2); len(parts) == 2 {
		repoName = parts[0]
		if arch == "" {
			arch = parts[1]
		}
	}

	profileDir := filepath.Join(cfg.Paths.RepoDir, filepath.FromSlash(profileID))
	cacheKey := SanitizeName(strings.ReplaceAll(profileID, "/", "-"))
	clientFileBase := "repoforge-" + cacheKey

	p := &ProfileConfig{
		Profile:  profileID,
		RepoName: repoName,
		Backend:  backend,
		Target: TargetConfig{
			OS:      osID,
			Version: osVer,
			Arch:    arch,
		},
		Repository: RepositoryConfig{
			ProfileDir:       profileDir,
			PackageDir:       profileDir,
			CreaterepoUpdate: true,
			CreaterepoCache:  filepath.Join(cfg.Paths.CacheDir, "createrepo", cacheKey),
		},
		Input: InputConfig{
			Recursive: cfg.Defaults.Recursive,
		},
		Sync: SyncNone,
	}

	if backend == "rpm" {
		p.Repository.MetadataTool = "createrepo_c"
		p.Online = OnlineConfig{
			IncludeWeakDeps:            cfg.Defaults.IncludeWeakDeps,
			KeepOld:                    cfg.Defaults.KeepOld,
			ParallelDownloads:          cfg.Defaults.ParallelDownloads,
			Installroot:                filepath.Join(cfg.Paths.CacheDir, "installroot", cacheKey),
			CleanInstallrootBeforeMake: false, // reuse dnf metadata cache; only rpmdb is reset
		}
		p.LocalRepo = LocalRepoConfig{
			RepoID:               "repoforge-local",
			RepoName:             "RepoForge Local (" + profileID + ")",
			RepoFile:             "/etc/yum.repos.d/repoforge-local.repo",
			BaseURL:              "file://" + profileDir,
			MakecacheAfterEnable: true,
		}
		p.ClientRepo = ClientRepoConfig{
			RepoID:   "repoforge-" + cacheKey,
			RepoName: "RepoForge LAN (" + profileID + ")",
			Output:   filepath.Join(cfg.Paths.ClientDir, clientFileBase+".repo"),
			BaseURL:  "${server.public_url}/" + profileID,
		}
	} else {
		aptBase := filepath.Join(cfg.Paths.CacheDir, "apt", cacheKey)
		p.Repository.MetadataTool = "builtin"
		p.Online = OnlineConfig{
			IncludeWeakDeps:        cfg.Defaults.IncludeWeakDeps,
			IncludeRecommends:      cfg.Defaults.IncludeWeakDeps,
			IncludeSuggests:        false,
			KeepOld:                cfg.Defaults.KeepOld,
			ParallelDownloads:      cfg.Defaults.ParallelDownloads,
			APTRoot:                filepath.Join(aptBase, "root"),
			APTCache:               filepath.Join(aptBase, "cache"),
			APTState:               filepath.Join(aptBase, "state"),
			RunAPTUpdateBeforeMake: true,
		}
		p.LocalRepo = LocalRepoConfig{
			RepoID:            "repoforge-local",
			RepoName:          "RepoForge Local (" + profileID + ")",
			RepoFile:          "/etc/apt/sources.list.d/repoforge-local.list",
			BaseURL:           "file:" + profileDir,
			Suite:             "./",
			UpdateAfterEnable: true,
		}
		p.ClientRepo = ClientRepoConfig{
			RepoID:   "repoforge-" + cacheKey,
			RepoName: "RepoForge LAN (" + profileID + ")",
			Output:   filepath.Join(cfg.Paths.ClientDir, clientFileBase+".list"),
			BaseURL:  "${server.public_url}/" + profileID,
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
// Supports both the 2-level multi-arch layout (repos/<repo>/<arch>) and the
// legacy 1-level layout (repos/<name>).
func DiscoverRepos(cfg *Config) ([]DiscoveredRepo, error) {
	return DiscoverReposInDir(cfg.Paths.RepoDir)
}

// DiscoverReposInDir scans rootDir for built RPM/DEB repositories.
func DiscoverReposInDir(rootDir string) ([]DiscoveredRepo, error) {
	entries, err := os.ReadDir(rootDir)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("扫描离线源目录 %s 失败: %w", rootDir, err)
	}
	var repos []DiscoveredRepo
	for _, entry := range entries {
		if !entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		dir := filepath.Join(rootDir, entry.Name())
		// First check 2-level layout: repos/<name>/<arch>/
		subEntries, subErr := os.ReadDir(dir)
		foundSub := false
		if subErr == nil {
			for _, sub := range subEntries {
				if !sub.IsDir() || strings.HasPrefix(sub.Name(), ".") || sub.Name() == "repodata" || sub.Name() == "partial" {
					continue
				}
				subDir := filepath.Join(dir, sub.Name())
				if backend := detectRepoBackend(subDir); backend != "" {
					rel := entry.Name() + "/" + sub.Name()
					repos = append(repos, DiscoveredRepo{
						Name:       rel,
						RepoName:   entry.Name(),
						Arch:       sub.Name(),
						Backend:    backend,
						PackageDir: subDir,
						URLPath:    rel,
					})
					foundSub = true
				}
			}
		}
		if foundSub {
			continue
		}
		// Fallback to legacy 1-level layout: repos/<name>/
		if backend := detectRepoBackend(dir); backend != "" {
			repos = append(repos, DiscoveredRepo{
				Name:       entry.Name(),
				RepoName:   entry.Name(),
				Arch:       inferArchFromName(entry.Name(), backend),
				Backend:    backend,
				PackageDir: dir,
				URLPath:    entry.Name(),
			})
		}
	}
	sort.Slice(repos, func(i, j int) bool { return repos[i].Name < repos[j].Name })
	return repos, nil
}

func inferArchFromName(name, backend string) string {
	lower := strings.ToLower(name)
	for _, a := range []string{"x86_64", "aarch64", "amd64", "arm64"} {
		if strings.HasSuffix(lower, "-"+a) || strings.HasSuffix(lower, "_"+a) {
			return NormalizeArchForBackend(a, backend)
		}
	}
	return ""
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
