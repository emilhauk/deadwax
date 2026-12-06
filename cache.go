package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const apiTTL = 5 * time.Minute

var refreshing = make(chan struct{}, 1)

func cacheDir() string {
	d, _ := os.UserCacheDir()
	return filepath.Join(d, "deadwax")
}

func cachePath(group, key string) string {
	sum := sha256.Sum256([]byte(key))
	return filepath.Join(cacheDir(), strings.ReplaceAll(group, "/", "_")+"-"+hex.EncodeToString(sum[:12]))
}

func store(path string, b []byte) {
	os.MkdirAll(filepath.Dir(path), 0o700)
	if os.WriteFile(path+".tmp", b, 0o600) == nil {
		os.Rename(path+".tmp", path)
	}
}

func cached(group, key string, ttl time.Duration, fetch func() ([]byte, error)) ([]byte, error) {
	path := cachePath(group, key)
	if st, err := os.Stat(path); err == nil {
		if b, err := os.ReadFile(path); err == nil {
			if ttl > 0 && time.Since(st.ModTime()) > ttl {
				now := time.Now()
				os.Chtimes(path, now, now)
				go func() {
					refreshing <- struct{}{}
					defer func() { <-refreshing }()
					if b, err := fetch(); err == nil {
						store(path, b)
					}
				}()
			}
			return b, nil
		}
	}
	b, err := fetch()
	if err == nil {
		store(path, b)
	}
	return b, err
}

func dropCache(groups ...string) {
	for _, g := range groups {
		files, _ := filepath.Glob(filepath.Join(cacheDir(), strings.ReplaceAll(g, "/", "_")+"*"))
		for _, f := range files {
			os.Remove(f)
		}
	}
}

func pruneCache() {
	files, _ := filepath.Glob(filepath.Join(cacheDir(), "*"))
	for _, f := range files {
		if st, err := os.Stat(f); err == nil && time.Since(st.ModTime()) > 30*24*time.Hour {
			os.Remove(f)
		}
	}
}
