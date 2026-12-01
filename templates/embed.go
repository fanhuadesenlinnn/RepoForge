// Package templates embeds default configuration and repository templates.
package templates

import "embed"

//go:embed config.yaml packages.yaml repoforge-server.service.tpl rpm-local.repo.tpl rpm-client.repo.tpl deb-local.list.tpl deb-client.list.tpl
var fs embed.FS

// Asset describes an embedded file written during `repoforge init`.
type Asset struct {
	Source      string
	Destination string
	Mode        uint32
}

// Assets returns the minimal set of user-facing config files initialized on disk.
func Assets() []Asset {
	return []Asset{
		{Source: "config.yaml", Destination: "config/config.yaml", Mode: 0o644},
		{Source: "packages.yaml", Destination: "config/packages.yaml", Mode: 0o644},
	}
}

// Read returns an embedded file's contents.
func Read(name string) ([]byte, error) {
	return fs.ReadFile(name)
}

// ReadSystemdService returns the embedded systemd service template.
func ReadSystemdService() ([]byte, error) {
	return fs.ReadFile("repoforge-server.service.tpl")
}
