package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestIndexedWindowIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "cache.db")
	w, err := beginBlocks(path)
	if err != nil {
		t.Fatal(err)
	}
	defer w.close()
	a, b := "2026-01-01", "2026-01-02"
	c := &CacheFile{
		DailyStats:          map[string]*DayAggregate{a: {MessageCount: 3}, b: {MessageCount: 7}},
		DailyRuntime:        map[string]ProjectFileAggregate{a: {}, b: {}},
		DailyProjectRuntime: map[string]map[string]ProjectFileAggregate{a: {"Demo": {}, "other": {}}},
		DailySessionRuntime: map[string]map[string]ProjectFileAggregate{a: {"shared": {}, "one": {}}, b: {"shared": {}}},
	}
	if err = w.publish(c); err != nil {
		t.Fatal(err)
	}
	header, err := loadCacheHeader(path)
	if err != nil || header.DailyRuntime != nil {
		t.Fatal("header", err)
	}
	result, err := header.materialize(blockQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if result.QueryByTimeRange(time.Time{}, time.Time{}).TotalSessions != 2 || len(result.DailySessionRuntime) != 0 {
		t.Fatal("distinct session count")
	}
	db, err := openBlocks(path, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("DELETE FROM blocks WHERE day=? OR name='other'", b); err != nil {
		t.Fatal(err)
	}
	day, _ := time.Parse("2006-01-02", a)
	q := blockQuery{window: TimeRange{End: day}, project: "dem", session: "one"}
	got, err := loadBlocks(path, q)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.DailyRuntime) != 1 || len(got.DailyProjectRuntime[a]) != 1 || len(got.DailySessionRuntime[a]) != 1 || got.QueryByTimeRange(time.Time{}, day).TotalSessions != 2 {
		t.Fatal("wrong window")
	}
	if _, err = loadBlocks(path, blockQuery{}); !errors.Is(err, errCacheBlock) {
		t.Fatal("missing day", err)
	}
}

func TestIndexedMigrationRepairAndRollback(t *testing.T) {
	root := t.TempDir()
	dir := createTestDataDir(t, root)
	second := filepath.Join(dir, "projects", "test-project", "second.jsonl")
	if err := os.WriteFile(second, []byte(projectRecordJSON("demo", "two", time.Now())+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "cache.db")
	builder := CacheBuilder{CachePath: path, DataDir: dir, Provider: ProviderClaude}
	if err := builder.BuildFullCache(); err != nil {
		t.Fatal(err)
	}
	original, err := LoadCacheFile(path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(root, "legacy.db")
	original.Version = "4.37"
	if err = original.Save(legacy); err != nil {
		t.Fatal(err)
	}
	builder.CachePath = legacy
	if err = builder.BuildFullCache(); err != nil {
		t.Fatal(err)
	}
	h, err := loadCacheHeader(legacy)
	if err != nil || h.BuildStats.ParsedFiles != 2 || h.BuildStats.ReusedFiles != 0 || h.TotalMessages != original.TotalMessages {
		t.Fatal("migration", err)
	}
	writer, err := beginBlocks(legacy)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.close()
	if _, err = writer.tx.Exec("DELETE FROM blocks"); err != nil {
		t.Fatal(err)
	}
	if _, err = LoadCacheFile(legacy); err != nil {
		t.Fatal("reader observed unfinished writes", err)
	}
	writer.close()
	db, err := openBlocks(legacy, true)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err = db.Exec("UPDATE blocks SET data=X'FF' WHERE kind='file' AND name LIKE '%second.jsonl'"); err != nil {
		t.Fatal(err)
	}
	if _, err = db.Exec("DELETE FROM blocks WHERE kind='day'"); err != nil {
		t.Fatal(err)
	}
	repaired, err := h.materialize(blockQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if repaired.BuildStats.ParsedFiles != 1 || repaired.BuildStats.ReusedFiles != 1 || repaired.TotalMessages != original.TotalMessages {
		t.Fatal("repair", repaired.BuildStats)
	}
	if err = os.Remove(second); err != nil {
		t.Fatal(err)
	}
	if !builder.NeedsRebuild() {
		t.Fatal("deletion not detected")
	}
	if err = builder.BuildFullCache(); err != nil {
		t.Fatal(err)
	}
	last, err := LoadCacheFile(legacy)
	if err != nil || len(last.ProjectFiles) != 1 {
		t.Fatal("deleted file still cached", err)
	}
}

func TestCacheWorkerBudget(t *testing.T) {
	for free, want := range map[uint64]int{0: 2, 1: 1, 2 << 30: 2, 8 << 30: 4} {
		if cacheWorkerLimit(free) != want {
			t.Fatal(free)
		}
	}
}
