//go:build linux

package cli

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/uncho/ssmm/internal/app"
	"github.com/uncho/ssmm/internal/target"
)

type ecsPTYSource struct{ calls int }

func (s *ecsPTYSource) SearchECS(_ context.Context, _ target.ProfileSelection, _ app.ECSQuery) ([]app.ECSRow, error) {
	s.calls++
	rows := []app.ECSRow{}
	for _, name := range []string{"logs", "web", "worker"} {
		state := app.ECSReady
		if name == "logs" {
			state = "disabled"
		}
		rows = append(rows, app.ECSRow{ECSTarget: app.ECSTarget{Task: ecsTaskARN, Region: "us-east-1", Cluster: "prod", Container: name}, Service: "api", Exec: state})
	}
	if s.calls > 1 {
		rows = rows[1:]
	}
	return rows, nil
}

func TestECSSelectionTTY(t *testing.T) {
	if mode := os.Getenv("SSMM_ECS_PTY_MODE"); mode != "" {
		setupSelectionExecutables(t)
		t.Setenv("AWS_PROFILE", "")
		source, runner := &ecsPTYSource{}, &ecsRunner{}
		cmd := New(Dependencies{ECS: source, Service: app.Service{Profiles: &profileBackend{}}, Runner: runner})
		cmd.SetArgs([]string{"ecs", "--filter", "api"})
		err := cmd.Execute()
		var exit *ExitError
		if !errors.As(err, &exit) {
			t.Fatalf("unexpected exit: %v", err)
		}
		if mode == "cancel" {
			if exit.Code != 130 || runner.spec.Executable != "" {
				t.Fatalf("cancel ran session: %v, %v", exit, runner.spec)
			}
			return
		}
		want := []string{"ecs", "execute-command", "--interactive", "--task", ecsTaskARN, "--command", "/bin/sh", "--cluster", "prod", "--container", "worker", "--region", "us-east-1"}
		if exit.Code != 17 || source.calls != 2 || !slices.Equal(runner.spec.Args, want) {
			t.Fatalf("unexpected selection: %v %d %v", err, source.calls, runner.spec.Args)
		}
		return
	}
	t.Setenv("TERM", "dumb")
	for _, mode := range []string{"select", "cancel"} {
		t.Run(mode, func(t *testing.T) {
			pty := startCommandPTY(t, "TestECSSelectionTTY", "SSMM_ECS_PTY_MODE="+mode)
			defer pty.close()
			if mode == "cancel" {
				if err := pty.answer("disabled", []byte{0x03}); err != nil {
					t.Fatal(err)
				}
			} else {
				for _, step := range []struct{ prompt, input string }{
					{"1/3", "\r\x1b[B\x1b[B"},
					{"3/3", "\x12"},
					{"2/2", " worker"},
					{"1/1", "\r"},
				} {
					if err := pty.answer(step.prompt, []byte(step.input)); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := pty.wait(); err != nil {
				t.Fatal(err)
			}
		})
	}
}
