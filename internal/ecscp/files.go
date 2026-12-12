package ecscp

import (
	"archive/tar"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
)

type Request struct {
	Local, Remote       string
	Download, Recursive bool
}

func Parse(src, dst string, recursive bool) (Request, error) {
	download := strings.HasPrefix(src, ":")
	if download == strings.HasPrefix(dst, ":") {
		return Request{}, fmt.Errorf("prefix exactly one container path with ':'")
	}
	if download {
		src, dst = dst, src
	}
	remote := strings.TrimPrefix(dst, ":")
	if src == "" || remote == "" || strings.ContainsAny(src+remote, "\x00\r\n") {
		return Request{}, fmt.Errorf("invalid copy path")
	}
	if !path.IsAbs(remote) {
		remote = "./" + remote
	}
	return Request{Local: src, Remote: remote, Download: download, Recursive: recursive}, nil
}

func (r Request) sourceName() (string, error) {
	if r.Download {
		name := path.Base(r.Remote)
		if name == "." || name == ".." || name == "/" {
			return "", fmt.Errorf("specify a named source")
		}
		return name, nil
	}
	abs, err := filepath.Abs(r.Local)
	if err != nil {
		return "", err
	}
	name := filepath.Base(abs)
	if name == "/" {
		return "", fmt.Errorf("specify a named source")
	}
	return name, nil
}

func archive(dir string, w *os.File) error {
	staging, err := w.Stat()
	if err != nil {
		return err
	}
	tw := tar.NewWriter(w)
	err = filepath.WalkDir(dir, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if file == dir {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if os.SameFile(staging, info) {
			return nil
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported file type: %s", file)
		}
		h, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		h.Name, err = filepath.Rel(dir, file)
		if err != nil {
			return err
		}
		h.ModTime = h.ModTime.Truncate(time.Second)
		h.Mode = int64(info.Mode().Perm())
		h.Uid, h.Gid = 0, 0
		h.Uname, h.Gname = "", ""
		if err = tw.WriteHeader(h); err != nil || info.IsDir() {
			return err
		}
		f, err := os.Open(file)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = io.Copy(tw, f)
		return err
	})
	if err != nil {
		return err
	}
	return tw.Close()
}

func extract(dir string, r io.Reader) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close()
	tr := tar.NewReader(r)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if !filepath.IsLocal(h.Name) {
			return fmt.Errorf("invalid archive path %q", h.Name)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := root.MkdirAll(h.Name, 0700); err != nil {
				return err
			}
		case tar.TypeReg:
			if err := root.MkdirAll(filepath.Dir(h.Name), 0700); err != nil {
				return err
			}
			f, err := root.OpenFile(h.Name, os.O_CREATE|os.O_WRONLY|os.O_EXCL, 0600|os.FileMode(h.Mode)&0100)
			if err != nil {
				return err
			}
			_, copyErr := io.Copy(f, tr)
			closeErr := f.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		default:
			return fmt.Errorf("unsupported archive entry %q", h.Name)
		}
	}
}

func (r Request) destination(name string) (string, error) {
	dst := r.Local
	if fi, err := os.Stat(dst); err == nil && fi.IsDir() {
		dst = filepath.Join(dst, name)
	}
	fi, err := os.Lstat(dst)
	if err == nil && (r.Recursive || !fi.Mode().IsRegular()) {
		return "", fmt.Errorf("destination already exists or is not a regular file: %s", dst)
	}
	if err != nil && !os.IsNotExist(err) {
		return "", err
	}
	return dst, nil
}
