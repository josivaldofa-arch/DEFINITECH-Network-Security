//go:build !windows

package main

func runWindowsService() (bool, int) { return false, 0 }
