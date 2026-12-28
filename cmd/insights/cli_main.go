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
		debug.SetMemoryLimit(2 << 30)
	}
	if err := runCLI(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
