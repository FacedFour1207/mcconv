package update

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWorldInUse(t *testing.T) {
	dir := t.TempDir()
	lock := filepath.Join(dir, "session.lock")
	if err := os.WriteFile(lock, []byte{0xe2, 0x98, 0x83}, 0o644); err != nil {
		t.Fatal(err)
	}
	if WorldInUse(dir) {
		t.Fatal("a free world is reported in use")
	}
	// the game holds a lock on session.lock while the world is open
	f, err := os.OpenFile(lock, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ol := new(windows.Overlapped)
	if err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK, 0, ^uint32(0), ^uint32(0), ol); err != nil {
		t.Fatal(err)
	}
	if !WorldInUse(dir) {
		t.Error("a locked world is not reported in use")
	}
	windows.UnlockFileEx(windows.Handle(f.Fd()), 0, ^uint32(0), ^uint32(0), ol)
	if WorldInUse(dir) {
		t.Error("still in use after unlocking")
	}
	// Bedrock: db/LOCK opened without sharing
	os.MkdirAll(filepath.Join(dir, "db"), 0o755)
	p, _ := windows.UTF16PtrFromString(filepath.Join(dir, "db", "LOCK"))
	h, err := windows.CreateFile(p, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil, windows.CREATE_ALWAYS, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !WorldInUse(dir) {
		t.Error("an open Bedrock world is not reported in use")
	}
	windows.CloseHandle(h)
	if WorldInUse(dir) {
		t.Error("Bedrock world still in use after closing")
	}
}
