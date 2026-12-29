package backup

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"
)

func TestArchiveBudgetIsNotEndOfArchive(t *testing.T) {
	var data bytes.Buffer
	tw := tar.NewWriter(&data)
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	budget := &archiveBudget{io.LimitedReader{R: &data, N: 512}}
	if _, err := tar.NewReader(budget).Next(); err != errArchiveBudget {
		t.Fatalf("reading end markers with a short budget: %v", err)
	}
	if data.Len() != 512 {
		t.Fatalf("read beyond budget: %d bytes remain, want 512", data.Len())
	}
}

func TestArchivePayloadCanExceedFraming(t *testing.T) {
	m := newManifest(kindApp, time.Now())
	contents := []string{strings.Repeat("a", 16387), "second file"}
	for i, content := range contents {
		volume := fmt.Sprintf("data%d", i)
		m.Files = append(m.Files, manifestFile{
			Name: volumeFile(volume), Volume: volume, Size: int64(len(content)),
			SHA256: fmt.Sprintf("%x", sha256.Sum256([]byte(content))),
		})
	}

	var data bytes.Buffer
	if err := pack(t.Context(), &data, m, func(i int) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader(contents[i])), nil
	}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := peek(bytes.NewReader(data.Bytes()), kindApp); err != nil {
		t.Fatal(err)
	}
	i := 0
	if _, err := unpack(t.Context(), &data, kindApp, nil, func(_ manifestFile, r io.Reader) error {
		got, err := io.ReadAll(r)
		if err == nil && string(got) != contents[i] {
			t.Errorf("entry %d did not match the original content", i)
		}
		i++
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if i != len(contents) {
		t.Fatalf("read %d files, want %d", i, len(contents))
	}
}
