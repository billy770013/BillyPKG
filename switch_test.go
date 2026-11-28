package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// construireNSP : vrai conteneur PFS0 (en-tête, table des fichiers, table des noms, données).
func construireNSP(fichiers map[string]int) []byte {
	var noms []string
	for n := range fichiers {
		noms = append(noms, n)
	}
	// ordre stable
	for i := 0; i < len(noms); i++ {
		for j := i + 1; j < len(noms); j++ {
			if noms[j] < noms[i] {
				noms[i], noms[j] = noms[j], noms[i]
			}
		}
	}
	var table []byte
	offNoms := map[string]uint32{}
	for _, n := range noms {
		offNoms[n] = uint32(len(table))
		table = append(table, append([]byte(n), 0)...)
	}
	for len(table)%0x20 != 0 {
		table = append(table, 0)
	}
	h := make([]byte, 0x10+len(noms)*0x18)
	copy(h, "PFS0")
	binary.LittleEndian.PutUint32(h[4:], uint32(len(noms)))
	binary.LittleEndian.PutUint32(h[8:], uint32(len(table)))
	var off uint64
	var donnees []byte
	for i, n := range noms {
		e := h[0x10+i*0x18:]
		binary.LittleEndian.PutUint64(e, off)
		binary.LittleEndian.PutUint64(e[8:], uint64(fichiers[n]))
		binary.LittleEndian.PutUint32(e[16:], offNoms[n])
		donnees = append(donnees, make([]byte, fichiers[n])...)
		off += uint64(fichiers[n])
	}
	return append(append(h, table...), donnees...)
}

// construireXCI : en-tête de cartouche « HEAD » à 0x100 + données jusqu'à la fin annoncée.
func construireXCI(tailleDonnees int, devant bool) []byte {
	h := make([]byte, 0x200)
	copy(h[0x100:], "HEAD")
	h[0x10D] = 0xF8 // 2 Go
	binary.LittleEndian.PutUint64(h[0x118:], uint64((0x200+tailleDonnees)/0x200-1))
	b := append(h, make([]byte, tailleDonnees)...)
	if devant {
		b = append(make([]byte, 0x1000), b...)
	}
	return b
}

// construireNRO : programme maison avec section ASET contenant un NACP (nom en clair).
func construireNRO(nom string) []byte {
	prog := make([]byte, 0x1000)
	copy(prog[0x10:], "NRO0")
	binary.LittleEndian.PutUint32(prog[0x18:], uint32(len(prog)))
	aset := make([]byte, 0x38)
	copy(aset, "ASET")
	binary.LittleEndian.PutUint64(aset[0x18:], 0x38)   // NACP juste après l'en-tête
	binary.LittleEndian.PutUint64(aset[0x20:], 0x4000) // taille d'un NACP
	nacp := make([]byte, 0x4000)
	copy(nacp, nom)
	return append(append(prog, aset...), nacp...)
}

const tidJeu = "0100ABCD12340000"

func nspJeu() []byte {
	return construireNSP(map[string]int{
		"0123456789abcdef0123456789abcdef.nca": 4096, "fedcba9876543210fedcba9876543210.cnmt.nca": 512,
		strings.ToLower(tidJeu) + "0000000000000003.tik": 0x2C0, strings.ToLower(tidJeu) + "0000000000000003.cert": 0x700,
	})
}

func TestSwitchNSP(t *testing.T) {
	d := t.TempDir()
	p := filepath.Join(d, "Super Aventure [0100FFFF00000000][v0].nsp") // l'identifiant du ticket l'emporte sur le nom
	os.WriteFile(p, nspJeu(), 0o644)
	i := analyserFichier(p)
	if i.Type != TypeSwitch || i.Emulateur != "eden" || !i.Switch || i.Probleme != "" || i.EbootDir != p {
		t.Fatalf("NSP mal reconnu : %+v", i)
	}
	if i.TitleID != tidJeu || i.Titre != "Super Aventure" || i.Version != "v0" || i.Categorie != "Jeu" || i.NbFichiers != 4 {
		t.Fatalf("fiche NSP : %+v", i)
	}
	if !strings.Contains(i.Detail, "2 contenus") {
		t.Fatalf("détail : %s", i.Detail)
	}
	if trouverJeu(p) != p || !estJeu(p) || analyserDossier(p).TitleID != tidJeu {
		t.Fatal("NSP pas jouable depuis la bibliothèque")
	}
}

func TestSwitchNSPMiseAJourEtDLC(t *testing.T) {
	d := t.TempDir()
	maj := filepath.Join(d, "Super Aventure Update.nsp")
	os.WriteFile(maj, construireNSP(map[string]int{"a.nca": 100, "0100abcd123408000000000000000003.tik": 0x2C0}), 0o644)
	i := analyserFichier(maj)
	if i.Categorie != "Mise à jour" || i.EbootDir != "" || !strings.Contains(i.Probleme, "mise à jour") {
		t.Fatalf("mise à jour : %+v", i)
	}
	dlc := filepath.Join(d, "DLC [0100ABCD12341001].nsp")
	os.WriteFile(dlc, construireNSP(map[string]int{"a.nca": 100}), 0o644)
	i = analyserFichier(dlc)
	if !strings.HasPrefix(i.Categorie, "Contenu additionnel") || i.EbootDir != "" || !strings.Contains(i.Probleme, "DLC") {
		t.Fatalf("DLC : %+v", i)
	}
	if switchJouable(maj) || switchJouable(dlc) || trouverJeu(maj) != "" {
		t.Fatal("une mise à jour ou un DLC ne se lance pas")
	}
	if !strings.Contains(raisonPasJeu(maj), "Installe-le dans Eden") {
		t.Fatal(raisonPasJeu(maj))
	}
}

func TestSwitchNSPAbime(t *testing.T) {
	d := t.TempDir()
	coupe := filepath.Join(d, "coupe.nsp")
	b := nspJeu()
	os.WriteFile(coupe, b[:len(b)-1000], 0o644)
	if i := analyserFichier(coupe); !i.Incomplet || !strings.Contains(i.Probleme, "incomplet") || i.EbootDir != "" {
		t.Fatalf("NSP tronqué : %+v", i)
	}
	faux := filepath.Join(d, "faux.nsp")
	os.WriteFile(faux, []byte(strings.Repeat("pas un nsp ", 100)), 0o644)
	if i := analyserFichier(faux); i.EbootDir != "" || !strings.Contains(i.Probleme, "pas lisible") {
		t.Fatalf("faux NSP : %+v", i)
	}
	vide := filepath.Join(d, "vide.nsp")
	os.WriteFile(vide, construireNSP(map[string]int{"readme.txt": 10}), 0o644)
	if i := analyserFichier(vide); i.EbootDir != "" || !strings.Contains(i.Probleme, "aucun programme") {
		t.Fatalf("NSP sans nca : %+v", i)
	}
}

func TestSwitchXCI(t *testing.T) {
	d := t.TempDir()
	for _, devant := range []bool{false, true} {
		p := filepath.Join(d, "Cartouche (EU) [0100ABCD12340000].xci")
		os.WriteFile(p, construireXCI(0x10000, devant), 0o644)
		i := analyserFichier(p)
		if i.Type != TypeSwitch || i.EbootDir != p || i.TitleID != tidJeu || i.Titre != "Cartouche" || !strings.Contains(i.Detail, "2 Go") {
			t.Fatalf("XCI (zone de clé devant=%v) : %+v", devant, i)
		}
	}
	coupe := filepath.Join(d, "coupe.xci")
	b := construireXCI(0x10000, false)
	os.WriteFile(coupe, b[:0x4000], 0o644)
	if i := analyserFichier(coupe); !i.Incomplet || i.EbootDir != "" {
		t.Fatalf("XCI coupé : %+v", i)
	}
	faux := filepath.Join(d, "faux.xci")
	os.WriteFile(faux, make([]byte, 0x2000), 0o644)
	if i := analyserFichier(faux); i.EbootDir != "" || !strings.Contains(i.Probleme, "HEAD") {
		t.Fatalf("faux XCI : %+v", i)
	}
}

func TestSwitchNRONSONCA(t *testing.T) {
	d := t.TempDir()
	nro := filepath.Join(d, "outil.nro")
	os.WriteFile(nro, construireNRO("Mon Homebrew"), 0o644)
	if i := analyserFichier(nro); i.EbootDir != nro || i.Titre != "Mon Homebrew" || !strings.Contains(i.Categorie, "homebrew") {
		t.Fatalf("NRO : %+v", i)
	}
	nso := filepath.Join(d, "main.nso")
	os.WriteFile(nso, append([]byte("NSO0"), make([]byte, 0x100)...), 0o644)
	if i := analyserFichier(nso); i.EbootDir != nso {
		t.Fatalf("NSO : %+v", i)
	}
	nca := filepath.Join(d, "programme.nca")
	os.WriteFile(nca, make([]byte, 0x4000), 0o644)
	if i := analyserFichier(nca); i.EbootDir != nca || !strings.Contains(i.Detail, "chiffré") {
		t.Fatalf("NCA : %+v", i)
	}
	petit := filepath.Join(d, "petit.nca")
	os.WriteFile(petit, make([]byte, 10), 0o644)
	if i := analyserFichier(petit); i.EbootDir != "" {
		t.Fatalf("NCA trop petit accepté : %+v", i)
	}
}

func TestSwitchRecherche(t *testing.T) {
	d := t.TempDir()
	os.MkdirAll(filepath.Join(d, "Switch", "Jeux"), 0o755)
	os.WriteFile(filepath.Join(d, "Switch", "Jeux", "A [0100ABCD12340000].nsp"), nspJeu(), 0o644)
	os.WriteFile(filepath.Join(d, "Switch", "Jeux", "B.xci"), construireXCI(0x1000, false), 0o644)
	os.WriteFile(filepath.Join(d, "Switch", "Jeux", "MAJ [0100ABCD12340800].nsp"), construireNSP(map[string]int{"a.nca": 1}), 0o644)
	os.WriteFile(filepath.Join(d, "Switch", "Jeux", "contenu.nca"), make([]byte, 0x4000), 0o644) // jamais seul dans une recherche
	trouves := chercherJeux(d)
	if len(trouves) != 2 {
		t.Fatalf("recherche : %v", trouves)
	}
}

func TestEdenDossiers(t *testing.T) {
	u := t.TempDir()
	t.Setenv("USERPROFILE", u)
	t.Setenv("APPDATA", filepath.Join(u, "AppData", "Roaming"))
	t.Setenv("BILLYPKG_DIR", t.TempDir())
	muConfig.Lock()
	config.EdenDossier = ""
	muConfig.Unlock()
	eden := filepath.Join(u, "Desktop", "eden")
	os.MkdirAll(eden, 0o755)
	os.WriteFile(filepath.Join(eden, "eden.exe"), []byte("x"), 0o644)
	if dossierEden() != eden {
		t.Fatalf("Eden non trouvé : %s", dossierEden())
	}
	// pas de dossier user à côté de l'exe → %APPDATA%\eden
	if dossierUtilisateurEden(eden) != filepath.Join(u, "AppData", "Roaming", "eden") {
		t.Fatal(dossierUtilisateurEden(eden))
	}
	if clesEden(eden) || firmwareEden(eden) {
		t.Fatal("ni clés ni firmware au départ")
	}
	e := emulateurParID("eden")
	if e == nil || !e.Installe || !e.Manuel || e.Cles || e.FirmwareOK || e.Console != TypeSwitch || e.DossierCles != filepath.Join(u, "AppData", "Roaming", "eden", "keys") {
		t.Fatalf("fiche Eden : %+v", e)
	}
	// mode portable : un dossier user à côté de l'exe passe devant %APPDATA%
	os.MkdirAll(filepath.Join(eden, "user", "keys"), 0o755)
	os.WriteFile(filepath.Join(eden, "user", "keys", "prod.keys"), []byte("header_key = 00"), 0o644)
	reg := filepath.Join(eden, "user", "nand", "system", "Contents", "registered")
	os.MkdirAll(reg, 0o755)
	os.WriteFile(filepath.Join(reg, "a.nca"), []byte("x"), 0o644)
	os.MkdirAll(filepath.Join(eden, "user", "log"), 0o755)
	os.WriteFile(filepath.Join(eden, "user", "log", "eden_log.txt"), []byte("[   0.000100] Frontend <Info> yuzu/main_window.cpp:502:MainWindow: Eden Version: v0.2.1\n"), 0o644)
	e = emulateurParID("eden")
	if !e.Cles || !e.FirmwareOK || e.Version != "v0.2.1" || e.DossierUser != filepath.Join(eden, "user") {
		t.Fatalf("Eden portable : %+v", e)
	}
	// dossier choisi à la main
	autre := filepath.Join(u, "Jeux", "Eden2")
	os.MkdirAll(autre, 0o755)
	os.WriteFile(filepath.Join(autre, "eden.exe"), []byte("x"), 0o644)
	muConfig.Lock()
	config.EdenDossier = autre
	muConfig.Unlock()
	if dossierEden() != autre {
		t.Fatal("le dossier choisi doit passer devant")
	}
	muConfig.Lock()
	config.EdenDossier = ""
	muConfig.Unlock()
}

func TestArgsEden(t *testing.T) {
	a := argsEden(`C:\Jeux\A.nsp`, Profil{PleinEcran: true})
	if strings.Join(a, "|") != `-f|-g|C:\Jeux\A.nsp` {
		t.Fatal(a)
	}
	if a := argsEden(`C:\Jeux\A.nsp`, Profil{}); strings.Join(a, "|") != `-g|C:\Jeux\A.nsp` {
		t.Fatal(a)
	}
}

func TestDiagnosticEden(t *testing.T) {
	t.Setenv("USERPROFILE", t.TempDir())
	t.Setenv("APPDATA", t.TempDir())
	entete := "[   0.000100] Frontend <Info> yuzu/main_window.cpp:502:MainWindow: Eden Version: v0.2.1\n"
	// clés absentes : Eden affiche une fenêtre d'erreur puis l'utilisateur le ferme (code 0)
	j := entete + "[   3.120000] Frontend <Critical> yuzu/main_window.cpp:1979:LoadROM: Failed to load ROM! (0007-000D)\n"
	d := diagnostiquer("eden", j, 0, 12)
	if !d.Grave || d.Cle != "cles-switch" || d.Version != "v0.2.1" || !strings.Contains(d.Explication, "prod.keys") || !strings.Contains(strings.Join(d.Conseils, " "), "Lockpick_RCM") {
		t.Fatalf("clés absentes : %+v", d)
	}
	j = entete + "[   3.1] Core <Critical> core/core.cpp:308:Load: Failed to load ROM (Error The titlekey for this Rights ID could not be found.)!\n"
	if d := diagnostiquer("eden", j, 0, 5); d.Cle != "cles-switch" {
		t.Fatalf("titlekey : %+v", d)
	}
	if d := diagnostiquer("eden", entete+"[ 1.0] Frontend <Critical> x:1:f: Failed to obtain loader for C:\\a.nsp!\n", 0, 5); d.Cle != "format-switch" || !d.Grave {
		t.Fatalf("loader : %+v", d)
	}
	if d := diagnostiquer("eden", entete+"[ 1.0] Frontend <Critical> x:1:f: Failed to load ROM! (0007-0018)\n", 0, 5); d.Cle != "chargement-switch" || !strings.Contains(d.Explication, "0007 0018") {
		t.Fatalf("autre erreur : %+v", d)
	}
	if d := diagnostiquer("eden", entete+"[ 9.0] Frontend <Info> x:1:f: Eden starting...\n", 0, 600); d.Grave || d.Cle != "ferme" {
		t.Fatalf("partie normale : %+v", d)
	}
	if d := diagnostiquer("eden", entete, int(int32(-1073741819)), 30); d.Cle != "acces-memoire" || !strings.Contains(d.Titre, "planté") {
		t.Fatalf("plantage : %+v", d)
	}
}

func TestNiveauLigneEden(t *testing.T) {
	cas := map[string]string{
		"[Eden] [   3.1] Frontend <Critical> yuzu/main_window.cpp:1979:LoadROM: Failed to load ROM! (0007-000D)": "ko",
		"[Eden] [   3.1] Core <Error> core/core.cpp:319:Load: Failed to find program id for ROM!":                  "ko",
		"[Eden] [   3.1] Render_Vulkan <Warning> video_core/x.cpp:1:f: missing extension":                         "warn",
		"[Eden] [   3.1] Core <Info> core/core.cpp:1:f: Loading failed state cache entry (normal)":                 "",
	}
	for l, attendu := range cas {
		if n := niveauLigne(l); n != attendu {
			t.Fatalf("%q → %q, attendu %q", l, n, attendu)
		}
	}
}

// TestPartieEdenBoutEnBout : faux eden.exe (script) qui écrit son journal comme Eden et s'arrête sur des
// clés absentes ; BillyPKG doit passer « -g <jeu> » (plein écran : réglage du jeu, désactivé par défaut), suivre le journal et expliquer la cause.
func TestPartieEdenBoutEnBout(t *testing.T) {
	u := t.TempDir()
	t.Setenv("USERPROFILE", u)
	t.Setenv("APPDATA", filepath.Join(u, "AppData", "Roaming"))
	t.Setenv("BILLYPKG_DIR", t.TempDir())
	eden := filepath.Join(u, "Desktop", "eden")
	os.MkdirAll(eden, 0o755)
	script := `#!/bin/sh
echo "$@" > "` + filepath.Join(eden, "args.txt") + `"
L="$APPDATA/eden/log"; mkdir -p "$L"
echo "[   0.000100] Frontend <Info> yuzu/main_window.cpp:502:MainWindow: Eden Version: v0.2.1" > "$L/eden_log.txt"
sleep 1
echo "[   1.500000] Frontend <Critical> yuzu/main_window.cpp:1979:LoadROM: Failed to load ROM! (0007-000D)" >> "$L/eden_log.txt"
sleep 1
exit 0
`
	os.WriteFile(filepath.Join(eden, "eden.exe"), []byte(script), 0o755)
	jeu := filepath.Join(u, "Jeux", "Aventure [0100ABCD12340000].nsp")
	os.MkdirAll(filepath.Dir(jeu), 0o755)
	os.WriteFile(jeu, nspJeu(), 0o644)
	p, err := lancerPartie("eden", jeu)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(p.Commande, "eden.exe -g ") || p.TitleID != tidJeu || p.Type != TypeSwitch {
		t.Fatalf("partie : %+v", p)
	}
	for i := 0; i < 100 && partieEnCours(); i++ {
		time.Sleep(100 * time.Millisecond)
	}
	f := partieParID(p.ID)
	if f == nil || f.Etat != "plante" || f.Diagnostic == nil || f.Diagnostic.Cle != "cles-switch" || f.Diagnostic.Version != "v0.2.1" {
		t.Fatalf("fin de partie : %+v %+v", f, f.Diagnostic)
	}
	b, _ := os.ReadFile(filepath.Join(eden, "args.txt"))
	if strings.TrimSpace(string(b)) != "-g "+jeu {
		t.Fatalf("arguments reçus par Eden : %q", b)
	}
	j, _ := os.ReadFile(f.Journal)
	if !strings.Contains(string(j), "[Eden] [   1.500000] Frontend <Critical>") || !strings.Contains(string(j), "n'a pas de clés") {
		t.Fatalf("journal : %s", j)
	}
	if !strings.Contains(rapportTexte(f), "Il manque les clés de la Switch") {
		t.Fatal(rapportTexte(f))
	}
}
