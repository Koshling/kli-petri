package app

import (
	"context"
	"crypto/sha256"
	"os"
	"path/filepath"
	"testing"
)

func TestArchiveCompleted(t *testing.T) {
	journal := filepath.Join(t.TempDir(), "run.jsonl")
	data := []byte("{\"type\":\"unknown\"}\r\n{damaged}\n{partial")
	if err := os.WriteFile(journal, data, 0600); err != nil {
		t.Fatal(err)
	}
	path, err := ArchiveCompleted(context.Background(), journal)
	if err != nil {
		t.Fatal(err)
	}
	if path != journal+".gz" {
		t.Fatal(path)
	}
	digest := sha256.Sum256(data)
	if err := verifyArchive(context.Background(), path, int64(len(data)), digest); err != nil {
		t.Fatal(err)
	}
	if _, err := ArchiveCompleted(context.Background(), journal); err == nil {
		t.Fatal("existing archive would be overwritten")
	}
	original, err := os.ReadFile(journal)
	if err != nil || sha256.Sum256(original) != digest {
		t.Fatal("original changed", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	raw[len(raw)-8] ^= 1
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := verifyArchive(context.Background(), path, int64(len(data)), digest); err == nil {
		t.Fatal("bad gzip checksum accepted")
	}
}

func TestArchiveCanceled(t *testing.T) {
	journal := filepath.Join(t.TempDir(), "run.jsonl")
	appendJournal(t, journal, "{}\n")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ArchiveCompleted(ctx, journal); err == nil {
		t.Fatal("archiving ignored cancellation")
	}
	files, err := os.ReadDir(filepath.Dir(journal))
	if err != nil || len(files) != 1 {
		t.Fatalf("unfinished archive left on disk: %v %v", files, err)
	}
}
