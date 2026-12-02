package export

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExportExcludesCacheAndSupportsDelta(t *testing.T) {
	home := t.TempDir()
	for _, p := range []string{
		"config/config.yaml",
		"cache/big-junk.bin",
		"logs/server.log",
		"repos/rocky-9/x86_64/a-1.0.rpm",
		"repos/rocky-9/x86_64/repodata/repomd.xml",
	} {
		full := filepath.Join(home, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte("content-"+p), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	outDir := t.TempDir()
	m1 := filepath.Join(outDir, "m1.json")
	res1, err := Run(Options{
		HomeDir:     home,
		OutputPath:  filepath.Join(outDir, "full.tar.gz"),
		ManifestOut: m1,
	})
	if err != nil {
		t.Fatalf("full export error = %v", err)
	}
	// Should include config.yaml, a-1.0.rpm, repomd.xml (3 files), excluding cache/ and logs/.
	if res1.IncludedFiles != 3 {
		t.Fatalf("IncludedFiles = %d, want 3", res1.IncludedFiles)
	}

	// Add a second package and run delta export --since m1.json.
	bFile := filepath.Join(home, "repos/rocky-9/x86_64/b-2.0.rpm")
	if err := os.WriteFile(bFile, []byte("content-b"), 0o644); err != nil {
		t.Fatal(err)
	}
	res2, err := Run(Options{
		HomeDir:       home,
		OutputPath:    filepath.Join(outDir, "delta.tar.gz"),
		SinceManifest: m1,
	})
	if err != nil {
		t.Fatalf("delta export error = %v", err)
	}
	if res2.SkippedFiles != 1 {
		t.Fatalf("SkippedFiles = %d, want 1 (a-1.0.rpm unchanged)", res2.SkippedFiles)
	}
	if res2.IncludedFiles != 3 {
		t.Fatalf("delta IncludedFiles = %d, want 3 (config.yaml, b-2.0.rpm, repomd.xml)", res2.IncludedFiles)
	}
}
