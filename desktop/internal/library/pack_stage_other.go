//go:build !darwin

package library

import "os"

// File.Sync already provides the platform's file flush at the group boundary.
func stageFileData(*os.File) error { return nil }
