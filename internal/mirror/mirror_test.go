package mirror

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
)

func TestMirrorRPMNewestAndIncrementalSkip(t *testing.T) {
	pkgOld := []byte("old-rpm-bytes")
	pkgNew := []byte("new-rpm-bytes-v2")
	sumNew := sha256.Sum256(pkgNew)
	hexNew := hex.EncodeToString(sumNew[:])

	primaryXML := fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<metadata packages="3">
  <package type="rpm">
    <name>demo</name><arch>x86_64</arch>
    <version epoch="0" ver="1.0" rel="1"/>
    <size package="%d"/>
    <location href="Packages/demo-1.0-1.x86_64.rpm"/>
  </package>
  <package type="rpm">
    <name>demo</name><arch>x86_64</arch>
    <version epoch="0" ver="2.0" rel="1"/>
    <checksum type="sha256">%s</checksum>
    <size package="%d"/>
    <location href="Packages/demo-2.0-1.x86_64.rpm"/>
  </package>
  <package type="rpm">
    <name>demo-debuginfo</name><arch>x86_64</arch>
    <version epoch="0" ver="2.0" rel="1"/>
    <size package="%d"/>
    <location href="Packages/demo-debuginfo-2.0-1.x86_64.rpm"/>
  </package>
</metadata>`, len(pkgOld), hexNew, len(pkgNew), len(pkgOld))

	var gzPrimary bytes.Buffer
	gw := gzip.NewWriter(&gzPrimary)
	_, _ = gw.Write([]byte(primaryXML))
	_ = gw.Close()

	repomd := `<?xml version="1.0"?><repomd><data type="primary"><location href="repodata/primary.xml.gz"/></data></repomd>`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repodata/repomd.xml":
			_, _ = w.Write([]byte(repomd))
		case "/repodata/primary.xml.gz":
			_, _ = w.Write(gzPrimary.Bytes())
		case "/Packages/demo-2.0-1.x86_64.rpm":
			_, _ = w.Write(pkgNew)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	targetDir := t.TempDir()
	res, err := Sync(context.Background(), Options{
		Backend:     "rpm",
		Arch:        "x86_64",
		Mode:        config.SyncNewest,
		Upstreams:   []string{srv.URL},
		TargetDir:   targetDir,
		Exclude:     []string{"*-debuginfo"},
		Concurrency: 4,
	})
	if err != nil {
		t.Fatalf("Sync() error = %v", err)
	}
	if res.Total != 1 || res.Downloaded != 1 || res.Skipped != 0 {
		t.Fatalf("first sync result = %+v, want Total=1 Downloaded=1 Skipped=0", res)
	}
	if _, err := os.Stat(filepath.Join(targetDir, "demo-2.0-1.x86_64.rpm")); err != nil {
		t.Fatalf("downloaded file missing: %v", err)
	}

	// Second run should skip the already-downloaded file.
	res2, err := Sync(context.Background(), Options{
		Backend:     "rpm",
		Arch:        "x86_64",
		Mode:        config.SyncNewest,
		Upstreams:   []string{srv.URL},
		TargetDir:   targetDir,
		Exclude:     []string{"*-debuginfo"},
		Concurrency: 4,
	})
	if err != nil {
		t.Fatalf("second Sync() error = %v", err)
	}
	if res2.Downloaded != 0 || res2.Skipped != 1 {
		t.Fatalf("second sync result = %+v, want Downloaded=0 Skipped=1", res2)
	}
}
