// Package backend defines the native Linux package manager backend interface.
package backend

import (
	"context"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
)

// PackageInfo represents one package file stored in a local offline repository.
type PackageInfo struct {
	Name    string
	Version string
	Arch    string
	Size    int64
	File    string
}

// Backend builds, verifies, lists, and exposes one repository format.
type Backend interface {
	Name() string
	Check(context.Context, *config.ProfileConfig) error
	Make(context.Context, *config.Config, *config.ProfileConfig, []string) error
	MakeUpgrade(context.Context, *config.Config, *config.ProfileConfig) error
	ListPackages(context.Context, *config.ProfileConfig) ([]PackageInfo, error)
	EnableLocalRepo(context.Context, *config.Config, *config.ProfileConfig) error
	DisableLocalRepo(context.Context, *config.Config, *config.ProfileConfig, bool) error
	GenerateClientRepo(*config.Config, *config.ProfileConfig, string) error
	VerifyRepo(*config.ProfileConfig) error
}
