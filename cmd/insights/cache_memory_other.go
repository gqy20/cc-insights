//go:build !windows

package main

func availableMemory() uint64 { return 0 }
