//go:build !darwin

package main

// На Windows иконка берётся из ресурса .exe (rsrc_windows_amd64.syso).
func setDockIcon(png []byte) {}
