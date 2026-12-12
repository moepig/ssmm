package ecscp

import (
	"archive/tar"
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/uncho/ssmm/internal/execplan"
)

type playback string

func (p playback) Run(_ context.Context, _ execplan.ProcessSpec, streams execplan.Streams) (execplan.ProcessResult, error) {
	_, err := fmt.Fprint(streams.Stdout, string(p))
	return execplan.ProcessResult{Started: true}, err
}

func TestFailedDownloadPreservesDestination(t *testing.T) {
	for _, tc := range []struct{ name, output, want string }{
		{"mismatch", "SSMM_DATA bad\r\nYWJj\r\nSSMM_DONE\r\n", "checksum mismatch"},
		{"interrupted", "SSMM_DATA bad\nYWJj\n", "incomplete"},
		{"invalid", "SSMM_DATA bad\n!\nSSMM_DONE\n", "invalid base64"},
		{"remote error", "session banner\nSSMM_ERROR no permission\n", "no permission"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			dst := filepath.Join(dir, "existing")
			if err := os.WriteFile(dst, []byte("original"), 0600); err != nil {
				t.Fatal(err)
			}
			tr := Transfer{Runner: playback(tc.output), AWS: "/aws"}
			err := tr.Copy(t.Context(), Request{Local: dst, Remote: "/data", Download: true})
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("unexpected error: %v", err)
			}
			data, err := os.ReadFile(dst)
			if err != nil || string(data) != "original" {
				t.Fatalf("destination changed: %q, %v", data, err)
			}
			if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
				t.Fatalf("staging files left: %v, %v", entries, err)
			}
		})
	}
}

func TestExtractRejectsUnsafeEntries(t *testing.T) {
	for _, h := range []tar.Header{
		{Name: "../outside", Typeflag: tar.TypeReg},
		{Name: "/absolute", Typeflag: tar.TypeReg},
		{Name: "link", Linkname: "../outside", Typeflag: tar.TypeSymlink},
		{Name: "hardlink", Linkname: "other", Typeflag: tar.TypeLink},
	} {
		var buf bytes.Buffer
		tw := tar.NewWriter(&buf)
		if err := tw.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
		if err := extract(t.TempDir(), &buf); err == nil {
			t.Errorf("accepted %q", h.Name)
		}
	}
}

func TestCopyPathValidation(t *testing.T) {
	for _, args := range [][2]string{{"a", "b"}, {":a", ":b"}, {":", "b"}, {"a", ":\n"}, {"", ":remote"}} {
		if _, err := Parse(args[0], args[1], false); err == nil {
			t.Errorf("accepted %q", args)
		}
	}
}
