//go:build linux

package cli

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

type commandPTYEvent struct {
	data []byte
	err  error
}

type commandPTYProcess struct {
	master     *os.File
	cmd        *exec.Cmd
	events     chan commandPTYEvent
	done       chan struct{}
	stop       chan struct{}
	readerDone chan struct{}
	waitErr    error
	output     bytes.Buffer
}

func startCommandPTY(t *testing.T, test string, env ...string) *commandPTYProcess {
	t.Helper()
	master, err := os.OpenFile("/dev/ptmx", os.O_RDWR|unix.O_NOCTTY|unix.O_NONBLOCK, 0)
	if err != nil {
		t.Fatal(err)
	}
	if err := unix.IoctlSetPointerInt(int(master.Fd()), unix.TIOCSPTLCK, 0); err != nil {
		_ = master.Close()
		t.Fatal(err)
	}
	ptyNumber, err := unix.IoctlGetInt(int(master.Fd()), unix.TIOCGPTN)
	if err != nil {
		_ = master.Close()
		t.Fatal(err)
	}
	slave, err := os.OpenFile(filepath.Join("/dev/pts", fmt.Sprint(ptyNumber)), os.O_RDWR, 0)
	if err != nil {
		_ = master.Close()
		t.Fatal(err)
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+test+"$", "-test.v")
	cmd.Env = append(os.Environ(), env...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true, Ctty: 0}
	cmd.Stdin, cmd.Stdout, cmd.Stderr = slave, slave, slave
	if err := cmd.Start(); err != nil {
		_ = slave.Close()
		_ = master.Close()
		t.Fatal(err)
	}
	_ = slave.Close()
	pty := &commandPTYProcess{master: master, cmd: cmd, events: make(chan commandPTYEvent), done: make(chan struct{}), stop: make(chan struct{}), readerDone: make(chan struct{})}
	go func() {
		defer close(pty.readerDone)
		defer close(pty.events)
		buffer := make([]byte, 4096)
		for {
			n, err := master.Read(buffer)
			if n > 0 {
				select {
				case pty.events <- commandPTYEvent{data: append([]byte(nil), buffer[:n]...)}:
				case <-pty.stop:
					return
				}
			}
			if err != nil {
				select {
				case pty.events <- commandPTYEvent{err: err}:
				case <-pty.stop:
				}
				return
			}
		}
	}()
	go func() {
		pty.waitErr = cmd.Wait()
		close(pty.done)
	}()
	return pty
}

func (p *commandPTYProcess) answer(prompt string, input []byte) error {
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for !bytes.Contains(p.output.Bytes(), []byte(prompt)) {
		select {
		case event, ok := <-p.events:
			if !ok || event.err != nil {
				return fmt.Errorf("PTY closed before prompt %q: %w; output: %s", prompt, event.err, p.output.String())
			}
			p.output.Write(event.data)
		case <-deadline.C:
			return fmt.Errorf("timed out waiting for prompt %q; output: %s", prompt, p.output.String())
		}
	}
	_, err := p.master.Write(input)
	return err
}

func (p *commandPTYProcess) wait() error {
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	events := p.events
	for {
		select {
		case event, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			p.output.Write(event.data)
		case <-p.done:
			if p.waitErr != nil {
				return fmt.Errorf("PTY helper failed: %w; output: %s", p.waitErr, p.output.String())
			}
			return nil
		case <-deadline.C:
			return fmt.Errorf("PTY helper did not exit; output: %s", p.output.String())
		}
	}
}

func (p *commandPTYProcess) close() {
	select {
	case <-p.done:
	default:
		_ = p.cmd.Process.Kill()
		<-p.done
	}
	close(p.stop)
	_ = p.master.Close()
	<-p.readerDone
}
