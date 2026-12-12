package cli

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/uncho/ssmm/internal/app"
	"github.com/uncho/ssmm/internal/execplan"
	"github.com/uncho/ssmm/internal/target"
)

type ecsRunner struct{ spec execplan.ProcessSpec }

func (r *ecsRunner) Run(_ context.Context, spec execplan.ProcessSpec, _ execplan.Streams) (execplan.ProcessResult, error) {
	r.spec = spec
	return execplan.ProcessResult{Started: true, ExitCode: 17}, nil
}

func TestECSExec(t *testing.T) {
	bin := t.TempDir()
	for _, name := range []string{"aws", "session-manager-plugin"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 1\n"), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("AWS_PROFILE", "env-account")
	store, paths := sshConfigTestStore(t)
	if err := os.WriteFile(paths.ConfigFile, []byte("[profiles.prod]\naws_profile = 'saved'\nregions = ['us-west-2']\n"), 0600); err != nil {
		t.Fatal(err)
	}
	const task = "arn:aws:ecs:us-east-1:123456789012:task/web/0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		name       string
		args, want []string
		profile    target.ProfileSelection
	}{
		{
			name:    "environment",
			args:    []string{"abc"},
			want:    []string{"--task", "abc", "--command", "/bin/sh"},
			profile: target.ProfileSelection{Name: "env-account", Source: target.ProfileEnv},
		},
		{
			name:    "saved",
			args:    []string{"--task", "abc", "-s", "prod", "--cluster", "web"},
			want:    []string{"--task", "abc", "--command", "/bin/sh", "--cluster", "web", "--region", "us-west-2", "--profile", "saved"},
			profile: target.ProfileSelection{Name: "saved", Source: target.ProfileConfig},
		},
		{
			name:    "override",
			args:    []string{"abc", "-s", "prod", "-p", "override", "-r", "us-east-1", "-c", "app", "--command", "echo $HOME"},
			want:    []string{"--task", "abc", "--command", "echo $HOME", "--container", "app", "--region", "us-east-1", "--profile", "override"},
			profile: target.ProfileSelection{Name: "override", Source: target.ProfileFlag},
		},
		{
			name:    "arn",
			args:    []string{task},
			want:    []string{"--task", task, "--command", "/bin/sh", "--cluster", "web", "--region", "us-east-1"},
			profile: target.ProfileSelection{Name: "env-account", Source: target.ProfileEnv},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			backend, runner := &profileBackend{}, &ecsRunner{}
			cmd := New(Dependencies{Service: app.Service{Settings: store, Profiles: backend}, Runner: runner})
			cmd.SetArgs(append([]string{"ecs"}, tc.args...))
			var exit *ExitError
			if err := cmd.Execute(); !errors.As(err, &exit) || exit.Code != 17 {
				t.Fatalf("expected process exit 17, got %v", err)
			}
			spec := runner.spec
			want := append([]string{"ecs", "execute-command", "--interactive"}, tc.want...)
			if !slices.Equal(spec.Args, want) || spec.Executable != filepath.Join(bin, "aws") || spec.Mode != execplan.Foreground {
				t.Fatalf("unexpected process: %#v", spec)
			}
			if !slices.Equal(backend.checked, []target.ProfileSelection{tc.profile}) || spec.EnvironmentPolicy.Profile != tc.profile.Name || spec.EnvironmentPolicy.ProfileSource != string(tc.profile.Source) {
				t.Fatalf("unexpected profile: %v, %+v", backend.checked, spec.EnvironmentPolicy)
			}
		})
	}
}

func TestECSRejectsInvalidInputBeforeAWS(t *testing.T) {
	const task = "arn:aws:ecs:us-east-1:123456789012:task/web/abc"
	for _, args := range [][]string{
		{"--task", ""}, {"abc", "--task", "def"}, {"abc", "--command", " "}, {"abc", "--command", "file://local"},
		{"abc", "--tag", "Name=web"}, {"abc", "-c", "bad name"}, {"abc", "--cluster", "--debug"},
		{task, "--cluster", "other"}, {task, "-r", "us-west-2"}, {"arn:aws:ecs:us-east-1:123456789012:cluster/web"},
		{task, "--cluster", "arn:aws:ecs:us-east-1:999999999999:cluster/web"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			backend := &profileBackend{}
			cmd := New(Dependencies{Service: app.Service{Profiles: backend}, Runner: &ecsRunner{}})
			cmd.SetArgs(append([]string{"ecs"}, args...))
			if err := cmd.Execute(); err == nil || len(backend.checked) != 0 {
				t.Fatalf("invalid input reached AWS: %v, %v", args, err)
			}
		})
	}
}
