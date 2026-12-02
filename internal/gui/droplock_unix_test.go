//go:build !windows

package gui

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Folders of dropped files that no running mcconv holds are removed when
// mcconv starts; a locked one, or a new one not locked yet, stays.
func TestRemoveStaleDrops(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	mk := func(name string) string {
		d := filepath.Join(tmp, name)
		if err := os.MkdirAll(filepath.Join(d, "w1"), 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(d, "w1", "a.zip"), []byte("PK"), 0o644)
		return d
	}
	inUse := mk("mcconv-drop-1")
	unlock := lockDropDir(inUse)
	defer unlock()
	left := mk("mcconv-drop-2")
	lockDropDir(left)() // locked once, by a mcconv that has ended
	oldNoLock := mk("mcconv-drop-3")
	past := time.Now().Add(-2 * staleDropAge)
	os.Chtimes(oldNoLock, past, past)
	newNoLock := mk("mcconv-drop-4")
	other := mk("something-else")
	os.Chtimes(other, past, past)

	removeStaleDrops()
	for d, keep := range map[string]bool{inUse: true, left: false, oldNoLock: false, newNoLock: true, other: true} {
		_, err := os.Stat(d)
		if kept := err == nil; kept != keep {
			t.Errorf("%s: kept %v, want %v", filepath.Base(d), kept, keep)
		}
	}
}
