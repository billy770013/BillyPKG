package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestExtrairePS4Natif(t *testing.T) {
	src := os.Getenv("BILLYPKG_PKG_TEST")
	if src == "" {
		t.Skip("BILLYPKG_PKG_TEST non defini : pas de paquet PS4 de test")
	}
	dst := t.TempDir()
	if err := extrairePS4Natif(src, dst, io.Discard, nil); err != nil {
		t.Fatalf("extraction : %v", err)
	}
	// on retrouve l'eboot.bin quel que soit le titre du paquet
	var eboot string
	ents, _ := os.ReadDir(dst)
	for _, e := range ents {
		if e.IsDir() {
			eboot = filepath.Join(dst, e.Name(), "eboot.bin")
		}
	}
	st, err := os.Stat(eboot)
	if err != nil {
		t.Fatalf("eboot.bin absent : %v", err)
	}
	f, _ := os.Open(eboot)
	defer f.Close()
	sig := make([]byte, 4)
	f.Read(sig)
	if sig[0] != 0x4F || sig[1] != 0x15 || sig[2] != 0x3D || sig[3] != 0x1D {
		t.Fatalf("eboot.bin : signature %x, attendu 4f153d1d (SELF)", sig)
	}
	t.Logf("eboot.bin : %d octets, signature SELF correcte", st.Size())
}
