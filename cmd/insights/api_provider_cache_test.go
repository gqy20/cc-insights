package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLoadStaleProviderCache(t *testing.T) {
	config := Config{
		Provider: ProviderClaude,
		DataDir:  t.TempDir(),
		CacheDir: t.TempDir(),
	}
	rulesHash, err := currentBashRulesHash()
	if err != nil {
		t.Fatalf("bash rules hash: %v", err)
	}
	cache := &CacheFile{
		Version:       CacheVersion,
		DayZone:       dailyZoneKey(),
		Provider:      string(ProviderClaude),
		DataDir:       config.DataDir,
		BashRulesHash: rulesHash,
		LastUpdate:    time.Now().Add(-time.Hour),
	}
	path := cachePathForConfig(config)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatalf("mkdir cache dir: %v", err)
	}
	if err := cache.Save(path); err != nil {
		t.Fatalf("save stale cache: %v", err)
	}

	got, ok := loadStaleProviderCache(config, ProviderClaude)
	if !ok || got == nil || got.DataDir != config.DataDir {
		t.Fatalf("got=%+v ok=%v, want stale cache", got, ok)
	}

	wrongProvider := config
	wrongProvider.DataDir = t.TempDir()
	if _, ok := loadStaleProviderCache(wrongProvider, ProviderCodex); ok {
		t.Fatal("wrong provider should not load stale cache")
	}

	mismatch := cache
	mismatch.BashRulesHash = "stale-rules"
	if err := mismatch.Save(path); err != nil {
		t.Fatalf("save mismatched cache: %v", err)
	}
	if _, ok := loadStaleProviderCache(config, ProviderClaude); ok {
		t.Fatal("rules hash mismatch should not load stale cache")
	}
}
