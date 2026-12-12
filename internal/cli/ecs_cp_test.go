//go:build linux

package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/uncho/ssmm/internal/app"
	"github.com/uncho/ssmm/internal/process"
)

func copyCommand(t *testing.T) func(...string) error {
	t.Helper()
	bin := t.TempDir()
	for _, name := range []string{"aws", "session-manager-plugin"} {
		body := `#!/bin/sh
set -eu
[ "$1" = ecs ] && [ "$2" = execute-command ] && [ "$3" = --interactive ] || exit 12
[ "$4" = --task ] && [ "$5" = abc ] && [ "$6" = --command ] || exit 13
printf "Starting session\n"
/bin/sh -c "$7"
printf "Session ended\n"
`
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	t.Setenv("AWS_PROFILE", "")
	return func(args ...string) error {
		t.Helper()
		var progress bytes.Buffer
		cmd := New(Dependencies{Runner: process.NewRunner(), Service: app.Service{Profiles: &profileBackend{}}, Error: &progress})
		cmd.SetArgs(append([]string{"ecs", "cp", "--task", "abc", "-c", "app", "--cluster", "test"}, args...))
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		err := cmd.ExecuteContext(ctx)
		if err == nil && !strings.Contains(progress.String(), "SHA-256 verified") {
			t.Fatalf("missing verification: %s", progress.String())
		}
		return err
	}
}

func TestECSCopyRoundTrip(t *testing.T) {
	run := copyCommand(t)
	dir := t.TempDir()
	source := filepath.Join(dir, "input")
	remote := filepath.Join(dir, "remote file ' $HOME ; $(false)")
	dest := filepath.Join(dir, "output")
	data := make([]byte, 1024*1024+1)
	for i := range data {
		data[i] = byte(i)
	}
	for _, size := range []int{len(data), 0, 1, 2, 3} {
		if err := os.WriteFile(source, data[:size], 0600); err != nil {
			t.Fatal(err)
		}
		if err := run(source, ":"+remote); err != nil {
			t.Fatal(err)
		}
		if err := run(":"+remote, dest); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(dest)
		if err != nil || !bytes.Equal(got, data[:size]) {
			t.Fatalf("round trip: %d bytes, want %d, err=%v", len(got), size, err)
		}
	}
}

func TestECSCopyRecursive(t *testing.T) {
	run := copyCommand(t)
	dir := t.TempDir()
	source := filepath.Join(dir, "src")
	remote := filepath.Join(dir, "remote")
	dest := filepath.Join(dir, "dest")
	for _, path := range []string{filepath.Join(source, "empty"), filepath.Join(source, "nested"), remote, dest} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(source, "nested", "file"), []byte("hello"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := run("--recursive", source, ":"+remote); err != nil {
		t.Fatal(err)
	}
	if err := run("--recursive", ":"+filepath.Join(remote, "src"), dest); err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(filepath.Join(dest, "src", "nested", "file")); err != nil || string(got) != "hello" {
		t.Fatalf("%q: %v", got, err)
	}
	if fi, err := os.Stat(filepath.Join(dest, "src", "empty")); err != nil || !fi.IsDir() {
		t.Fatal("missing empty directory")
	}
	if err := run("--recursive", source, ":"+remote); err == nil {
		t.Fatal("existing directory replaced")
	}
}

func TestECSCopyFailedUploadPreservesDestination(t *testing.T) {
	run := copyCommand(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "sha256sum"), []byte("#!/bin/sh\ncat >/dev/null\necho bad\n"), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	dir := t.TempDir()
	src, dst := filepath.Join(dir, "source"), filepath.Join(dir, "target")
	for file, data := range map[string]string{src: "replacement", dst: "original"} {
		if err := os.WriteFile(file, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := run(src, ":"+dst); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("unexpected error: %v", err)
	}
	if got, err := os.ReadFile(dst); err != nil || string(got) != "original" {
		t.Fatalf("destination changed: %q, %v", got, err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 2 {
		t.Fatalf("staging files left: %v %v", entries, err)
	}
}

func TestECSCopySelectionTTY(t *testing.T) {
	if os.Getenv("SSMM_ECS_CP_PTY") == "1" {
		setupSelectionExecutables(t)
		bin := os.Getenv("PATH")
		t.Setenv("PATH", bin+":/usr/bin:/bin")
		t.Setenv("AWS_PROFILE", "")
		const body = `#!/bin/sh
set -eu
[ "$5" = "` + ecsTaskARN + `" ] && [ "${11}" = worker ] && [ "${13}" = us-east-1 ] || exit 18
exec /bin/sh -c "$7"
`
		if err := os.WriteFile(filepath.Join(bin, "aws"), []byte(body), 0755); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		src, dst := filepath.Join(dir, "input"), filepath.Join(dir, "output")
		if err := os.WriteFile(src, []byte("selected"), 0600); err != nil {
			t.Fatal(err)
		}
		cmd := New(Dependencies{ECS: &ecsPTYSource{}, Runner: process.NewRunner(), Service: app.Service{Profiles: &profileBackend{}}})
		cmd.SetArgs([]string{"ecs", "cp", src, ":" + dst, "--service", "api"})
		if err := cmd.Execute(); err != nil {
			t.Fatal(err)
		}
		if data, err := os.ReadFile(dst); err != nil || string(data) != "selected" {
			t.Fatalf("transfer result: %q, %v", data, err)
		}
		return
	}
	t.Setenv("TERM", "dumb")
	pty := startCommandPTY(t, "TestECSCopySelectionTTY", "SSMM_ECS_CP_PTY=1")
	defer pty.close()
	if err := pty.answer("1/3", []byte("worker")); err != nil {
		t.Fatal(err)
	}
	if err := pty.answer("1/1", []byte("\r")); err != nil {
		t.Fatal(err)
	}
	if err := pty.wait(); err != nil {
		t.Fatal(err)
	}
}
