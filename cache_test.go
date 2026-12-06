package main

import (
	"os"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	dir, _ := os.MkdirTemp("", "deadwax-test")
	os.Setenv("XDG_CACHE_HOME", dir)
	os.Setenv("XDG_RUNTIME_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestCached(t *testing.T) {
	calls := 0
	fetch := func() ([]byte, error) { calls++; return []byte{byte('0' + calls)}, nil }
	get := func() string { b, _ := cached("a/b", "k", time.Hour, fetch); return string(b) }

	if get() != "1" || get() != "1" || calls != 1 {
		t.Fatalf("fresh entry refetched: %d calls", calls)
	}
	old := time.Now().Add(-2 * time.Hour)
	os.Chtimes(cachePath("a/b", "k"), old, old)
	if get() != "1" {
		t.Fatal("stale entry was not served")
	}
	for i := 0; calls < 2 && i < 100; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(20 * time.Millisecond)
	if get() != "2" {
		t.Fatalf("stale entry was not refreshed: %d calls", calls)
	}
	dropCache("a/")
	if get() != "3" {
		t.Fatal("dropped entry was served")
	}
}
