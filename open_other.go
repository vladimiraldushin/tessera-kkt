//go:build !windows

package main

func openURL(string) bool { return false }
