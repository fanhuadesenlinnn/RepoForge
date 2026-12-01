package rpm

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fanhuadesenlinnn/RepoForge/internal/config"
	"github.com/fanhuadesenlinnn/RepoForge/internal/executor"
)

type fakeRunner struct {
	bins     map[string]bool
	commands []executor.Command
	onRun    func(executor.Command) (executor.Result, error)
}

func (f *fakeRunner) LookPath(name string) (string, error) {
	if f.bins[name] {
		return "/usr/bin/" + name, nil
	}
	return "", errors.New("not found")
}

func (f *fakeRunner) Run(_ context.Context, cmd executor.Command) (executor.Result, error) {
	f.commands = append(f.commands, cmd)
	if f.onRun != nil {
		return f.onRun(cmd)
	}
	return executor.Result{}, nil
}

func TestRPMMakeAndClientRepo(t *testing.T) {
	home := t.TempDir()
	cfg := config.Default(home)
	profile := config.BuildProfileForBackend(cfg, "rocky-9-x86_64", "rpm", "rocky", "9", "x86_64")

	runner := &fakeRunner{
		bins: map[string]bool{"dnf": true, "createrepo_c": true},
		onRun: func(cmd executor.Command) (executor.Result, error) {
			if cmd.Name == "createrepo_c" {
				repodata := filepath.Join(profile.Repository.PackageDir, "repodata")
				if err := os.MkdirAll(repodata, 0o755); err != nil {
					return executor.Result{}, err
				}
				if err := os.WriteFile(filepath.Join(repodata, "repomd.xml"), []byte("<repomd/>"), 0o644); err != nil {
					return executor.Result{}, err
				}
			}
			return executor.Result{}, nil
		},
	}

	b := New(runner)
	if err := b.Make(context.Background(), cfg, profile, []string{"vim", "curl"}); err != nil {
		t.Fatalf("Make() error = %v", err)
	}
	if len(runner.commands) != 2 {
		t.Fatalf("len(commands) = %d, want 2", len(runner.commands))
	}
	if runner.commands[0].Name != "dnf" || !strings.Contains(strings.Join(runner.commands[0].Args, " "), "--downloadonly") {
		t.Fatalf("unexpected dnf command: %+v", runner.commands[0])
	}
	if runner.commands[1].Name != "createrepo_c" {
		t.Fatalf("unexpected metadata command: %+v", runner.commands[1])
	}

	if err := b.GenerateClientRepo(cfg, profile, "http://10.0.0.5:8080"); err != nil {
		t.Fatalf("GenerateClientRepo() error = %v", err)
	}
	data, err := os.ReadFile(profile.ClientRepo.Output)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "baseurl=http://10.0.0.5:8080/rocky-9-x86_64") {
		t.Fatalf("unexpected client repo content:\n%s", string(data))
	}
}

func TestRPMCheckMissingCreaterepoHint(t *testing.T) {
	cfg := config.Default(t.TempDir())
	profile := config.BuildProfileForBackend(cfg, "rocky-9-x86_64", "rpm", "rocky", "9", "x86_64")
	b := New(&fakeRunner{bins: map[string]bool{"dnf": true}})
	err := b.Check(context.Background(), profile)
	if err == nil || !strings.Contains(err.Error(), "dnf install -y createrepo_c") {
		t.Fatalf("expected install hint error, got %v", err)
	}
}
