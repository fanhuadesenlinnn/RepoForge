// Package config defines the unified RepoForge configuration and multi-system,
// multi-architecture repository expansion.
package config

import (
	"fmt"
	"strings"

	"gopkg.in/yaml.v3"
)

// SyncMode controls how packages are collected for a repository.
type SyncMode string

const (
	SyncNone    SyncMode = "none"    // Only specified packages and/or local files/dirs
	SyncUpgrade SyncMode = "upgrade" // Upgradable packages for current host or snapshot
	SyncNewest  SyncMode = "newest"  // Latest version of every package in upstream repos
	SyncAll     SyncMode = "all"     // All versions of every package in upstream repos
)

// NormalizeSyncMode validates and normalizes a sync mode string.
func NormalizeSyncMode(raw string, upgradeFlag bool) (SyncMode, error) {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		if upgradeFlag {
			return SyncUpgrade, nil
		}
		return SyncNone, nil
	}
	switch SyncMode(v) {
	case SyncNone, SyncUpgrade, SyncNewest, SyncAll:
		return SyncMode(v), nil
	default:
		return "", fmt.Errorf("不支持的同步模式 %q（可选: none, upgrade, newest, all）", raw)
	}
}

// StringOrSlice accepts either a single YAML string or a YAML sequence of strings.
type StringOrSlice []string

// UnmarshalYAML implements yaml.Unmarshaler for StringOrSlice.
func (s *StringOrSlice) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		var single string
		if err := value.Decode(&single); err != nil {
			return err
		}
		single = strings.TrimSpace(single)
		if single != "" {
			*s = []string{single}
		} else {
			*s = nil
		}
		return nil
	case yaml.SequenceNode:
		var list []string
		if err := value.Decode(&list); err != nil {
			return err
		}
		var out []string
		for _, item := range list {
			item = strings.TrimSpace(item)
			if item != "" {
				out = append(out, item)
			}
		}
		*s = out
		return nil
	default:
		return fmt.Errorf("期望字符串或字符串列表，实际为 YAML 类型 %d", value.Kind)
	}
}

// Config is the single user-facing RepoForge configuration (config/config.yaml).
// All fields have sensible defaults so RepoForge works even without `init`.
type Config struct {
	Paths    PathsConfig    `yaml:"paths,omitempty"`
	Server   ServerConfig   `yaml:"server"`
	Defaults DefaultsConfig `yaml:"defaults,omitempty"`
	Make     MakeConfig     `yaml:"make,omitempty"`
	Repos    []RepoSpec     `yaml:"repos,omitempty"`
}

// PathsConfig holds derived runtime directories.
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

// DefaultsConfig holds global defaults inherited by `make` and every `repos` entry.
type DefaultsConfig struct {
	IncludeWeakDeps   bool     `yaml:"include_weak_deps,omitempty"`
	KeepOld           bool     `yaml:"keep_old,omitempty"`
	ParallelDownloads int      `yaml:"parallel_downloads,omitempty"`
	Recursive         bool     `yaml:"recursive,omitempty"`
	Exclude           []string `yaml:"exclude,omitempty"`
	NoGPGCheck        bool     `yaml:"no_gpg_check,omitempty"`
}

// MakeConfig defines how a repository (or multi-arch repository family) is built.
// It is used both as top-level `make:` and as each element of `repos:`.
type MakeConfig struct {
	Name              string        `yaml:"name,omitempty"`
	Backend           string        `yaml:"backend,omitempty"`            // "rpm" or "deb"
	Arch              StringOrSlice `yaml:"arch,omitempty"`               // single arch or list, e.g. [x86_64, aarch64]
	Releasever        string        `yaml:"releasever,omitempty"`         // RPM $releasever
	Target            string        `yaml:"target,omitempty"`             // optional container image, e.g. rockylinux:9
	Sync              string        `yaml:"sync,omitempty"`               // none | upgrade | newest | all
	Upgrade           bool          `yaml:"upgrade,omitempty"`            // shorthand for sync: upgrade
	FullUpgrade       bool          `yaml:"full_upgrade,omitempty"`       // DEB dist-upgrade / full-upgrade
	Packages          []string      `yaml:"packages,omitempty"`           // mixed: pkg names, local .rpm/.deb files, dirs
	PackageDirs       []string      `yaml:"package_dirs,omitempty"`       // legacy compat (merged into Packages)
	Recursive         *bool         `yaml:"recursive,omitempty"`          // scan local dirs recursively
	IncludeWeakDeps   *bool         `yaml:"include_weak_deps,omitempty"`  // RPM weak deps / DEB recommends
	KeepOld           *bool         `yaml:"keep_old,omitempty"`           // keep older package versions instead of pruning
	ParallelDownloads int           `yaml:"parallel_downloads,omitempty"` // concurrent download count
	Exclude           []string      `yaml:"exclude,omitempty"`            // glob patterns to exclude, e.g. *-debuginfo
	UpstreamRepos     []string      `yaml:"upstream_repos,omitempty"`     // custom repo URLs, .repo/.list files, or dirs
	EnableRepos       []string      `yaml:"enable_repos,omitempty"`       // host RPM --enablerepo
	DisableRepos      []string      `yaml:"disable_repos,omitempty"`      // host RPM --disablerepo
	NoGPGCheck        *bool         `yaml:"no_gpg_check,omitempty"`       // skip GPG check for custom upstream repos
}

// RepoSpec is one repository entry in `repos:`.
type RepoSpec = MakeConfig

// PackagesConfig is kept for backward compatibility with legacy config/packages.yaml.
type PackagesConfig struct {
	Packages []string                  `yaml:"packages"`
	Profiles map[string]PackageProfile `yaml:"profiles,omitempty"`
}

// PackageProfile holds per-profile package lists (legacy format).
type PackageProfile struct {
	Packages []string `yaml:"packages"`
}

// ProfileConfig is the resolved runtime build/use specification for one concrete
// repository directory (e.g. repos/rocky-9/x86_64).
type ProfileConfig struct {
	Profile    string // unique path-like ID, e.g. "rocky-9/x86_64" or legacy "rocky-9-x86_64"
	RepoName   string // logical repo/OS name, e.g. "rocky-9"
	Backend    string // "rpm" or "deb"
	Target     TargetConfig
	Online     OnlineConfig
	Repository RepositoryConfig
	LocalRepo  LocalRepoConfig
	ClientRepo ClientRepoConfig
	Input      InputConfig
	Sync       SyncMode
	Packages   []string // resolved package specs (mixed names/files/dirs)
}

// TargetConfig describes the target OS, architecture, and optional container image.
type TargetConfig struct {
	OS             string
	Version        string
	Arch           string // normalized for backend: x86_64/aarch64 (rpm) or amd64/arm64 (deb)
	ContainerImage string // optional docker/podman image, e.g. "rockylinux:9"
}

// OnlineConfig controls package manager and mirror invocations during make.
type OnlineConfig struct {
	Releasever                 string
	UpstreamRepos              []string
	EnableRepos                []string
	DisableRepos               []string
	IncludeWeakDeps            bool
	KeepOld                    bool
	FullUpgrade                bool
	RefreshMetadata            bool
	NoGPGCheck                 bool
	ParallelDownloads          int
	Exclude                    []string
	SnapshotFile               string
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
	CreaterepoCache  string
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

// InputConfig describes local package inputs imported during make.
type InputConfig struct {
	PackageDirs  []string
	PackageFiles []string
	Recursive    bool
}

// DiscoveredRepo describes an already-built offline repository under repos/.
type DiscoveredRepo struct {
	Name       string // e.g. "rocky-9/x86_64" or legacy "rocky-9-x86_64"
	RepoName   string // e.g. "rocky-9"
	Arch       string // e.g. "x86_64", "aarch64", "amd64", "arm64", or ""
	Backend    string // "rpm" or "deb"
	PackageDir string // absolute path on disk
	URLPath    string // relative HTTP path, e.g. "rocky-9/x86_64"
}
