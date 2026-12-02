package backend

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// CompareVersions compares two RPM or DEB package version strings (supporting
// optional "epoch:" prefix, "~" pre-release sorting, and numeric segments).
// Returns -1 if a < b, 0 if a == b, 1 if a > b.
func CompareVersions(a, b string) int {
	epochA, restA := splitEpoch(a)
	epochB, restB := splitEpoch(b)
	if epochA != epochB {
		if epochA < epochB {
			return -1
		}
		return 1
	}

	upA, relA := splitRevision(restA)
	upB, relB := splitRevision(restB)
	if cmp := compareVerPart(upA, upB); cmp != 0 {
		return cmp
	}
	return compareVerPart(relA, relB)
}

func splitEpoch(v string) (int, string) {
	if idx := strings.IndexByte(v, ':'); idx > 0 {
		if n, err := strconv.Atoi(v[:idx]); err == nil {
			return n, v[idx+1:]
		}
	}
	return 0, v
}

func splitRevision(v string) (string, string) {
	if idx := strings.LastIndexByte(v, '-'); idx >= 0 {
		return v[:idx], v[idx+1:]
	}
	return v, ""
}

func compareVerPart(a, b string) int {
	i, j := 0, 0
	for i < len(a) || j < len(b) {
		// Handle tilde (~) which sorts before everything including end-of-string.
		aTilde := i < len(a) && a[i] == '~'
		bTilde := j < len(b) && b[j] == '~'
		if aTilde || bTilde {
			if aTilde && bTilde {
				i++
				j++
				continue
			}
			if aTilde {
				return -1
			}
			return 1
		}

		// Skip non-alphanumeric separators.
		for i < len(a) && !isAlnum(a[i]) && a[i] != '~' {
			i++
		}
		for j < len(b) && !isAlnum(b[j]) && b[j] != '~' {
			j++
		}
		if i >= len(a) || j >= len(b) {
			break
		}

		aIsNum := isDigit(a[i])
		bIsNum := isDigit(b[j])
		if aIsNum != bIsNum {
			if aIsNum {
				return 1
			}
			return -1
		}

		if aIsNum {
			startI, startJ := i, j
			for i < len(a) && isDigit(a[i]) {
				i++
			}
			for j < len(b) && isDigit(b[j]) {
				j++
			}
			numA := strings.TrimLeft(a[startI:i], "0")
			numB := strings.TrimLeft(b[startJ:j], "0")
			if len(numA) != len(numB) {
				if len(numA) < len(numB) {
					return -1
				}
				return 1
			}
			if numA != numB {
				if numA < numB {
					return -1
				}
				return 1
			}
		} else {
			startI, startJ := i, j
			for i < len(a) && isAlpha(a[i]) {
				i++
			}
			for j < len(b) && isAlpha(b[j]) {
				j++
			}
			segA, segB := a[startI:i], b[startJ:j]
			if segA != segB {
				if segA < segB {
					return -1
				}
				return 1
			}
		}
	}

	if i < len(a) {
		if a[i] == '~' {
			return -1
		}
		return 1
	}
	if j < len(b) {
		if b[j] == '~' {
			return 1
		}
		return -1
	}
	return 0
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }
func isAlpha(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }
func isAlnum(c byte) bool { return isDigit(c) || isAlpha(c) }

// PruneOldPackages removes older duplicate versions of the same (name, arch)
// in dir, keeping only the highest version of each package.
func PruneOldPackages(dir string, pkgs []PackageInfo) (int, error) {
	type key struct {
		name string
		arch string
	}
	best := make(map[key]PackageInfo)
	var losers []string

	for _, p := range pkgs {
		if p.Name == "" || p.Version == "" || p.File == "" {
			continue
		}
		k := key{name: p.Name, arch: p.Arch}
		cur, exists := best[k]
		if !exists {
			best[k] = p
			continue
		}
		cmp := CompareVersions(p.Version, cur.Version)
		if cmp > 0 {
			losers = append(losers, cur.File)
			best[k] = p
		} else if p.File != cur.File {
			losers = append(losers, p.File)
		}
	}

	removed := 0
	for _, file := range losers {
		full := filepath.Join(dir, file)
		if err := os.Remove(full); err != nil && !os.IsNotExist(err) {
			return removed, fmt.Errorf("清理旧版本包 %s 失败: %w", full, err)
		}
		removed++
	}
	return removed, nil
}
