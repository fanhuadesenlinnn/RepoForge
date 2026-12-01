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

// CopyPackagesToRepo copies input package files into targetDir, returning the
// destination paths inside targetDir.
func CopyPackagesToRepo(files []string, targetDir string) ([]string, error) {
	if len(files) == 0 {
		return nil, nil
	}
	var dstFiles []string
	for _, src := range files {
		dst := filepath.Join(targetDir, filepath.Base(src))
		if err := copyFile(src, dst); err != nil {
			return nil, fmt.Errorf("复制本地包 %s 失败: %w", src, err)
		}
		dstFiles = append(dstFiles, dst)
	}
	return dstFiles, nil
}

func copyFile(src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	if dstInfo, err := os.Stat(dst); err == nil {
		if os.SameFile(srcInfo, dstInfo) || dstInfo.Size() == srcInfo.Size() {
			return nil
		}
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
