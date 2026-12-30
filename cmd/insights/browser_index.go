package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

var browserIndexMu sync.Mutex
var browserProviders = []Provider{ProviderCodex, ProviderClaude, ProviderDsh}

func loadBrowserEvents(config Config, provider Provider) ([]browserEvent, error) {
	root := config.DataDir
	if !config.DataDirExplicit {
		root = defaultDataDirForProvider(provider)
	}
	if _, err := os.Stat(root); err != nil {
		if os.IsNotExist(err) && !config.DataDirExplicit {
			return nil, nil
		}
		return nil, err
	}
	files, err := listLogFileInfos(provider, root)
	if err != nil {
		return nil, err
	}
	dir := providerCacheDir(config.CacheDir, provider)
	if err = os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, "browser.db")
	browserIndexMu.Lock()
	defer browserIndexMu.Unlock()
	lock, err := acquireCacheBuildLock(path)
	if err != nil {
		return nil, err
	}
	defer lock.release()
	db, err := openBlocks(path, true)
	if err != nil {
		return nil, err
	}
	defer db.Close()
	if _, err = db.Exec(`CREATE TABLE IF NOT EXISTS browser_files(path TEXT PRIMARY KEY, size INTEGER, stamp INTEGER, events BLOB)`); err != nil {
		return nil, err
	}
	tx, err := db.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	rows, err := tx.Query("SELECT path,size,stamp,events FROM browser_files")
	if err != nil {
		return nil, err
	}
	type entry struct {
		size, stamp int64
		raw         []byte
	}
	index := map[string]entry{}
	for rows.Next() {
		var key string
		var v entry
		if err = rows.Scan(&key, &v.size, &v.stamp, &v.raw); err != nil {
			rows.Close()
			return nil, err
		}
		index[key] = v
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	var out []browserEvent
	seen := map[string]int{}
	var version int
	if err = tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return nil, err
	}
	schema := 1
	if provider == ProviderDsh {
		schema = 2 // 排除 seeded 子会话复制的父日志。
	}
	if version != schema {
		if _, err = tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", schema)); err != nil {
			return nil, err
		}
	}
	for _, f := range files {
		key := f.AbsPath
		prior, ok := index[key]
		delete(index, key)
		var events []browserEvent
		if version != schema || !ok || prior.size != f.Size || prior.stamp != f.ModTime || json.Unmarshal(prior.raw, &events) != nil {
			events, err = scanBrowserLog(provider, key)
			if err != nil {
				return nil, fmt.Errorf(tr("%s 日志读取失败: %w"), provider, err)
			}
			raw, err := json.Marshal(events)
			if err != nil {
				return nil, err
			}
			if _, err = tx.Exec("INSERT OR REPLACE INTO browser_files VALUES(?,?,?,?)", key, f.Size, f.ModTime, raw); err != nil {
				return nil, err
			}
		}
		// 分支会话可能复制父会话事件，仅按调用 ID 与时间戳同时匹配去重。
		for _, e := range events {
			if e.Identity != "" {
				if i, exists := seen[e.Identity]; exists {
					if out[i].Status == "unknown" || e.Status == "failed" {
						out[i].Status = e.Status
					}
					continue
				}
				seen[e.Identity] = len(out)
			}
			out = append(out, e)
		}
	}
	for key := range index {
		if _, err = tx.Exec("DELETE FROM browser_files WHERE path=?", key); err != nil {
			return nil, err
		}
	}
	return out, tx.Commit()
}
