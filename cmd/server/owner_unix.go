//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"syscall"
)

// sameOwnerAsDirectory keeps files usable for the hub when someone ran a
// command as root.
func sameOwnerAsDirectory(paths ...string) {
	if os.Geteuid() != 0 {
		return
	}
	for _, path := range paths {
		parent, err := os.Stat(filepath.Dir(path))
		if err != nil {
			continue
		}
		if owner, ok := parent.Sys().(*syscall.Stat_t); ok {
			_ = os.Chown(path, int(owner.Uid), int(owner.Gid))
		}
	}
}
