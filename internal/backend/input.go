package backend

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// ClassifyInputs splits mixed package specs (package names, local .rpm/.deb
// files, and local directories) into package names and concrete local files.
func ClassifyInputs(items []string, ext string, recursive bool) (pkgNames []string, localFiles []string, err error) {
	ext = strings.ToLower(ext)
	seenNames := make(map[string]struct{})
	seenFiles := make(map[string]struct{})
	var dirs []string

	addFile := func(path string) {
		abs, err := filepath.Abs(path)
		if err != nil {
			abs = path
		}
		if _, ok := seenFiles[abs]; !ok {
			seenFiles[abs] = struct{}{}
			localFiles = append(localFiles, abs)
		}
	}

	for _, raw := range items {
		item := strings.TrimSpace(raw)
		if item == "" {
			continue
		}
		info, statErr := os.Stat(item)
		if statErr == nil {
			if info.IsDir() {
				dirs = append(dirs, item)
				continue
			}
			if strings.HasSuffix(strings.ToLower(item), ext) {
				addFile(item)
				continue
			}
			return nil, nil, fmt.Errorf("本地文件 %s 不是 %s 软件包", item, ext)
		}

		// If it clearly looks like a local path or package file, fail loudly.
		if strings.HasPrefix(item, "/") || strings.HasPrefix(item, "./") || strings.HasPrefix(item, "../") || strings.HasSuffix(strings.ToLower(item), ext) {
			return nil, nil, fmt.Errorf("无法访问本地路径 %s: %w", item, statErr)
		}

		if _, ok := seenNames[item]; !ok {
			seenNames[item] = struct{}{}
			pkgNames = append(pkgNames, item)
		}
	}

	if len(dirs) > 0 {
		dirFiles, err := CollectPackageFiles(dirs, ext, recursive)
		if err != nil {
			return nil, nil, err
		}
		for _, f := range dirFiles {
			addFile(f)
		}
	}

	sort.Strings(localFiles)
	return pkgNames, localFiles, nil
}

// CollectPackageFiles scans dirs for files ending with ext (e.g. ".rpm", ".deb").
func CollectPackageFiles(dirs []string, ext string, recursive bool) ([]string, error) {
	ext = strings.ToLower(ext)
	var files []string
	seen := make(map[string]struct{})

	for _, dir := range dirs {
		dir = strings.TrimSpace(dir)
		if dir == "" {
			continue
		}
		info, err := os.Stat(dir)
		if err != nil {
			return nil, fmt.Errorf("无法访问本地包目录 %s: %w", dir, err)
		}
		if !info.IsDir() {
			return nil, fmt.Errorf("本地包路径不是目录: %s", dir)
		}

		walkFn := func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if path != dir && !recursive {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(strings.ToLower(d.Name()), ext) {
				abs, err := filepath.Abs(path)
				if err != nil {
					abs = path
				}
				if _, ok := seen[abs]; !ok {
					seen[abs] = struct{}{}
					files = append(files, abs)
				}
			}
			return nil
		}
		if err := filepath.WalkDir(dir, walkFn); err != nil {
			return nil, fmt.Errorf("扫描本地包目录 %s 失败: %w", dir, err)
		}
	}
	sort.Strings(files)
	return files, nil
}

// CopyPackagesToRepo imports input package files into targetDir using a
// zero-copy hard link when possible, falling back to an atomic file copy.
func CopyPackagesToRepo(files []string, targetDir string) ([]string, error) {
	if len(files) == 0 {
		return nil, nil
	}
	var dstFiles []string
	for _, src := range files {
		dst := filepath.Join(targetDir, filepath.Base(src))
		if err := linkOrCopyFile(src, dst); err != nil {
			return nil, fmt.Errorf("导入本地包 %s 失败: %w", src, err)
		}
		dstFiles = append(dstFiles, dst)
	}
	return dstFiles, nil
}

func linkOrCopyFile(src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	if dstInfo, err := os.Stat(dst); err == nil {
		if os.SameFile(srcInfo, dstInfo) || dstInfo.Size() == srcInfo.Size() {
			return nil
		}
		_ = os.Remove(dst)
	}

	// Fast path: zero-copy hard link on the same filesystem.
	if err := os.Link(src, dst); err == nil {
		return nil
	}

	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()

	tmp := dst + ".tmp"
	out, err := os.Create(tmp)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, dst)
}

// CountRepoPackages counts package files and total byte size in dir without
// spawning any external processes.
func CountRepoPackages(dir, ext string) (int, int64, error) {
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, fmt.Errorf("读取仓库目录 %s 失败: %w", dir, err)
	}
	ext = strings.ToLower(ext)
	var count int
	var total int64
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ext) {
			continue
		}
		count++
		if info, err := entry.Info(); err == nil {
			total += info.Size()
		}
	}
	return count, total, nil
}

// MatchExclude reports whether name or filename matches any glob pattern.
func MatchExclude(name, filename string, patterns []string) bool {
	for _, pat := range patterns {
		pat = strings.TrimSpace(pat)
		if pat == "" {
			continue
		}
		if ok, _ := filepath.Match(pat, name); ok {
			return true
		}
		if filename != "" {
			if ok, _ := filepath.Match(pat, filename); ok {
				return true
			}
		}
	}
	return false
}
