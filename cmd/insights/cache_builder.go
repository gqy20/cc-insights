package main

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
)

// CacheBuilder 缓存构建器
type CacheBuilder struct {
	CachePath string // 缓存文件路径
	DataDir   string // 数据目录路径
	Provider  Provider
}

type projectFileInfo struct {
	RelPath string
	AbsPath string
	Size    int64
	ModTime int64
}

type projectFileResult struct {
	Info      projectFileInfo
	Cache     *ProjectFileCache
	Aggregate *ProjectAggregate
}

func sameDataDir(a, b string) bool {
	return filepath.FromSlash(a) == filepath.FromSlash(b)
}

// BuildFullCache 构建完整缓存
func (cb *CacheBuilder) BuildFullCache() error {
	previous, _ := loadCacheHeader(cb.CachePath)
	_, err := cb.buildFullCache(previous)
	return err
}

func logCachePhase(phase string, started time.Time) time.Time {
	var mem runtime.MemStats
	runtime.ReadMemStats(&mem)
	now := time.Now()
	Info(tr("缓存阶段"), "phase", phase, "elapsed_ms", now.Sub(started).Milliseconds(), "heap_mib", mem.HeapAlloc>>20)
	return now
}

func (cb *CacheBuilder) buildFullCache(previous *CacheFile) (*CacheFile, error) {
	buildStartedAt := time.Now()
	buildID := buildStartedAt.UTC().Format("20060102T150405.000000000Z")
	Info(tr("开始构建完整缓存"))

	dataDir := cb.DataDir
	if dataDir == "" {
		dataDir = cfg.DataDir
	}
	provider := resolveProvider(cb.Provider, dataDir)
	rulesHash, err := currentBashRulesHash()
	if err != nil {
		return nil, fmt.Errorf(tr("加载 Bash 规则失败: %w"), err)
	}

	var priorMessages int
	if previous != nil && previous.Provider == string(provider) && sameDataDir(previous.DataDir, dataDir) {
		priorMessages = previous.TotalMessages
	}
	if previous != nil && (!previous.currentCalendar() || previous.BashRulesHash != rulesHash || previous.Provider != string(provider) || !sameDataDir(previous.DataDir, dataDir)) {
		previous = nil
	}

	writer, err := beginBlocks(cb.CachePath)
	if err != nil {
		return nil, err
	}
	defer writer.close()
	aggregate, reused, parsed, err := cb.buildProjectAggregateIncremental(dataDir, previous, writer)
	if err != nil {
		return nil, fmt.Errorf(tr("解析项目数据失败: %w"), err)
	}
	if reused > 0 || parsed > 0 {
		Info(tr("项目文件处理完成"), "reused", reused, "parsed", parsed)
	}

	phaseStart := logCachePhase("aggregate", buildStartedAt)
	// 数据护栏：重建结果为空但旧缓存有数据时拒绝落盘，
	// 防御并发/异常路径把好缓存清成空缓存（要清空请删除缓存文件或 force）。
	if aggregate.EmptyMessages() && priorMessages > 0 {
		return nil, fmt.Errorf(tr("重建结果为空（0 消息）但旧缓存有 %d 条，拒绝覆盖；如确需清空请手动删除缓存文件"), priorMessages)
	}

	// 从已解析的 aggregate 中提取会话统计（无需重新遍历 projects 文件）
	sessionStats, _ := extractSessionStatsFromAggregate(aggregate)

	// 计算总消息数（从每日活动汇总）
	totalMessages := 0
	for _, count := range aggregate.DailyActivity {
		totalMessages += count
	}

	// 创建缓存结构
	cache := &CacheFile{
		Version:       CacheVersion,
		DayZone:       dailyZoneKey(),
		Provider:      string(provider),
		DataDir:       dataDir,
		LastUpdate:    time.Now(),
		TimeRange:     TimeRange{},
		BuildID:       buildID,
		BashRulesHash: rulesHash,
		BuildStats: &CacheBuildStats{
			BuildID:       buildID,
			BuiltAt:       buildStartedAt.Format(time.RFC3339),
			TotalFiles:    reused + parsed,
			ReusedFiles:   reused,
			ParsedFiles:   parsed,
			BashRulesHash: rulesHash,
		},
		DailyStats:          make(map[string]*DayAggregate),
		TotalMessages:       totalMessages,
		TotalSessions:       sessionStats.TotalSessions,
		ProjectStats:        make(map[string]*ProjectStatItem),
		ModelUsage:          make(map[string]*ModelUsageItem),
		RuntimeToolSignals:  make(map[string]int),
		ToolStats:           make(map[string]*ToolStatItem),
		ToolAnalysis:        aggregate.ToolAnalysis,
		SkillAnalysis:       aggregate.SkillAnalysis,
		FailureAnalysis:     aggregate.FailureAnalysis,
		SessionAnalysis:     aggregate.SessionAnalysis,
		EventAnalysis:       aggregate.EventAnalysis,
		AgentAnalysis:       aggregate.AgentAnalysis,
		CommandAnalysis:     aggregate.CommandAnalysis,
		CostAnalysis:        aggregate.CostAnalysis,
		FileAnalysis:        aggregate.FileAnalysis,
		TaskPlanAnalysis:    aggregate.TaskPlanAnalysis,
		ToolPerformance:     aggregate.ToolPerformance,
		DailyRuntime:        make(map[string]ProjectFileAggregate, len(aggregate.DailyRuntime)),
		DailyProjectRuntime: make(map[string]map[string]ProjectFileAggregate, len(aggregate.DailyProjectRuntime)),
		DailySessionRuntime: make(map[string]map[string]ProjectFileAggregate, len(aggregate.DailySessionRuntime)),
	}
	// 命令分层在 finalize 后一次性压平；查询期只做日期过滤与跨渠道归一。
	cache.CommandStrata = buildCommandStrataFromAggregate(aggregate)
	for date, runtimeAgg := range aggregate.DailyRuntime {
		if runtimeAgg != nil {
			cache.DailyRuntime[date] = aggregateToProjectFileAggregateWithDaily(runtimeAgg, false)
		}
	}
	for date, projects := range aggregate.DailyProjectRuntime {
		for project, runtimeAgg := range projects {
			if runtimeAgg == nil {
				continue
			}
			if cache.DailyProjectRuntime[date] == nil {
				cache.DailyProjectRuntime[date] = make(map[string]ProjectFileAggregate)
			}
			cache.DailyProjectRuntime[date][project] = aggregateToProjectFileAggregateWithDaily(runtimeAgg, false)
		}
	}
	aggregate.DailyProjectRuntime = nil
	for date, sessions := range aggregate.DailySessionRuntime {
		for sessionID, runtimeAgg := range sessions {
			if runtimeAgg == nil {
				continue
			}
			if cache.DailySessionRuntime[date] == nil {
				cache.DailySessionRuntime[date] = make(map[string]ProjectFileAggregate)
			}
			cache.DailySessionRuntime[date][sessionID] = aggregateToProjectFileAggregateWithDaily(runtimeAgg, false)
		}
	}
	aggregate.DailySessionRuntime = nil
	// 填充 HourlyStats
	for i := 0; i < 24; i++ {
		count := aggregate.HourlyCounts[i]
		if count > 0 {
			cache.HourlyStats[i] = HourAggregate{
				Hour:         i,
				MessageCount: count,
				SessionCount: 0,
			}
		}
	}

	// 填充 WeekdayStats
	for i := 0; i < 7; i++ {
		cache.WeekdayStats[i] = aggregate.WeekdayStats.WeekdayData[i]
	}

	// 跨午夜的用量事件或工具调用可能出现在没有助手消息的日期。
	dates := make(map[string]bool, len(aggregate.DailyActivity))
	for date := range aggregate.DailyActivity {
		dates[date] = true
	}
	for date := range aggregate.DailyModelTokens {
		dates[date] = true
	}
	for date, runtime := range aggregate.DailyRuntime {
		if runtime != nil && len(runtime.ToolStats) > 0 {
			dates[date] = true
		}
	}
	for date := range dates {
		sessionCount := 0
		if sessionStats != nil && sessionStats.DailySessionMap != nil {
			sessionCount = sessionStats.DailySessionMap[date]
		}
		// 当日工具调用数：从日级 runtime 快照的工具统计求和
		toolCallCount := 0
		if runtimeSnapshot, ok := aggregate.DailyRuntime[date]; ok {
			for _, toolStat := range runtimeSnapshot.ToolStats {
				toolCallCount += toolStat.CallCount
			}
		}
		cache.DailyStats[date] = &DayAggregate{
			Date:          date,
			MessageCount:  aggregate.DailyActivity[date],
			SessionCount:  sessionCount,
			ToolCallCount: toolCallCount,
			HourlyCounts:  aggregate.DailyHourlyCounts[date],
			ProjectCounts: copyIntMap(aggregate.DailyProjectCounts[date]),
			ModelCounts:   copyIntMap(aggregate.DailyModelCounts[date]),
			ModelTokens:   copyIntMap(aggregate.DailyModelTokens[date]),
		}
	}

	// 填充 ProjectStats（直接使用 map，已去重）
	for _, proj := range aggregate.ProjectStats {
		cache.ProjectStats[proj.Project] = proj
	}

	// 填充 ModelUsage（直接使用 map，已去重）
	for _, mu := range aggregate.ModelUsage {
		cache.ModelUsage[mu.Model] = mu
	}

	// 填充工具调用分析
	for _, tool := range aggregate.ToolAnalysis.Tools {
		toolCopy := tool
		cache.ToolStats[tool.Tool] = &toolCopy
		if server, name, ok := splitRuntimeMCPToolName(tool.Tool); ok {
			cache.RuntimeToolSignals[server+"::"+name] = tool.CallCount
		}
	}
	if cache.BuildStats != nil {
		cache.BuildStats.BuildDurationMs = time.Since(buildStartedAt).Milliseconds()
	}
	phaseStart = logCachePhase("summarize", phaseStart)
	if err := writer.publish(cache); err != nil {
		return nil, fmt.Errorf(tr("保存缓存失败: %w"), err)
	}
	logCachePhase("save", phaseStart)
	summary := cacheSummary(cache)
	if err := summary.SaveDiagnostics(diagnosticsCachePath(cb.CachePath)); err != nil {
		Warn(tr("保存诊断摘要失败"), "error", err.Error())
	}
	summary.storePath = cb.CachePath
	summary.fileIndex = writer.index.Files
	Info(tr("缓存构建完成"), "messages", cache.TotalMessages, "sessions", cache.TotalSessions)
	return &summary, nil
}

func diagnosticsCachePath(cachePath string) string {
	return filepath.Join(filepath.Dir(cachePath), "diagnostics.db")
}

func refreshCacheForConfig(config Config, force bool) (*CacheFile, error) {
	// 跨渠道合并视图：逐 provider 加载/刷新后内存合并，不落盘
	if resolveProvider(config.Provider, config.DataDir) == ProviderAll {
		return loadMergedAllProvidersCache()
	}
	if err := os.MkdirAll(config.CacheDir, 0755); err != nil {
		return nil, fmt.Errorf(tr("创建缓存目录失败: %w"), err)
	}

	cachePath := cachePathForConfig(config)
	if err := os.MkdirAll(filepath.Dir(cachePath), 0755); err != nil {
		return nil, fmt.Errorf(tr("创建 provider 缓存目录失败: %w"), err)
	}
	builder := &CacheBuilder{
		CachePath: cachePath,
		DataDir:   config.DataDir,
		Provider:  config.Provider,
	}

	loadStarted := time.Now()
	var cache *CacheFile
	var before os.FileInfo
	if !force {
		before, _ = os.Stat(cachePath)
		cache, _ = loadCacheHeader(cachePath)
		if !builder.needsRebuild(cache) {
			Info(tr("使用现有缓存"), "cache_path", cachePath)
			return cache, nil
		}
	}

	lock, err := acquireCacheBuildLock(cachePath)
	if err != nil {
		return nil, err
	}
	defer lock.release()

	// 等锁期间别的进程可能已原子替换缓存。只有同一份文件可复用。
	after, _ := os.Stat(cachePath)
	if cache == nil || cache.storePath != "" || before == nil || after == nil || !os.SameFile(before, after) ||
		before.Size() != after.Size() || !before.ModTime().Equal(after.ModTime()) {
		cache, _ = loadCacheHeader(cachePath)
	}
	if force || builder.needsRebuild(cache) {
		logCachePhase("load_and_lock", loadStarted)
		Info(tr("正在构建缓存..."), "cache_path", cachePath, "force", force)
		start := time.Now()
		cache, err = builder.buildFullCache(cache)
		if err != nil {
			return nil, fmt.Errorf(tr("构建缓存失败: %w"), err)
		}
		Info(tr("缓存构建完成"), "duration_sec", time.Since(start).Seconds())
	}
	Info(tr("缓存已加载"),
		"provider", cache.Provider,
		"messages", cache.TotalMessages,
		"sessions", cache.TotalSessions,
	)
	return cache, nil
}

type cacheBuildLock struct {
	done chan struct{}
	path string
	file *os.File
}

func acquireCacheBuildLock(cachePath string) (*cacheBuildLock, error) {
	lockPath := cachePath + ".lock"
	deadline := time.Now().Add(2 * time.Minute)
	for {
		file, err := os.OpenFile(lockPath, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0644)
		if err == nil {
			_, _ = fmt.Fprintf(file, "pid=%d\nstarted=%s\n", os.Getpid(), time.Now().Format(time.RFC3339))
			l := &cacheBuildLock{path: lockPath, file: file, done: make(chan struct{})}
			// 超过十分钟的冷构建也要保持锁有效。
			go func() {
				ticker := time.NewTicker(time.Minute)
				defer ticker.Stop()
				for {
					select {
					case <-l.done:
						return
					case now := <-ticker.C:
						_ = os.Chtimes(lockPath, now, now)
					}
				}
			}()
			return l, nil
		}
		if !os.IsExist(err) {
			return nil, fmt.Errorf(tr("创建缓存锁失败: %w"), err)
		}
		if staleCacheLock(lockPath, 10*time.Minute) {
			_ = os.Remove(lockPath)
			continue
		}
		if time.Now().After(deadline) {
			return nil, fmt.Errorf(tr("等待缓存构建锁超时: %s"), lockPath)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func waitCacheBuildLockReleased(cachePath string) error {
	lockPath := cachePath + ".lock"
	deadline := time.Now().Add(2 * time.Minute)
	for {
		if _, err := os.Stat(lockPath); os.IsNotExist(err) {
			return nil
		} else if err != nil {
			return fmt.Errorf(tr("检查缓存锁失败: %w"), err)
		}
		if staleCacheLock(lockPath, 10*time.Minute) {
			_ = os.Remove(lockPath)
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf(tr("等待缓存构建锁超时: %s"), lockPath)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func staleCacheLock(lockPath string, maxAge time.Duration) bool {
	info, err := os.Stat(lockPath)
	return err == nil && time.Since(info.ModTime()) > maxAge
}

func (l *cacheBuildLock) release() {
	if l == nil {
		return
	}
	if l.done != nil {
		close(l.done)
	}
	if l.file != nil {
		_ = l.file.Close()
	}
	_ = os.Remove(l.path)
}

func splitRuntimeMCPToolName(tool string) (string, string, bool) {
	if !strings.HasPrefix(tool, "mcp__") {
		return "", "", false
	}
	parts := strings.SplitN(strings.TrimPrefix(tool, "mcp__"), "__", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

func (cb *CacheBuilder) buildProjectAggregateIncremental(dataDir string, previous *CacheFile, writer *blockWriter) (*ProjectAggregate, int, int, error) {
	provider := resolveProvider(cb.Provider, dataDir)
	files, err := listLogFileInfos(provider, dataDir)
	if err != nil {
		return nil, 0, 0, err
	}

	aggregate := newProjectAggregate()
	priorFiles := make(map[string]*ProjectFileCache)
	var toParse []projectFileInfo
	reused := 0

	for _, info := range files {
		var cached *ProjectFileCache
		if previous != nil {
			if previous.storePath != "" {
				var block ProjectFileCache
				readErr := readBlock(writer.tx, "file", "", info.RelPath, &block)
				if readErr != nil && !errors.Is(readErr, errCacheBlock) {
					return nil, 0, 0, readErr
				}
				if readErr == nil && block.Path == info.RelPath {
					cached = &block
				}
			} else {
				cached = previous.ProjectFiles[info.RelPath]
			}
		}
		if cached != nil && cached.Size == info.Size && cached.ModTimeUnix == info.ModTime {
			restoreProjectFileAggregate(cached.Aggregate, aggregate)
			if previous.storePath != "" {
				cached = nil
			}
			if err := writer.file(info, cached); err != nil {
				return nil, 0, 0, err
			}
			reused++
			continue
		}
		if cached != nil && cached.TailState != nil && info.Size > cached.Size {
			priorFiles[info.RelPath] = cached
		}
		toParse = append(toParse, info)
	}

	// opencode：session/message 元数据每次重建轻量索引，消息级计数直接计入 aggregate；
	// sqlite 布局（opencode.db）的索引与计数在 parseOpenCodeDBAggregate 内完成。
	var ocIdx *openCodeIndex
	if provider == ProviderOpenCode && !fileExists(openCodeDBPathForDataDir(dataDir)) {
		ocIdx = buildOpenCodeIndexInto(dataDir, aggregate)
	}
	parseProjectFilesForCache(provider, toParse, priorFiles, ocIdx, func(item projectFileResult) {
		mergeProjectAggregate(aggregate, item.Aggregate)
		if err == nil {
			err = writer.file(item.Info, item.Cache)
		}
	})
	if err != nil {
		return nil, 0, 0, err
	}
	if provider == ProviderClaude || provider == ProviderQoder {
		recordInstalledSkillsLocked(aggregate, dataDir)
	}
	if provider == ProviderCodex {
		if err := recordCodexSQLiteHooksLocked(aggregate, dataDir, TimeFilter{}); err != nil {
			Warn(tr("Codex hook SQLite 扫描失败"), "error", err.Error())
		}
	}
	// qoder 状态库在 AppData 下（不在 --data 目录里），只补 transcript 没有的 turn 级信号。
	if provider == ProviderQoder {
		if dbPath := qoderStateDBPath(); dbPath != "" {
			if err := recordQoderStateDBLocked(aggregate, dbPath, TimeFilter{}); err != nil {
				Warn(tr("Qoder 状态库扫描失败"), "path", dbPath, "error", err.Error())
			}
			if err := recordQoderContextCategories(aggregate, dbPath, TimeFilter{}); err != nil {
				Warn(tr("Qoder 上下文构成读取失败"), "path", dbPath, "error", err.Error())
			}
		}
	}

	// task_plan_analysis (M4)：任务统计写入 TaskAgg（含按天快照），
	// finalize 统一生成 TaskPlanAnalysis.Tasks；时间过滤查询经按天快照重建。
	// qoder 的 tasks/<sessionID>/N.json 与 claude 同构（status 值一致），共用扫描。
	if provider == ProviderClaude || provider == ProviderQoder {
		if err := recordClaudeTasksIntoAgg(dataDir, aggregate); err != nil {
			Warn(tr("tasks/ 目录扫描失败"), "error", err.Error())
		}
	}

	aggregate.finalize()

	return aggregate, reused, len(toParse), nil
}

func listProjectJSONLFileInfos(dataDir string) ([]projectFileInfo, error) {
	return listLogFileInfos(ProviderClaude, dataDir)
}

func listLogFileInfos(provider Provider, dataDir string) ([]projectFileInfo, error) {
	files, err := scanLogFileInfos(provider, dataDir)
	if err == errPromptScan {
		err = nil
	}
	return files, err
}

func scanLogFileInfos(provider Provider, dataDir string) ([]projectFileInfo, error) {
	resolvedDataDir := dataDir
	if resolved, err := filepath.EvalSymlinks(dataDir); err == nil {
		resolvedDataDir = resolved
	}
	provider = resolveProvider(provider, resolvedDataDir)
	rootDirs := logRootDirs(provider, resolvedDataDir)
	// 新版 opencode（sqlite 布局）：opencode.db 是唯一数据源，跳过文件树扫描。
	if provider == ProviderOpenCode {
		if dbPath := openCodeDBPathForDataDir(resolvedDataDir); fileExists(dbPath) {
			if info, err := os.Stat(dbPath); err == nil {
				return sqliteDataFileInfos([]projectFileInfo{{
					RelPath: openCodeDBName,
					AbsPath: dbPath,
					Size:    info.Size(),
					ModTime: info.ModTime().UnixNano(),
				}}), nil
			}
		}
	}
	ext := ".jsonl"
	if provider == ProviderOpenCode {
		ext = ".json"
	}
	if provider == ProviderCodex {
		// 新版 Codex 会把关闭的 rollout 压成 .jsonl.zst 存档（单帧 zstd，内容同构）。
		ext = ".jsonl.zst"
	}
	if provider == ProviderZcode {
		ext = ".sqlite"
	}
	if provider == ProviderDsh {
		ext = dshSessionFile
	}
	var scanErr error
	var files []projectFileInfo
	for _, rootDir := range rootDirs {
		err := filepath.WalkDir(rootDir, func(path string, entry os.DirEntry, err error) error {
			if err != nil {
				if path != rootDir || !os.IsNotExist(err) {
					scanErr = errPromptScan
				}
				return nil
			}
			if entry.IsDir() || !matchRolloutFile(provider, entry.Name(), ext) {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				if path != rootDir || !os.IsNotExist(err) {
					scanErr = errPromptScan
				}
				return nil
			}
			rel, err := filepath.Rel(resolvedDataDir, path)
			if err != nil {
				rel = path
			}
			relSlash := filepath.ToSlash(rel)
			if !providerPathRelevant(provider, relSlash) {
				return nil
			}
			files = append(files, projectFileInfo{
				RelPath: relSlash,
				AbsPath: path,
				Size:    info.Size(),
				ModTime: info.ModTime().UnixNano(),
			})
			return nil
		})
		if err != nil && !os.IsNotExist(err) {
			return nil, err
		}
	}
	sort.Slice(files, func(i, j int) bool {
		return files[i].RelPath < files[j].RelPath
	})
	if provider == ProviderZcode {
		// 活跃 sqlite 库的写入先落 WAL：合并 -wal/-shm 统计作为变更信号。
		files = sqliteDataFileInfos(files)
	}
	return files, scanErr
}

// providerPathRelevant 过滤 provider 无关的文件。
// opencode storage 含 session/、session_diff/、migration/、project/ 等
// 元数据树：会话与项目信息经由索引读取，只有 message/、part/ 是解析单元。
func providerPathRelevant(provider Provider, relPath string) bool {
	switch provider {
	case ProviderDsh:
		return strings.HasSuffix(relPath, dshSessionFile)
	case ProviderOpenCode:
		return strings.HasPrefix(relPath, "storage/message/") || strings.HasPrefix(relPath, "storage/part/")
	default:
		return true
	}
}

// matchRolloutFile 判断文件是否为本渠道的 rollout：
// codex 同时收 .jsonl 与压缩存档 .jsonl.zst，其余渠道沿用单后缀。
func matchRolloutFile(provider Provider, name, ext string) bool {
	if provider == ProviderCodex {
		return strings.HasSuffix(name, ".jsonl") || strings.HasSuffix(name, ".jsonl.zst")
	}
	return strings.HasSuffix(name, ext)
}

// logRootDirs 返回 provider 的日志根目录；Codex 同时包含用户归档的会话目录。
func logRootDirs(provider Provider, dataDir string) []string {
	switch resolveProvider(provider, dataDir) {
	case ProviderCodex:
		return []string{
			filepath.Join(dataDir, "sessions"),
			filepath.Join(dataDir, "archived_sessions"),
		}
	case ProviderPi:
		return []string{filepath.Join(dataDir, "agent", "sessions")}
	case ProviderDsh:
		return []string{filepath.Join(dataDir, "sessions")}
	case ProviderOpenCode:
		return []string{filepath.Join(dataDir, "storage")}
	case ProviderZcode:
		return []string{filepath.Join(dataDir, "cli", "db")}
	default:
		return []string{filepath.Join(dataDir, "projects")}
	}
}

func parseProjectFilesForCache(provider Provider, files []projectFileInfo, cached map[string]*ProjectFileCache, ocIdx *openCodeIndex, consume func(projectFileResult)) {
	// files 已按路径排序。每个槽位只允许一个在途文件，按原顺序合并后再复用。
	workers := min(len(files), runtime.GOMAXPROCS(0), cacheWorkerLimit(availableMemory()))
	results := make([]chan projectFileResult, workers)
	for i := range workers {
		results[i] = make(chan projectFileResult)
		go func(out chan<- projectFileResult) {
			for j := i; j < len(files); j += workers {
				info := files[j]
				var cache *ProjectFileCache
				if provider == ProviderOpenCode && strings.HasSuffix(info.AbsPath, openCodeDBName) {
					// 新版 opencode：sqlite 单库数据源（与 zcode 同机制）。
					fileAggregate := newProjectAggregate()
					if err := parseOpenCodeDBAggregate(info.AbsPath, TimeFilter{}, fileAggregate); err != nil {
						Warn(tr("opencode db 解析失败"), "path", info.AbsPath, "error", err.Error())
					}
					out <- projectFileResult{
						Info:      info,
						Aggregate: fileAggregate,
						Cache: &ProjectFileCache{
							Path:        info.RelPath,
							Size:        info.Size,
							ModTimeUnix: info.ModTime,
							Aggregate:   aggregateToProjectFileAggregate(fileAggregate),
						},
					}
					continue
				}
				if provider == ProviderOpenCode {
					// opencode：part 文件自含调用+结果，按文件独立解析（文件不可变，天然增量）
					fileAggregate := newProjectAggregate()
					parseOpenCodePartFile(info.RelPath, info.AbsPath, ocIdx, fileAggregate)
					out <- projectFileResult{
						Info:      info,
						Aggregate: fileAggregate,
						Cache: &ProjectFileCache{
							Path:        info.RelPath,
							Size:        info.Size,
							ModTimeUnix: info.ModTime,
							Aggregate:   aggregateToProjectFileAggregate(fileAggregate),
						},
					}
					continue
				}
				// codex/pi append-only session 文件只解析增长尾部：缓存聚合为基数，delta 直接计入
				if prior := cached[info.RelPath]; prior != nil &&
					prior.TailState != nil && prior.ParsedOffset == prior.Size && info.Size > prior.Size {
					base := projectFileAggregateToAggregate(prior.Aggregate)
					var offset int64
					var snap *SessionTailState
					if provider == ProviderPi {
						offset, snap = parsePiSessionFileTail(info.AbsPath, prior.Size, prior.TailState, TimeFilter{}, base)
					} else {
						offset, snap = parseCodexSessionFileTail(info.AbsPath, prior.Size, prior.TailState, TimeFilter{}, base)
					}
					if offset != prior.Size {
						cache = &ProjectFileCache{
							Path:         info.RelPath,
							Size:         info.Size,
							ModTimeUnix:  info.ModTime,
							Aggregate:    aggregateToProjectFileAggregate(base),
							ParsedOffset: offset,
							TailState:    snap,
						}
						out <- projectFileResult{Info: info, Aggregate: base, Cache: cache}
						continue
					}
				}
				fileAggregate := newProjectAggregate()
				consumed, tailState := parseLogFileAggregate(provider, info.AbsPath, TimeFilter{}, fileAggregate)
				out <- projectFileResult{
					Info:      info,
					Aggregate: fileAggregate,
					Cache: &ProjectFileCache{
						Path:         info.RelPath,
						Size:         info.Size,
						ModTimeUnix:  info.ModTime,
						Aggregate:    aggregateToProjectFileAggregate(fileAggregate),
						ParsedOffset: consumed,
						TailState:    tailState,
					},
				}
			}
		}(results[i])
	}
	for i := range files {
		consume(<-results[i%workers])
	}
}

func parseLogFileAggregate(provider Provider, filePath string, tf TimeFilter, fileAggregate *ProjectAggregate) (int64, *SessionTailState) {
	switch provider {
	case ProviderCodex:
		return parseCodexSessionFileAggregateFull(filePath, tf, fileAggregate)
	case ProviderPi:
		return parsePiSessionFileAggregateFull(filePath, tf, fileAggregate)
	case ProviderDsh:
		return parseDSHSessionFileAggregate(filePath, tf, fileAggregate)
	case ProviderZcode:
		if err := parseZCodeDBAggregate(filePath, tf, fileAggregate); err != nil {
			Warn(tr("zcode db 解析失败"), "path", filePath, "error", err.Error())
		}
		return 0, nil
	case ProviderQoder, ProviderClaude:
		// Claude 兼容 schema，外加按文件来源补全子代理身份（Claude/Qoder 共用 subagents 布局）。
		parseQoderSessionFile(filePath, tf, fileAggregate)
		return 0, nil
	default:
		parseProjectFileAggregate(filePath, tf, fileAggregate)
		return 0, nil
	}
}

// parseCodexSessionFileAggregateFull 全量解析 codex session 文件，返回
// 消费偏移与续解析状态（供下次 tail 增量）。
// `.jsonl.zst` 是关闭后的单帧压缩归档：整体解压解析，不支持 tail；
// 未变化文件仍由 ProjectFileCache 的 size+mtime 复用。
func parseCodexSessionFileAggregateFull(filePath string, tf TimeFilter, agg *ProjectAggregate) (int64, *SessionTailState) {
	reader, err := openCodexRollout(filePath)
	if err != nil {
		Warn(tr("Codex rollout 打开失败"), "path", filePath, "error", err.Error())
		return 0, nil
	}
	defer func() {
		if err := reader.Close(); err != nil {
			Warn(tr("Codex rollout 关闭失败"), "path", filePath, "error", err.Error())
		}
	}()

	state := codexSessionState{
		SessionID:    filePath,
		Project:      "Unknown",
		CurrentModel: "unknown",
		PendingTools: make(map[string]*codexPendingTool),
	}

	consumed, err := scanCodexRecords(reader, &state, tf, agg)
	if err != nil {
		Warn(tr("Codex JSONL 文件读取失败"), "path", filePath, "error", err.Error())
		return consumed, snapshotSessionTailState(&state)
	}
	finalizeCodexPendings(agg, &state)
	return consumed, snapshotSessionTailState(&state)
}

// RebuildIfChanged 在数据变化时重建缓存。
func (cb *CacheBuilder) RebuildIfChanged() error {
	cache, _ := loadCacheHeader(cb.CachePath)
	if !cb.needsRebuild(cache) {
		return nil
	}
	_, err := cb.buildFullCache(cache)
	return err
}

// NeedsRebuild 检查是否需要重建缓存
func (cb *CacheBuilder) NeedsRebuild() bool {
	cache, _ := loadCacheHeader(cb.CachePath)
	return cb.needsRebuild(cache)
}

func (cb *CacheBuilder) needsRebuild(cache *CacheFile) bool {
	if cache == nil || !cache.currentCalendar() {
		return true
	}
	if cache.Provider != string(resolveProvider(cb.Provider, cb.DataDir)) {
		return true
	}
	if cache.DataDir != "" && !sameDataDir(cache.DataDir, cb.DataDir) {
		return true
	}
	rulesHash, err := currentBashRulesHash()
	if err != nil {
		return true
	}
	if cache.BashRulesHash != rulesHash {
		return true
	}

	// 仅比较最新时间会漏掉删除、回填旧日志以及等时替换。
	if cache.storePath != "" {
		files, err := listLogFileInfos(resolveProvider(cb.Provider, cb.DataDir), cb.DataDir)
		if err != nil || len(files) != len(cache.fileIndex) {
			return true
		}
		for _, f := range files {
			if stamp, ok := cache.fileIndex[f.RelPath]; !ok || stamp != [2]int64{f.Size, f.ModTime} {
				return true
			}
		}
	}
	// 获取数据最后修改时间
	lastDataMod, err := cb.GetLastDataModified()
	if err != nil {
		return true // 无法获取修改时间，保守重建
	}

	// 如果数据文件比缓存新，需要重建
	return lastDataMod.After(cache.LastUpdate)
}

// GetLastDataModified 获取数据目录中所有文件的最后修改时间
func (cb *CacheBuilder) GetLastDataModified() (time.Time, error) {
	var lastMod time.Time

	provider := resolveProvider(cb.Provider, cb.DataDir)
	for _, logDir := range logRootDirs(provider, cb.DataDir) {
		if err := cb.scanDirectory(logDir, &lastMod); err != nil {
			// 目录不存在不是错误
			if !os.IsNotExist(err) {
				return time.Time{}, err
			}
		}
	}
	// 新版 opencode：库文件在数据目录根部（不在 storage/ 下），且不能整目录扫描
	// （log/ 等高频变化目录会误触发重建），单独取 db+wal+shm 的 mtime。
	if provider == ProviderOpenCode {
		if dbPath := openCodeDBPathForDataDir(cb.DataDir); fileExists(dbPath) {
			for _, suffix := range []string{"", "-wal", "-shm"} {
				if info, err := os.Stat(dbPath + suffix); err == nil && info.ModTime().After(lastMod) {
					lastMod = info.ModTime()
				}
			}
		}
	}
	// qoder：turn 级信号来自 AppData 下的状态库，不在 --data 目录内，
	// 必须单独纳入变更信号，否则新 turn 不会触发缓存重建。
	if provider == ProviderQoder {
		if dbPath := qoderStateDBPath(); dbPath != "" {
			for _, suffix := range []string{"", "-wal", "-shm"} {
				if info, err := os.Stat(dbPath + suffix); err == nil && info.ModTime().After(lastMod) {
					lastMod = info.ModTime()
				}
			}
		}
	}

	return lastMod, nil
}

// scanDirectory 递归扫描目录获取最后修改时间
func (cb *CacheBuilder) scanDirectory(dirPath string, lastMod *time.Time) error {
	entries, err := os.ReadDir(dirPath)
	if err != nil {
		return err
	}

	for _, entry := range entries {
		fullPath := filepath.Join(dirPath, entry.Name())

		if entry.IsDir() {
			// 递归扫描子目录
			if err := cb.scanDirectory(fullPath, lastMod); err != nil {
				return err
			}
		} else {
			// 检查文件修改时间
			info, err := entry.Info()
			if err != nil {
				continue
			}

			if info.ModTime().After(*lastMod) {
				*lastMod = info.ModTime()
			}
		}
	}

	return nil
}

// buildFromHistory 从 history.jsonl 构建缓存
func (cb *CacheBuilder) buildFromHistory(cache *CacheFile) error {
	path := filepath.Join(cb.DataDir, "history.jsonl")
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 文件不存在不是错误
		}
		return err
	}
	defer f.Close()

	scanner := newJSONLScanner(f)
	for scanner.Scan() {
		var record HistoryRecord
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			continue // 跳过损坏/非法 JSON 行
		}

		// 解析时间戳
		timestamp := time.Unix(record.Timestamp/1000, 0)
		dateKey := timestamp.Format("2006-01-02")
		hour := timestamp.Hour()

		// 获取或创建每日统计
		if cache.DailyStats[dateKey] == nil {
			cache.DailyStats[dateKey] = &DayAggregate{
				Date:          dateKey,
				ProjectCounts: make(map[string]int),
				ModelCounts:   make(map[string]int),
			}
		}

		// 添加消息
		cache.DailyStats[dateKey].AddMessage(record.Project, hour)
		cache.TotalMessages++
	}

	return scanner.Err()
}

// buildFromProjects 从 projects/*.jsonl 构建缓存
func (cb *CacheBuilder) buildFromProjects(cache *CacheFile) error {
	projectsDir := filepath.Join(cb.DataDir, "projects")
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 目录不存在不是错误
		}
		return err
	}

	// 统计会话数
	sessions := make(map[string]bool)

	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}

		projectDir := filepath.Join(projectsDir, entry.Name())
		files, err := os.ReadDir(projectDir)
		if err != nil {
			continue
		}

		for _, file := range files {
			if !file.IsDir() && filepath.Ext(file.Name()) == ".jsonl" {
				filePath := filepath.Join(projectDir, file.Name())
				if err := cb.parseProjectFile(filePath, cache, sessions); err != nil {
					// 记录错误但继续处理其他文件
					continue
				}
			}
		}
	}

	cache.TotalSessions = len(sessions)
	return nil
}

// buildFromDebugLogs 从 debug 日志构建缓存
func (cb *CacheBuilder) buildFromDebugLogs(cache *CacheFile) error {
	debugDir := filepath.Join(cb.DataDir, "debug")
	entries, err := os.ReadDir(debugDir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // 目录不存在不是错误
		}
		return err
	}

	if cache.RuntimeToolSignals == nil {
		cache.RuntimeToolSignals = make(map[string]int)
	}

	// 遍历 debug 日志文件
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}

		matched, _ := filepath.Match("*.txt", entry.Name())
		if !matched {
			continue
		}

		filePath := filepath.Join(debugDir, entry.Name())
		if err := cb.parseDebugFile(filePath, cache); err != nil {
			// 继续处理其他文件
			continue
		}
	}

	return nil
}

// parseProjectFile 解析单个项目文件
func (cb *CacheBuilder) parseProjectFile(filePath string, cache *CacheFile, sessions map[string]bool) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	scanner := newJSONLScanner(f)
	for scanner.Scan() {
		var record ProjectRecord
		if err := json.Unmarshal(scanner.Bytes(), &record); err != nil {
			continue // 跳过损坏/非法 JSON 行
		}

		// 解析时间戳
		timestamp, ok := parseProjectRecordTimestamp(record.Timestamp)
		if !ok {
			continue
		}

		// 只统计 assistant 消息
		if record.Type != "assistant" {
			continue
		}

		// 统计会话
		if record.SessionID != "" {
			sessions[record.SessionID] = true
		}

		// 统计模型使用
		var msg AssistantMessage
		if err := json.Unmarshal(record.Message, &msg); err == nil {
			if msg.Model != "" {
				dateKey := timestamp.Format("2006-01-02")
				if cache.DailyStats[dateKey] == nil {
					cache.DailyStats[dateKey] = &DayAggregate{
						Date:          dateKey,
						ProjectCounts: make(map[string]int),
						ModelCounts:   make(map[string]int),
					}
				}
				cache.DailyStats[dateKey].ModelCounts[msg.Model]++
			}
		}
	}

	return scanner.Err()
}

// parseDebugFile 解析单个 debug 日志文件
func (cb *CacheBuilder) parseDebugFile(filePath string, cache *CacheFile) error {
	f, err := os.Open(filePath)
	if err != nil {
		return err
	}
	defer f.Close()

	// 使用正则匹配 Runtime 工具信号
	pattern := mcpPattern
	if pattern == nil {
		pattern = regexp.MustCompile(`mcp__(\w+)__(\w+)`)
	}

	buf := make([]byte, 0, 64*1024)
	scanner := newScanner(f, buf, 1024*1024)
	for scanner.Scan() {
		line := scanner.Text()
		matches := pattern.FindAllStringSubmatch(line, -1)
		for _, match := range matches {
			if len(match) >= 3 {
				key := match[1] + "::" + match[2]
				cache.RuntimeToolSignals[key]++
			}
		}
	}

	return nil
}

// newScanner 创建带缓冲的 scanner（如果 bufio.Scanner 不可用）
func newScanner(r io.Reader, buf []byte, maxBufSize int) *bufio.Scanner {
	return bufio.NewScanner(r)
}

// fileExists 判断文件存在且不是目录。
func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
