//go:build !unix

package analytics

import "io/fs"

func identity(fs.FileInfo) string { return "" }

func singleLink(fs.FileInfo) bool { return false }
