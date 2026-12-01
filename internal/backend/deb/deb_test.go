package deb

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
)

type fakeRunner struct {
	bins     map[string]bool
	commands []executor.Command
}

func (f *fakeRunner) LookPath(name string) (string, error) {
	if f.bins[name] {
		return "/usr/bin/" + name, nil
	}
	return "", errors.New("not found")
}

func (f *fakeRunner) Run(_ context.Context, cmd executor.Command) (executor.Result, error) {
	f.commands = append(f.commands, cmd)
	if cmd.Name == "dpkg-scanpackages" {
		return executor.Result{Stdout: "Package: vim\nVersion: 2:9.0\nFilename: ./vim.deb\n\n"}, nil
	}
	return executor.Result{}, nil
}

func TestDEBMakeAndClientRepo(t *testing.T) {
	home := t.TempDir()
	cfg := config.Default(home)
	profile := config.BuildProfileForBackend(cfg, "debian-12-amd64", "deb", "debian", "12", "amd64")

	runner := &fakeRunner{
		bins: map[string]bool{"apt-get": true, "dpkg-scanpackages": true},
	}
	b := New(runner)
	if err := b.Make(context.Background(), cfg, profile, []string{"vim"}); err != nil {
		t.Fatalf("Make() error = %v", err)
	}
	if err := b.VerifyRepo(profile); err != nil {
		t.Fatalf("VerifyRepo() error = %v", err)
	}
	if err := b.GenerateClientRepo(cfg, profile, "http://10.0.0.5:8080"); err != nil {
		t.Fatalf("GenerateClientRepo() error = %v", err)
	}
	data, err := os.ReadFile(profile.ClientRepo.Output)
	if err != nil {
		t.Fatal(err)
	}
	want := "deb [trusted=yes] http://10.0.0.5:8080/debian-12-amd64 ./"
	if !strings.Contains(string(data), want) {
		t.Fatalf("client list = %q, want substring %q", string(data), want)
	}
}
