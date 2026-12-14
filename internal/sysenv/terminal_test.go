package sysenv

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestPrepareVirtualTerminalNonTTY(t *testing.T) {
	var buf bytes.Buffer
	ok, cleanup := PrepareVirtualTerminal(&buf)
	if ok {
		t.Fatal("expected bytes.Buffer not to be a virtual terminal")
	}
	if cleanup == nil {
		t.Fatal("expected non-nil cleanup function")
	}
	cleanup()

	ok, cleanup = PrepareVirtualTerminal(nil)
	if ok {
		t.Fatal("expected nil writer not to be a virtual terminal")
	}
	cleanup()

	filePath := filepath.Join(t.TempDir(), "redirect.txt")
	f, err := os.Create(filePath)
	if err != nil {
		t.Fatalf("create file: %v", err)
	}
	defer f.Close()
	ok, cleanup = PrepareVirtualTerminal(f)
	if ok {
		t.Fatal("expected regular file not to be a virtual terminal")
	}
	cleanup()
}
