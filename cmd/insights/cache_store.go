package main

import (
	"bytes"
	"database/sql"
	"encoding/gob"
	"errors"
	"fmt"
	"hash/crc32"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// 索引与数据同一事务提交。清单还用于检测缺失块，不能把缺失当成零。
type cacheIndex struct {
	Header             CacheFile
	Files              map[string][2]int64
	Days               map[string]bool
	Projects, Sessions map[string][]string
}

func indexedCache(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	var magic [16]byte
	_, err = io.ReadFull(f, magic[:])
	return err == nil && string(magic[:]) == "SQLite format 3\x00"
}

func openBlocks(path string, write bool) (*sql.DB, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	p := filepath.ToSlash(abs)
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	mode := "ro"
	if write {
		mode = "rwc"
	}
	u := url.URL{Scheme: "file", Path: p, RawQuery: "mode=" + mode + "&_pragma=busy_timeout(5000)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

var errCacheBlock = errors.New("缓存块损坏或缺失")

func readBlock(tx *sql.Tx, kind, day, name string, dst any) error {
	var data []byte
	var check uint32
	if err := tx.QueryRow("SELECT data,crc FROM blocks WHERE kind=? AND day=? AND name=?", kind, day, name).Scan(&data, &check); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("%w: %s %s %s", errCacheBlock, kind, day, name)
		}
		return err
	}
	if crc32.ChecksumIEEE(data) != check {
		return fmt.Errorf("%w: %s %s %s", errCacheBlock, kind, day, name)
	}
	if err := gob.NewDecoder(bytes.NewReader(data)).Decode(dst); err != nil {
		return fmt.Errorf("%w: %v", errCacheBlock, err)
	}
	return nil
}

type blockWriter struct {
	db        *sql.DB
	tx        *sql.Tx
	path, tmp string
	index     cacheIndex
}

func beginBlocks(path string) (*blockWriter, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return nil, err
	}
	w := &blockWriter{path: path}
	target := path
	if !indexedCache(path) {
		f, err := os.CreateTemp(filepath.Dir(path), ".cache-*.tmp")
		if err != nil {
			return nil, err
		}
		w.tmp = f.Name()
		target = w.tmp
		if err = f.Close(); err != nil {
			w.close()
			return nil, err
		}
	}
	var err error
	w.db, err = openBlocks(target, true)
	if err == nil {
		_, err = w.db.Exec("PRAGMA journal_mode=WAL")
	}
	if err == nil {
		w.tx, err = w.db.Begin()
	}
	if err == nil {
		_, err = w.tx.Exec(`CREATE TABLE IF NOT EXISTS blocks(kind TEXT,day TEXT,name TEXT,crc INTEGER NOT NULL,data BLOB NOT NULL,PRIMARY KEY(kind,day,name)) WITHOUT ROWID;
 CREATE TEMP TABLE active(name TEXT PRIMARY KEY) WITHOUT ROWID`)
	}
	if err != nil {
		w.close()
		return nil, err
	}
	return w, nil
}

func (w *blockWriter) close() {
	if w.tx != nil {
		w.tx.Rollback()
	}
	if w.db != nil {
		w.db.Close()
	}
	if w.tmp != "" {
		os.Remove(w.tmp)
	}
}

func (w *blockWriter) put(kind, day, name string, v any) error {
	var buf bytes.Buffer
	if err := gob.NewEncoder(&buf).Encode(v); err != nil {
		return err
	}
	data := buf.Bytes()
	_, err := w.tx.Exec(`INSERT INTO blocks VALUES(?,?,?,?,?) ON CONFLICT(kind,day,name) DO UPDATE SET crc=excluded.crc,data=excluded.data`, kind, day, name, crc32.ChecksumIEEE(data), data)
	return err
}

func (w *blockWriter) file(info projectFileInfo, f *ProjectFileCache) error {
	name := info.RelPath
	if f != nil {
		if err := w.put("file", "", name, f); err != nil {
			return err
		}
	}
	if w.index.Files == nil {
		w.index.Files = make(map[string][2]int64)
	}
	w.index.Files[name] = [2]int64{info.Size, info.ModTime}
	_, err := w.tx.Exec("INSERT INTO active VALUES(?)", name)
	return err
}

func cacheSummary(c *CacheFile) CacheFile {
	h := *c
	h.ProjectFiles = nil
	h.DailyRuntime = nil
	h.DailyProjectRuntime = nil
	h.DailySessionRuntime = nil
	return h
}

func (w *blockWriter) publish(c *CacheFile) error {
	if _, err := w.tx.Exec(`DELETE FROM blocks WHERE kind='file' AND name NOT IN (SELECT name FROM active);
 DELETE FROM blocks WHERE kind IN ('day','project','session')`); err != nil {
		return err
	}
	w.index.Header = cacheSummary(c)
	w.index.Days = map[string]bool{}
	for day, v := range c.DailyRuntime {
		if err := w.put("day", day, "", &v); err != nil {
			return err
		}
		w.index.Days[day] = true
	}
	w.index.Projects = map[string][]string{}
	w.index.Sessions = map[string][]string{}
	for _, series := range []struct {
		kind string
		rows map[string]map[string]ProjectFileAggregate
		keys map[string][]string
	}{
		{"project", c.DailyProjectRuntime, w.index.Projects}, {"session", c.DailySessionRuntime, w.index.Sessions},
	} {
		for day, items := range series.rows {
			for name, v := range items {
				if err := w.put(series.kind, day, name, &v); err != nil {
					return err
				}
				series.keys[day] = append(series.keys[day], name)
			}
		}
	}
	if err := w.put("index", "", "", &w.index); err != nil {
		return err
	}
	if err := w.tx.Commit(); err != nil {
		return err
	}
	if err := w.db.Close(); err != nil {
		return err
	}
	if w.tmp != "" {
		if err := os.Rename(w.tmp, w.path); err != nil {
			return err
		}
		w.tmp = ""
	}
	return nil
}

type blockQuery struct {
	headerOnly, files, all, projects bool
	window                           TimeRange
	project, session                 string
}

func loadBlocks(path string, q blockQuery) (*CacheFile, error) {
	db, err := openBlocks(path, false)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	var idx cacheIndex
	if err = readBlock(tx, "index", "", "", &idx); err != nil {
		return nil, err
	}
	h := &idx.Header
	if q.headerOnly {
		h.storePath = path
		h.fileIndex = idx.Files
		return h, nil
	}
	if q.files {
		h.ProjectFiles = map[string]*ProjectFileCache{}
		for key := range idx.Files {
			var f ProjectFileCache
			if err = readBlock(tx, "file", "", key, &f); err != nil {
				return nil, err
			}
			h.ProjectFiles[key] = &f
		}
	}
	inRange := func(day string) bool {
		if q.all {
			return true
		}
		t, err := parseDateOnly(day)
		return err == nil && q.window.Contains(t)
	}
	h.DailyRuntime = map[string]ProjectFileAggregate{}
	for day := range idx.Days {
		if !inRange(day) {
			continue
		}
		var v ProjectFileAggregate
		if err = readBlock(tx, "day", day, "", &v); err != nil {
			return nil, err
		}
		h.DailyRuntime[day] = v
	}
	h.DailyProjectRuntime = map[string]map[string]ProjectFileAggregate{}
	h.DailySessionRuntime = map[string]map[string]ProjectFileAggregate{}
	for _, series := range []struct {
		kind, filter string
		keys         map[string][]string
		out          map[string]map[string]ProjectFileAggregate
	}{
		{"project", q.project, idx.Projects, h.DailyProjectRuntime}, {"session", q.session, idx.Sessions, h.DailySessionRuntime},
	} {
		for day, names := range series.keys {
			if !inRange(day) {
				continue
			}
			for _, name := range names {
				if !q.all && !(series.kind == "project" && q.projects) && (series.filter == "" || !matchContains(series.filter, name)) {
					continue
				}
				var v ProjectFileAggregate
				if err = readBlock(tx, series.kind, day, name, &v); err != nil {
					return nil, err
				}
				if series.out[day] == nil {
					series.out[day] = map[string]ProjectFileAggregate{}
				}
				series.out[day][name] = v
			}
		}
	}
	if !q.all {
		h.sessionKeys = idx.Sessions
	}
	return h, nil
}

func loadCacheHeader(path string) (*CacheFile, error) {
	if indexedCache(path) {
		return loadBlocks(path, blockQuery{headerOnly: true})
	}
	return LoadCacheFile(path)
}

func (c *CacheFile) materialize(q blockQuery) (*CacheFile, error) {
	if c == nil {
		return nil, nil
	}
	if len(c.sources) > 0 {
		var merged *CacheFile
		for _, source := range c.sources {
			part, err := source.materialize(q)
			if err != nil {
				return nil, err
			}
			merged = mergeCacheFiles(merged, part)
		}
		merged.Provider, merged.BuildID = c.Provider, c.BuildID
		return merged, nil
	}
	if c.storePath == "" {
		return c, nil
	}
	loaded, err := loadBlocks(c.storePath, q)
	if errors.Is(err, errCacheBlock) {
		// 查询事务已关闭。用文件块再聚合一次，避免在同一事务内读写升级。
		lock, lockErr := acquireCacheBuildLock(c.storePath)
		if lockErr != nil {
			return nil, lockErr
		}
		defer lock.release()
		if loaded, err = loadBlocks(c.storePath, q); errors.Is(err, errCacheBlock) {
			latest, loadErr := loadCacheHeader(c.storePath)
			if loadErr != nil {
				return nil, loadErr
			}
			if latest.Provider != c.Provider || !sameDataDir(latest.DataDir, c.DataDir) {
				return nil, err
			}
			builder := CacheBuilder{CachePath: c.storePath, Provider: Provider(c.Provider), DataDir: c.DataDir}
			if _, err = builder.buildFullCache(latest); err != nil {
				return nil, err
			}
			loaded, err = loadBlocks(c.storePath, q)
		}
	}
	if err == nil && (loaded.Provider != c.Provider || !sameDataDir(loaded.DataDir, c.DataDir) || loaded.BashRulesHash != c.BashRulesHash || loaded.Version != c.Version || loaded.DayZone != c.DayZone) {
		return nil, fmt.Errorf("缓存来源已切换，请重新查询")
	}
	return loaded, err
}

func rangeForBlocks(tf TimeFilter) (r TimeRange) {
	if tf.Start != nil {
		r.Start = *tf.Start
	}
	if tf.End != nil {
		r.End = *tf.End
	}
	return
}

func cacheWorkerLimit(free uint64) int {
	if free == 0 {
		return 2
	}
	return int(min(4, max(1, free/(1<<30))))
}
