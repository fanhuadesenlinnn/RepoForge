package backend

import (
	"os"
	"path/filepath"
	"testing"
)

func TestClassifyInputsMixedNamesFilesAndDirs(t *testing.T) {
	dir := t.TempDir()
	singleFile := filepath.Join(dir, "app-1.0.rpm")
	subDir := filepath.Join(dir, "extra")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	dirFile := filepath.Join(subDir, "lib-1.0.rpm")
	for _, f := range []string{singleFile, dirFile} {
		if err := os.WriteFile(f, []byte("rpm"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	names, files, err := ClassifyInputs([]string{"vim", singleFile, subDir, "curl", "vim"}, ".rpm", false)
	if err != nil {
		t.Fatalf("ClassifyInputs() error = %v", err)
	}
	if len(names) != 2 || names[0] != "vim" || names[1] != "curl" {
		t.Fatalf("names = %v, want [vim curl]", names)
	}
	if len(files) != 2 {
		t.Fatalf("files = %v, want 2 files", files)
	}
}

func TestCompareVersionsAndPruneOldPackages(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.0.0-1", "1.0.0-2", -1},
		{"1.10.0-1", "1.2.0-1", 1},
		{"1:1.0.0-1", "2.0.0-1", 1},
		{"1.0~rc1-1", "1.0-1", -1},
		{"3.0.2-1.el9", "3.0.2-1.el9", 0},
	}
	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Fatalf("CompareVersions(%q, %q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}

	dir := t.TempDir()
	oldFile := filepath.Join(dir, "openssl-3.0.1-1.x86_64.rpm")
	newFile := filepath.Join(dir, "openssl-3.0.2-1.x86_64.rpm")
	for _, f := range []string{oldFile, newFile} {
		if err := os.WriteFile(f, []byte("data"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	removed, err := PruneOldPackages(dir, []PackageInfo{
		{Name: "openssl", Version: "3.0.1-1", Arch: "x86_64", File: filepath.Base(oldFile)},
		{Name: "openssl", Version: "3.0.2-1", Arch: "x86_64", File: filepath.Base(newFile)},
	})
	if err != nil {
		t.Fatalf("PruneOldPackages() error = %v", err)
	}
	if removed != 1 {
		t.Fatalf("removed = %d, want 1", removed)
	}
	if _, err := os.Stat(oldFile); !os.IsNotExist(err) {
		t.Fatalf("expected old file to be removed")
	}
	if _, err := os.Stat(newFile); err != nil {
		t.Fatalf("expected new file to remain: %v", err)
	}
}
