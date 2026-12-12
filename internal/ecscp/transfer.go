package ecscp

import (
	"bufio"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/creack/pty"
	"github.com/uncho/ssmm/internal/app"
	"github.com/uncho/ssmm/internal/execplan"
	"github.com/uncho/ssmm/internal/session"
	"github.com/uncho/ssmm/internal/target"
)

//go:embed remote.sh
var script string

type Transfer struct {
	Runner   app.Runner
	AWS      string
	Profile  target.ProfileSelection
	Target   app.ECSTarget
	Progress io.Writer
}

func (t Transfer) Copy(ctx context.Context, r Request) error {
	if t.Progress == nil {
		t.Progress = io.Discard
	}
	name, err := r.sourceName()
	if err != nil {
		return err
	}
	var f *os.File
	var dst, tmp string
	if r.Download {
		dst, err = r.destination(name)
		if err != nil {
			return err
		}
		tmp, err = os.MkdirTemp(filepath.Dir(dst), ".ssmm-*")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		f, err = os.OpenFile(filepath.Join(tmp, "data"), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0600)
	} else {
		info, e := os.Lstat(r.Local)
		if e != nil {
			return e
		}
		if r.Recursive {
			if !info.IsDir() {
				return fmt.Errorf("--recursive requires a directory")
			}
			f, err = os.CreateTemp("", "ssmm-*.tar")
			if err == nil {
				defer os.Remove(f.Name())
				if err = archive(r.Local, f); err == nil {
					_, err = f.Seek(0, io.SeekStart)
				}
			}
		} else {
			if !info.Mode().IsRegular() {
				return fmt.Errorf("expected a regular file (use --recursive for directories)")
			}
			f, err = os.Open(r.Local)
		}
	}
	if f != nil {
		defer f.Close()
	}
	if err != nil {
		return err
	}
	info, err := f.Stat()
	if err != nil {
		return err
	}
	direction, kind := "upload", "file"
	if r.Download {
		direction = "download"
	}
	if r.Recursive {
		kind = "tree"
	}
	encode := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	command := fmt.Sprintf("/bin/sh -c '%s' ssmm %s %s %s %s %d", script, direction, kind, encode(r.Remote), encode(name), 4*((info.Size()+2)/3))
	spec, err := session.PlanECS(t.AWS, t.Profile, t.Target, command)
	if err != nil {
		return err
	}
	progress := &counter{out: t.Progress, direction: direction}
	err = t.exchange(ctx, spec, func(lines *bufio.Scanner, out io.Writer) error {
		if r.Download {
			return receive(lines, io.MultiWriter(f, progress))
		}
		return send(lines, out, io.TeeReader(f, progress), info.Size())
	})
	if err != nil {
		return err
	}
	if r.Download {
		src := f.Name()
		if r.Recursive {
			if _, err = f.Seek(0, io.SeekStart); err != nil {
				return err
			}
			src = filepath.Join(tmp, "tree")
			if err = os.Mkdir(src, 0700); err != nil {
				return err
			}
			if err = extract(src, f); err != nil {
				return err
			}
		}
		if err = f.Close(); err != nil {
			return err
		}
		if err = os.Rename(src, dst); err != nil {
			return err
		}
	}
	fmt.Fprintf(t.Progress, "%s: %d bytes, SHA-256 verified\n", direction, progress.n)
	return nil
}

type counter struct {
	out       io.Writer
	direction string
	n         int64
	last      time.Time
}

func (c *counter) Write(data []byte) (int, error) {
	c.n += int64(len(data))
	if time.Since(c.last) >= time.Second {
		fmt.Fprintf(c.out, "%s: %d bytes\n", c.direction, c.n)
		c.last = time.Now()
	}
	return len(data), nil
}

func (t Transfer) exchange(ctx context.Context, spec execplan.ProcessSpec, fn func(*bufio.Scanner, io.Writer) error) error {
	master, slave, err := pty.Open()
	if err != nil {
		return err
	}
	defer master.Close()
	if err := pty.Setsize(slave, &pty.Winsize{Rows: 24, Cols: 120}); err != nil {
		slave.Close()
		return err
	}
	if _, err = term.MakeRaw(slave.Fd()); err != nil {
		slave.Close()
		return err
	}
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	done := make(chan error, 1)
	go func() {
		result, err := t.Runner.Run(ctx, spec, execplan.Streams{Stdin: slave, Stdout: slave, Stderr: os.Stderr})
		if err == nil && result.ExitCode != 0 {
			err = fmt.Errorf("AWS CLI exited with code %d", result.ExitCode)
		}
		slave.Close()
		done <- err
	}()
	timer := time.AfterFunc(idleTimeout, func() { cancel(fmt.Errorf("ECS transfer inactive for %s", idleTimeout)) })
	defer timer.Stop()
	wire := activity{master, timer}
	lines := bufio.NewScanner(wire)
	err = fn(lines, wire)
	if err != nil {
		cancel(err)
	} else {
		_, _ = io.Copy(io.Discard, wire)
	}
	runErr := <-done
	if cause := context.Cause(ctx); cause != nil {
		err = cause
	}
	if err != nil && runErr != nil {
		return fmt.Errorf("%w: %v", err, runErr)
	}
	if err != nil {
		return err
	}
	return runErr
}

const idleTimeout = 2 * time.Minute

type activity struct {
	*os.File
	timer *time.Timer
}

func (a activity) Read(p []byte) (int, error) {
	a.timer.Reset(idleTimeout)
	return a.File.Read(p)
}
func (a activity) Write(p []byte) (int, error) {
	a.timer.Reset(idleTimeout)
	return a.File.Write(p)
}

func marker(lines *bufio.Scanner, prefix string) (string, error) {
	for lines.Scan() {
		line := strings.TrimRight(lines.Text(), "\r")
		if msg, ok := strings.CutPrefix(line, "SSMM_ERROR "); ok {
			return "", fmt.Errorf("ECS copy: %q", msg)
		}
		if value, ok := strings.CutPrefix(line, prefix); ok && (value == "" || strings.HasSuffix(prefix, " ")) {
			return value, nil
		}
	}
	return "", fmt.Errorf("ECS session ended before %s", prefix)
}

func send(lines *bufio.Scanner, out io.Writer, in io.Reader, size int64) error {
	if _, err := marker(lines, "SSMM_READY"); err != nil {
		return err
	}
	hash := sha256.New()
	encoder := base64.NewEncoder(base64.StdEncoding, out)
	if _, err := io.CopyN(encoder, io.TeeReader(in, hash), size); err != nil {
		return err
	}
	if err := encoder.Close(); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "%x\n", hash.Sum(nil)); err != nil {
		return err
	}
	_, err := marker(lines, "SSMM_DONE")
	return err
}

func receive(lines *bufio.Scanner, dst io.Writer) error {
	want, err := marker(lines, "SSMM_DATA ")
	if err != nil {
		return err
	}
	hash := sha256.New()
	out := io.MultiWriter(dst, hash)
	for lines.Scan() {
		line := strings.TrimRight(lines.Text(), "\r")
		if line == "SSMM_DONE" {
			if fmt.Sprintf("%x", hash.Sum(nil)) != want {
				return fmt.Errorf("download checksum mismatch")
			}
			return nil
		}
		if msg, ok := strings.CutPrefix(line, "SSMM_ERROR "); ok {
			return fmt.Errorf("ECS copy: %q", msg)
		}
		data, err := base64.StdEncoding.DecodeString(line)
		if err != nil {
			return fmt.Errorf("invalid base64 data from ECS")
		}
		if _, err := out.Write(data); err != nil {
			return err
		}
	}
	return fmt.Errorf("incomplete ECS download")
}
