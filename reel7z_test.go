package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestArchiveRPCS3Reelle : seulement si BILLYPKG_7Z_REEL pointe sur la vraie archive de RPCS3.
func TestArchiveRPCS3Reelle(t *testing.T) {
	a := os.Getenv("BILLYPKG_7Z_REEL")
	if a == "" {
		t.Skip()
	}
	dest := t.TempDir()
	os.MkdirAll(filepath.Join(dest, "config"), 0o755)
	os.WriteFile(filepath.Join(dest, "config", "config.yml"), []byte("garde"), 0o644)
	if err := installerSurPlace(a, dest); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dest, "config", "config.yml")); string(b) != "garde" {
		t.Fatal("config écrasée")
	}
	st, err := os.Stat(filepath.Join(dest, "rpcs3.exe"))
	if err != nil || st.Size() < 10<<20 {
		t.Fatalf("rpcs3.exe : %v", err)
	}
	n := 0
	filepath.Walk(dest, func(p string, i os.FileInfo, e error) error { if e == nil && !i.IsDir() { n++ }; return nil })
	t.Logf("%d fichiers, rpcs3.exe %d octets", n, st.Size())
}
