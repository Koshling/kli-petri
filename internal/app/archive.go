package app

import (
	"compress/gzip"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// ArchiveCompleted copies a journal whose writer the caller has stopped.
// File checks detect concurrent changes during the operation.
func ArchiveCompleted(ctx context.Context, path string) (string, error) {
	if !strings.EqualFold(filepath.Ext(path), ".jsonl") {
		return "", fmt.Errorf("archive requires a JSONL journal")
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("archive requires a regular file")
	}
	source, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer source.Close()
	checkSource := func() error {
		current, err := os.Stat(path)
		if err != nil {
			return err
		}
		opened, err := source.Stat()
		if err != nil {
			return err
		}
		for _, state := range []os.FileInfo{current, opened} {
			if !os.SameFile(info, state) || info.Size() != state.Size() || !info.ModTime().Equal(state.ModTime()) {
				return fmt.Errorf("journal changed during archiving")
			}
		}
		return nil
	}
	if err := checkSource(); err != nil {
		return "", err
	}
	final := path + ".gz"
	partial, err := os.CreateTemp(filepath.Dir(path), ".petri-archive-*.tmp")
	if err != nil {
		return "", err
	}
	defer os.Remove(partial.Name())
	defer partial.Close()
	zip := gzip.NewWriter(partial)
	digest := sha256.New()
	n, copyErr := io.Copy(io.MultiWriter(zip, digest), cancelReader{ctx, io.LimitReader(source, info.Size())})
	if err := errors.Join(copyErr, zip.Close()); err != nil {
		return "", err
	}
	if n != info.Size() {
		return "", io.ErrUnexpectedEOF
	}
	if err := partial.Close(); err != nil {
		return "", err
	}
	if err := verifyArchive(ctx, partial.Name(), n, [32]byte(digest.Sum(nil))); err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if err := checkSource(); err != nil {
		return "", err
	}
	// Publish only a verified file and fail if the destination already exists.
	if err := os.Link(partial.Name(), final); err != nil {
		return "", err
	}
	return final, nil
}

func verifyArchive(ctx context.Context, path string, size int64, want [32]byte) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zip, err := gzip.NewReader(f)
	if err != nil {
		return err
	}
	defer zip.Close()
	digest := sha256.New()
	n, err := io.Copy(digest, cancelReader{ctx, zip})
	if err != nil {
		return fmt.Errorf("verify gzip: %w", err)
	}
	if n != size || [32]byte(digest.Sum(nil)) != want {
		return fmt.Errorf("archived content differs from journal")
	}
	return nil
}

type cancelReader struct {
	ctx    context.Context
	source io.Reader
}

func (r cancelReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.source.Read(p)
}
