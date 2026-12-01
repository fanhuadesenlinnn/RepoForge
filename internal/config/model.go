// Package config defines the simplified RepoForge configuration and automatic
// system profile derivation.
package config

// Config is the user-facing RepoForge configuration (config/config.yaml).
// All fields have sensible defaults so RepoForge works even without init.
type Config struct {
	Paths  PathsConfig  `yaml:"paths,omitempty"`
	Server ServerConfig `yaml:"server"`
	Make   MakeConfig   `yaml:"make"`
}

// PathsConfig holds derived runtime directories under RepoForge home.
type PathsConfig struct {
	HomeDir   string `yaml:"home_dir,omitempty"`
	ConfigDir string `yaml:"config_dir,omitempty"`
	RepoDir   string `yaml:"repo_dir,omitempty"`
	CacheDir  string `yaml:"cache_dir,omitempty"`
	ClientDir string `yaml:"client_dir,omitempty"`
	LogDir    string `yaml:"log_dir,omitempty"`
}

// ServerConfig controls the built-in read-only HTTP repository server.
type ServerConfig struct {
	Listen           string        `yaml:"listen"`
	Root             string        `yaml:"root,omitempty"`
	PublicURL        string        `yaml:"public_url"`
	Readonly         bool          `yaml:"readonly,omitempty"`
	DirectoryListing bool          `yaml:"directory_listing,omitempty"`
	Systemd          SystemdConfig `yaml:"systemd,omitempty"`
}

// SystemdConfig controls the optional systemd unit managed by `server enable`.
type SystemdConfig struct {
	ServiceName string `yaml:"service_name,omitempty"`
	ServiceFile string `yaml:"service_file,omitempty"`
	Restart     string `yaml:"restart,omitempty"`
}

// MakeConfig holds optional build preferences for `repoforge make`.
type MakeConfig struct {
	IncludeWeakDeps bool     `yaml:"include_weak_deps"`
	PackageDirs     []string `yaml:"package_dirs"`
	Recursive       bool     `yaml:"recursive"`
	EnableRepos     []string `yaml:"enable_repos,omitempty"`
	DisableRepos    []string `yaml:"disable_repos,omitempty"`
	Releasever      string   `yaml:"releasever,omitempty"`
}

// PackagesConfig is loaded from config/packages.yaml.
// It prefers a flat top-level `packages:` list for minimal cognitive load,
// while also accepting legacy `profiles:<name>.packages` maps.
type PackagesConfig struct {
	Packages []string                  `yaml:"packages"`
	Profiles map[string]PackageProfile `yaml:"profiles,omitempty"`
}

// PackageProfile holds per-profile package lists (legacy v0.3.0 format).
type PackageProfile struct {
	Packages []string `yaml:"packages"`
}

// ProfileConfig is the runtime build/use specification derived automatically
// from the current Linux host and Config.
type ProfileConfig struct {
	Profile    string
	Backend    string // "rpm" or "deb"
	Target     TargetConfig
	Online     OnlineConfig
	Repository RepositoryConfig
	LocalRepo  LocalRepoConfig
	ClientRepo ClientRepoConfig
	Input      InputConfig
}

// TargetConfig describes the target OS and architecture.
type TargetConfig struct {
	OS      string
	Version string
	Arch    string
}

// OnlineConfig controls package manager invocations during make / make-upgrade.
type OnlineConfig struct {
	Releasever                 string
	EnableRepos                []string
	DisableRepos               []string
	IncludeWeakDeps            bool
	Installroot                string
	CleanInstallrootBeforeMake bool
	IncludeRecommends          bool
	IncludeSuggests            bool
	APTRoot                    string
	APTCache                   string
	APTState                   string
	RunAPTUpdateBeforeMake     bool
}

// RepositoryConfig describes the local repository output directory.
type RepositoryConfig struct {
	ProfileDir       string
	PackageDir       string
	MetadataTool     string
	CreaterepoUpdate bool
}

// LocalRepoConfig describes the file:// repo managed by `repoforge use`.
type LocalRepoConfig struct {
	RepoID               string
	RepoName             string
	RepoFile             string
	BaseURL              string
	Suite                string
	MakecacheAfterEnable bool
	UpdateAfterEnable    bool
}

// ClientRepoConfig describes the LAN HTTP repo config generated for other hosts.
type ClientRepoConfig struct {
	RepoID   string
	RepoName string
	Output   string
	BaseURL  string
	Suite    string
}

// InputConfig describes local package directories imported during make.
type InputConfig struct {
	PackageDirs []string
	Recursive   bool
}

// DiscoveredRepo describes an already-built offline repository under repos/.
type DiscoveredRepo struct {
	Name       string
	Backend    string // "rpm" or "deb"
	PackageDir string
}
