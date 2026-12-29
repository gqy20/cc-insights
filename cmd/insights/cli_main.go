//go:build !bench

package main

import (
	"fmt"
	"os"
	"runtime/debug"
)

func main() {
	// 大型日志重建时提前回收临时对象，尊重用户显式配置（包括 off）。
	if _, set := os.LookupEnv("GOMEMLIMIT"); !set {
		limit := int64(2 << 30)
		if free := availableMemory(); free > 0 {
			limit = min(limit, max(256<<20, int64(free/3)))
		}
		debug.SetMemoryLimit(limit)
	}
	if err := runCLI(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
