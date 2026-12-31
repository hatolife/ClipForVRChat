//go:build !windows

package main

func miniWorkArea(_, _, _, _ int) (int, int) { return 0, 0 }
