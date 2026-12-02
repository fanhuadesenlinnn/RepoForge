package debpkg

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

func buildSyntheticDeb(t *testing.T, controlText string) []byte {
	t.Helper()
	var tarBuf bytes.Buffer
	gz := gzip.NewWriter(&tarBuf)
	tw := tar.NewWriter(gz)
	data := []byte(controlText)
	if err := tw.WriteHeader(&tar.Header{
		Name: "./control",
		Mode: 0o644,
		Size: int64(len(data)),
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}

	var ar bytes.Buffer
	ar.WriteString("!<arch>\n")
	writeArMember(&ar, "debian-binary", []byte("2.0\n"))
	writeArMember(&ar, "control.tar.gz", tarBuf.Bytes())
	return ar.Bytes()
}

func writeArMember(buf *bytes.Buffer, name string, data []byte) {
	hdr := fmt.Sprintf("%-16s%-12d%-6d%-6d%-8o%-10d`\n", name, 0, 0, 0, 0o100644, len(data))
	buf.WriteString(hdr)
	buf.Write(data)
	if len(data)%2 == 1 {
		buf.WriteByte('\n')
	}
}

func TestGenerateAndParseIndexPureGo(t *testing.T) {
	dir := t.TempDir()
	debBytes := buildSyntheticDeb(t, "Package: hello\nVersion: 2.10-1\nArchitecture: amd64\nDescription: test pkg\n")
	if err := os.WriteFile(filepath.Join(dir, "hello_2.10-1_amd64.deb"), debBytes, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := GenerateIndex(context.Background(), nil, dir); err != nil {
		t.Fatalf("GenerateIndex() error = %v", err)
	}

	f, err := os.Open(filepath.Join(dir, "Packages"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	stanzas, err := ParsePackagesIndex(f)
	if err != nil {
		t.Fatalf("ParsePackagesIndex() error = %v", err)
	}
	if len(stanzas) != 1 {
		t.Fatalf("len(stanzas) = %d, want 1", len(stanzas))
	}
	if stanzas[0].Package != "hello" || stanzas[0].Version != "2.10-1" || stanzas[0].Architecture != "amd64" {
		t.Fatalf("stanza = %+v", stanzas[0])
	}
	if stanzas[0].SHA256 == "" || stanzas[0].Size != int64(len(debBytes)) {
		t.Fatalf("missing checksum or wrong size: %+v", stanzas[0])
	}
	if _, err := os.Stat(filepath.Join(dir, "Packages.gz")); err != nil {
		t.Fatalf("Packages.gz missing: %v", err)
	}
}
