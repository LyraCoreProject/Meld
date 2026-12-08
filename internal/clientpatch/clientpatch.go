// Package clientpatch names the archive Meld writes its client edits into when a client folder serves
// a LyraCore realm: patch-4.MPQ, Meld's own, so the patch-3.MPQ a realm's tools ship is left alone. A
// folder Configure never marked keeps the client build's own patch (clientbuild.Build.PatchName).
package clientpatch

import (
	"path/filepath"
	"strings"
	"sync"
)

// LyraCore is Meld's patch in a client folder that serves a LyraCore realm.
const LyraCore = "patch-4.MPQ"

var realms sync.Map

func key(dataDir string) string { return strings.ToLower(filepath.Clean(dataDir)) }

// Configure marks the client Data folder dataDir as serving a LyraCore realm (lyra) or not, which
// selects Meld's archive there, its waiting files included.
func Configure(dataDir string, lyra bool) {
	if lyra {
		realms.Store(key(dataDir), true)
	} else {
		realms.Delete(key(dataDir))
	}
}

// Override is the archive Meld writes in dataDir when Configure marked it for a LyraCore realm.
func Override(dataDir string) (string, bool) {
	if dataDir == "" {
		return "", false
	}
	if _, ok := realms.Load(key(dataDir)); ok {
		return LyraCore, true
	}
	return "", false
}

// For is the archive Meld writes in dataDir: Override's, else def (the client build's patch).
func For(dataDir, def string) string {
	if name, ok := Override(dataDir); ok {
		return name
	}
	return def
}
