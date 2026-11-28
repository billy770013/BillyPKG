package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// construireCNT : un conteneur CNT minimal avec des entrées en clair.
func construireCNT(contentID string, entrees map[uint32][]byte) []byte {
	ids := []uint32{}
	for id := range entrees {
		ids = append(ids, id)
	}
	n := len(ids)
	table := 0x100
	donnees := table + n*0x20
	h := make([]byte, donnees)
	copy(h[0:], magicCNT)
	binary.BigEndian.PutUint32(h[16:], uint32(n))
	binary.BigEndian.PutUint32(h[24:], uint32(table))
	copy(h[0x40:], contentID)
	off := donnees
	var corps []byte
	for i, id := range ids {
		b := entrees[id]
		r := h[table+i*0x20:]
		binary.BigEndian.PutUint32(r[0:], id)
		binary.BigEndian.PutUint32(r[16:], uint32(off))
		binary.BigEndian.PutUint32(r[20:], uint32(len(b)))
		corps = append(corps, b...)
		off += len(b)
	}
	binary.BigEndian.PutUint64(h[0x20:], uint64(donnees))
	binary.BigEndian.PutUint64(h[0x28:], uint64(len(corps)))
	return append(h, corps...)
}

func construireSFO(vals map[string]string) []byte {
	cles := []string{}
	for k := range vals {
		cles = append(cles, k)
	}
	var kt, dt []byte
	idx := make([]byte, 0)
	for _, k := range cles {
		e := make([]byte, 16)
		binary.LittleEndian.PutUint16(e[0:], uint16(len(kt)))
		binary.LittleEndian.PutUint16(e[2:], 0x0204)
		v := append([]byte(vals[k]), 0)
		binary.LittleEndian.PutUint32(e[4:], uint32(len(v)))
		binary.LittleEndian.PutUint32(e[8:], uint32(len(v)))
		binary.LittleEndian.PutUint32(e[12:], uint32(len(dt)))
		idx = append(idx, e...)
		kt = append(kt, append([]byte(k), 0)...)
		dt = append(dt, v...)
	}
	h := make([]byte, 20)
	copy(h, []byte{0, 'P', 'S', 'F'})
	binary.LittleEndian.PutUint32(h[8:], uint32(20+len(idx)))
	binary.LittleEndian.PutUint32(h[12:], uint32(20+len(idx)+len(kt)))
	binary.LittleEndian.PutUint32(h[16:], uint32(len(cles)))
	return append(append(append(h, idx...), kt...), dt...)
}

var png = append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 40)...)

func TestAnalysePS4(t *testing.T) {
	sfo := construireSFO(map[string]string{"TITLE": "Jeu d'essai", "TITLE_ID": "CUSA00002", "APP_VER": "01.46", "CATEGORY": "gd"})
	c := construireCNT("UP1004-CUSA00002_00-TESTGAMEDIGITAL0", map[uint32][]byte{0x1000: sfo, 0x1200: png})
	if len(c) < 0x440 {
		c = append(c, make([]byte, 0x440-len(c))...)
	}
	binary.BigEndian.PutUint64(c[0x430:], uint64(len(c)))
	dir := t.TempDir()
	p := filepath.Join(dir, "jeu [v1] été.pkg")
	os.WriteFile(p, c, 0o644)
	i := analyserFichier(p)
	if i.Type != TypePS4 || i.Titre != "Jeu d'essai" || i.TitleID != "CUSA00002" || i.Version != "01.46" || i.Categorie != "Jeu" || !i.Icone || !i.Extractible || i.Probleme != "" {
		t.Fatalf("PS4 mal lu : %+v", i)
	}
	// incomplet : l'en-tête annonce plus que la taille réelle
	binary.BigEndian.PutUint64(c[0x430:], uint64(len(c))+5<<30)
	os.WriteFile(p, c, 0o644)
	i = analyserFichier(p)
	if !i.Incomplet || i.Extractible || !strings.Contains(i.Probleme, "incomplet") {
		t.Fatalf("PS4 incomplet non détecté : %+v", i)
	}
}

func TestAnalysePS5(t *testing.T) {
	pj := []byte(`{"titleId":"PPSA01234","contentVersion":"01.000.002","localizedParameters":{"defaultLanguage":"en-US","en-US":{"titleName":"Test Game"},"fr-FR":{"titleName":"Jeu Test"}}}`)
	c := construireCNT("EP0001-PPSA01234_00-TESTGAME00000000", map[uint32][]byte{0x2000: pj, 0x1200: png})
	f := make([]byte, 0x1000)
	copy(f, magicFIH)
	cnt := uint64(0x1000)
	binary.LittleEndian.PutUint64(f[0x58:], cnt)
	f = append(f, c...)
	pfs := uint64(len(f))
	binary.LittleEndian.PutUint64(f[0x10:], pfs)
	binary.LittleEndian.PutUint64(f[0x18:], 4096)
	f = append(f, make([]byte, 4096)...)
	dir := t.TempDir()
	p := filepath.Join(dir, "test.pkg")
	os.WriteFile(p, f, 0o644)
	i := analyserFichier(p)
	if i.Type != TypePS5 || i.Titre != "Jeu Test" || i.TitleID != "PPSA01234" || i.Version != "01.000.002" || !i.Icone || !i.Extractible || i.Officiel {
		t.Fatalf("PS5 mal lu : %+v", i)
	}
	// pkg officiel (octet de signature non nul)
	f[5] = 0x80
	os.WriteFile(p, f, 0o644)
	i = analyserFichier(p)
	if !i.Officiel || i.Extractible || !strings.Contains(i.Probleme, "officiel") {
		t.Fatalf("pkg officiel non détecté : %+v", i)
	}
	// incomplet : PFS au-delà de la fin
	f[5] = 0
	os.WriteFile(p, f[:len(f)-2000], 0o644)
	i = analyserFichier(p)
	if !i.Incomplet || i.Extractible {
		t.Fatalf("PS5 incomplet non détecté : %+v", i)
	}
}

func TestInconnuEtDossier(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "image.png")
	os.WriteFile(p, append(png, make([]byte, 300)...), 0o644)
	if i := analyserFichier(p); i.Type != TypeInconnu || i.Extractible || i.Probleme == "" {
		t.Fatalf("fichier inconnu : %+v", i)
	}
	jeu := filepath.Join(dir, "CUSA00002")
	os.MkdirAll(filepath.Join(jeu, "sce_sys"), 0o755)
	os.WriteFile(filepath.Join(jeu, "eboot.bin"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(jeu, "sce_sys", "param.sfo"), construireSFO(map[string]string{"TITLE": "Mon jeu", "TITLE_ID": "CUSA00002"}), 0o644)
	i := analyserFichier(dir)
	if !i.EstDossier || i.Type != TypePS4 || i.EbootDir != jeu || i.Titre != "Mon jeu" || i.Emulateur != "shadps4" {
		t.Fatalf("dossier PS4 : %+v", i)
	}
}

func TestLireListe(t *testing.T) {
	s := "package     C:\\a.pkg\ncontent ID  EP0001-PPSA01234_00-X\nfiles       3 under uroot, 1.20 GiB\n" +
		"           35823  eboot.bin\n          1024  sce_sys/param.json\n      1288490188  data/big.bin\n" +
		"               -  sce_sys/license.dat (encrypted CNT entry, not extractable)\n"
	l := lireListe(s)
	if l.ContentID != "EP0001-PPSA01234_00-X" || len(l.Fichiers) != 4 || l.Total != 35823+1024+1288490188 {
		t.Fatalf("liste : %+v", l)
	}
	for _, f := range l.Fichiers {
		if f.Chemin == "sce_sys/license.dat" && f.Taille != -1 {
			t.Fatal("entrée chiffrée mal lue")
		}
	}
}

func TestProgression(t *testing.T) {
	tr := &Travail{Type: TypePS5, phases: 3}
	appliquerLigne(tr, "» [3/3] copying app0")
	if tr.Phase != "Copie du jeu" || tr.phaseIdx != 3 {
		t.Fatalf("étape : %+v", tr)
	}
	appliquerLigne(tr, "  copying app0  45.3%  3.27/7.73 GiB  123 MiB/s  ETA 1:23  1,234/2,345 files")
	if tr.Pct < 52 || tr.Pct > 56 || tr.Vitesse != 123*(1<<20) || tr.Reste != 83 || tr.Fichiers != "1 234 / 2 345 fichiers" {
		t.Fatalf("progression : pct=%v vitesse=%v reste=%v fichiers=%q", tr.Pct, tr.Vitesse, tr.Reste, tr.Fichiers)
	}
	p4 := &Travail{Type: TypePS4, phases: 1}
	appliquerLigne(p4, "      Extracting file 50 of 200")
	if p4.Pct != 25 || p4.Fichiers != "50 / 200 fichiers" {
		t.Fatalf("ps4 : %+v", p4)
	}
	if horloge("1:02:03") != 3723 {
		t.Fatal("horloge")
	}
}

func TestErreurs(t *testing.T) {
	cas := map[string]string{
		"error: write X: There is not enough space on the disk. (os error 112)": "plein",
		"error: invalid package: not a PS5 package: magic [89, 50, 4e, 47]":     "pas un paquet PS5",
		"error: open C:\\x.pkg: introuvable (os error 3)":                       "introuvable",
		"Cannot open PKG file : bad":                                            "PS4",
		"error: unsupported: retail package (signed byte 0x80)":                 "officiel",
		"error: invalid package: no PFS superblock (version 0, magic 0x0)":      "illisible",
	}
	for entree, attendu := range cas {
		if m := traduireErreur(entree, nil); !strings.Contains(m, attendu) {
			t.Errorf("%q → %q (attendu %q)", entree, m, attendu)
		}
	}
}

func TestSortieParDefaut(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "Mon Jeu [FR].pkg")
	os.WriteFile(p, []byte("x"), 0o644)
	a := dossierSortieParDefaut(p)
	if filepath.Base(a) != "Mon Jeu [FR] (extrait)" {
		t.Fatal(a)
	}
	os.MkdirAll(a, 0o755)
	if b := dossierSortieParDefaut(p); filepath.Base(b) != "Mon Jeu [FR] (extrait 2)" {
		t.Fatal(b)
	}
}

func TestTitleID(t *testing.T) {
	if titleIDDepuis("UP1004-CUSA00002_00-TESTGAMEDIGITAL0") != "CUSA00002" || titleIDDepuis("bidon") != "" {
		t.Fatal("titleID")
	}
}
