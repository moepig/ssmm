//go:build linux

package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/uncho/ssmm/internal/config"
	"golang.org/x/sys/unix"
)

// init の入力編集、キャンセル、端末設定の復元を実 PTY 上で検証する。
func TestInitPromptEditingAndCancellationWithTTY(t *testing.T) {
	if os.Getenv("SSMM_INIT_PTY_HELPER") == "1" {
		runInitPTYHelper(t)
		return
	}

	t.Setenv("TERM", "dumb")

	for _, mode := range []string{"edit", "cancel", "escape", "interrupt", "hangup"} {
		t.Run(mode, func(t *testing.T) {
			store, paths := sshConfigTestStore(t)
			pty := startInitPTYHelper(t, paths, mode)
			defer pty.close()

			if mode != "edit" {
				input := []byte{0x03}
				if mode == "escape" {
					input = []byte{0x1b}
				} else if mode == "interrupt" || mode == "hangup" {
					input = nil
				}
				if err := pty.answer("AWS profile (empty = environment/default)", input); err != nil {
					t.Fatal(err)
				}
				if mode == "interrupt" || mode == "hangup" {
					sig := syscall.SIGINT
					if mode == "hangup" {
						sig = syscall.SIGHUP
					}
					if err := pty.cmd.Process.Signal(sig); err != nil {
						t.Fatal(err)
					}
				}
			} else {
				for _, step := range []struct {
					prompt string
					input  []byte
				}{
					{"AWS profile (empty = environment/default)", []byte("company-prodx\x08\r")},
					{"Regions (comma separated, empty = all)", []byte("us-east-1x\x7f\r")},
					{"SSH user", []byte("ubuntx\x08u\r")},
					{"SSH identity file", []byte("key .pxem\x1b[D\x1b[D\x1b[D\x1b[3~\r")},
					{"SSH port (empty = default)", []byte("\r")},
				} {
					if err := pty.answer(step.prompt, step.input); err != nil {
						t.Fatal(err)
					}
				}
			}

			if err := pty.wait(); err != nil {
				t.Fatal(err)
			}
			if mode != "edit" {
				if _, err := os.Stat(paths.ConfigFile); !os.IsNotExist(err) {
					t.Fatalf("canceled init wrote settings: %v", err)
				}
				return
			}

			snapshot, err := store.Read(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			profile := snapshot.Profile("prod")
			if profile.AWSProfile != "company-prod" || profile.Regions == nil || len(*profile.Regions) != 1 || (*profile.Regions)[0] != "us-east-1" {
				t.Fatalf("edited general settings = %#v", profile)
			}
			if profile.SSH.User != "ubuntu" || filepath.Base(profile.SSH.IdentityFile) != "key .pem" {
				t.Fatalf("edited SSH settings = %#v", profile.SSH)
			}
		})
	}
}

func runInitPTYHelper(t *testing.T) {
	t.Helper()
	paths := config.Paths{
		ConfigFile:     os.Getenv("SSMM_INIT_PTY_CONFIG"),
		SSHManagedFile: os.Getenv("SSMM_INIT_PTY_SSH_MANAGED"),
		SSHConfigFile:  os.Getenv("SSMM_INIT_PTY_SSH_CONFIG"),
		LockFile:       os.Getenv("SSMM_INIT_PTY_LOCK"),
	}
	before, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	command := New(Dependencies{Store: config.NewAppStore(paths, "/usr/local/bin/ssmm")})
	command.SetArgs([]string{"init", "prod", "--ssh"})
	err = command.Execute()
	if os.Getenv("SSMM_INIT_PTY_MODE") == "edit" && err != nil {
		t.Fatal(err)
	}
	if os.Getenv("SSMM_INIT_PTY_MODE") != "edit" {
		if err == nil || !strings.Contains(err.Error(), "canceled") {
			t.Fatalf("canceled init error = %v", err)
		}
	}
	after, err := unix.IoctlGetTermios(int(os.Stdin.Fd()), unix.TCGETS)
	if err != nil {
		t.Fatal(err)
	}
	if *before != *after {
		t.Fatalf("terminal settings were not restored: before=%+v after=%+v", *before, *after)
	}
}

func startInitPTYHelper(t *testing.T, paths config.Paths, mode string) *commandPTYProcess {
	t.Helper()
	return startCommandPTY(t, "TestInitPromptEditingAndCancellationWithTTY",
		"SSMM_INIT_PTY_HELPER=1",
		"SSMM_INIT_PTY_MODE="+mode,
		"SSMM_INIT_PTY_CONFIG="+paths.ConfigFile,
		"SSMM_INIT_PTY_SSH_MANAGED="+paths.SSHManagedFile,
		"SSMM_INIT_PTY_SSH_CONFIG="+paths.SSHConfigFile,
		"SSMM_INIT_PTY_LOCK="+paths.LockFile,
	)
}
