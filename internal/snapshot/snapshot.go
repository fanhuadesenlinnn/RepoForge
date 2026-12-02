// Package snapshot captures and loads installed package snapshots from offline
// hosts so an online machine can build tailored upgrade repositories.
package snapshot

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/fanhuadesenlinnn/RepoForge/internal/detect"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
	"github.com/fanhuadesenlinnn/RepoForge/internal/fileutil"
)

// InstalledPackage describes one package installed on a host.
type InstalledPackage struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Arch    string `json:"arch,omitempty"`
}

// Snapshot is a portable JSON snapshot of a host's OS and installed packages.
type Snapshot struct {
	OS        string             `json:"os"`
	Version   string             `json:"version"`
	Arch      string             `json:"arch"`
	Backend   string             `json:"backend"`
	CreatedAt string             `json:"created_at"`
	Packages  []InstalledPackage `json:"packages"`
}

// Capture inspects the current Linux host and returns its installed package snapshot.
func Capture(ctx context.Context, runner executor.Runner) (*Snapshot, error) {
	sys, err := detect.Current(ctx, runner)
	if err != nil {
		return nil, err
	}
	snap := &Snapshot{
		OS:        sys.ID,
		Version:   sys.VersionID,
		Backend:   sys.Backend,
		CreatedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if sys.Backend == "deb" {
		snap.Arch = sys.DEBArch
	} else {
		snap.Arch = sys.RPMArch
	}

	switch sys.Backend {
	case "rpm":
		res, err := runner.Run(ctx, executor.Command{
			Name:    "rpm",
			Args:    []string{"-qa", "--qf", "%{NAME}\t%{VERSION}-%{RELEASE}\t%{ARCH}\n"},
			Timeout: 2 * time.Minute,
		})
		if err != nil {
			return nil, fmt.Errorf("导出已安装 RPM 列表失败: %w", err)
		}
		snap.Packages = parseTabLines(res.Stdout)
	case "deb":
		res, err := runner.Run(ctx, executor.Command{
			Name:    "dpkg-query",
			Args:    []string{"-W", "-f=${Package}\t${Version}\t${Architecture}\n"},
			Timeout: 2 * time.Minute,
		})
		if err != nil {
			return nil, fmt.Errorf("导出已安装 DEB 列表失败: %w", err)
		}
		snap.Packages = parseTabLines(res.Stdout)
	default:
		return nil, fmt.Errorf("当前系统不支持导出快照（仅支持 RPM / DEB 系统）")
	}

	sort.Slice(snap.Packages, func(i, j int) bool {
		if snap.Packages[i].Name != snap.Packages[j].Name {
			return snap.Packages[i].Name < snap.Packages[j].Name
		}
		return snap.Packages[i].Arch < snap.Packages[j].Arch
	})
	return snap, nil
}

func parseTabLines(raw string) []InstalledPackage {
	var out []InstalledPackage
	scanner := bufio.NewScanner(strings.NewReader(raw))
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		parts := strings.Split(line, "\t")
		if len(parts) < 2 || strings.TrimSpace(parts[0]) == "" {
			continue
		}
		pkg := InstalledPackage{
			Name:    strings.TrimSpace(parts[0]),
			Version: strings.TrimSpace(parts[1]),
		}
		if len(parts) >= 3 {
			pkg.Arch = strings.TrimSpace(parts[2])
		}
		out = append(out, pkg)
	}
	return out
}

// Save writes a Snapshot to disk as formatted JSON.
func Save(path string, snap *Snapshot) error {
	data, err := json.MarshalIndent(snap, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return fileutil.WriteFile(path, data, 0o644, true)
}

// Load reads a Snapshot JSON file from disk.
func Load(path string) (*Snapshot, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取快照文件 %s 失败: %w", path, err)
	}
	var snap Snapshot
	if err := json.Unmarshal(data, &snap); err != nil {
		return nil, fmt.Errorf("解析快照文件 %s 失败: %w", path, err)
	}
	return &snap, nil
}

// PackageNames returns the deduplicated list of package names in the snapshot.
func (s *Snapshot) PackageNames() []string {
	if s == nil {
		return nil
	}
	seen := make(map[string]struct{}, len(s.Packages))
	out := make([]string, 0, len(s.Packages))
	for _, p := range s.Packages {
		if p.Name == "" || p.Name == "gpg-pubkey" {
			continue
		}
		if _, ok := seen[p.Name]; ok {
			continue
		}
		seen[p.Name] = struct{}{}
		out = append(out, p.Name)
	}
	return out
}
