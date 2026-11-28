package main

import (
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// construirePKG3 : faux pkg PS3 avec le vrai format d'en-tête (rpcs3/Crypto/unpkg.h) et des métadonnées.
func construirePKG3(plateforme uint16, contentID string, drm, contenu, drapeaux uint32, version [2]byte, tronquer int) []byte {
	meta := []byte{}
	paquet := func(id uint32, d []byte) {
		h := make([]byte, 8)
		binary.BigEndian.PutUint32(h, id)
		binary.BigEndian.PutUint32(h[4:], uint32(len(d)))
		meta = append(meta, append(h, d...)...)
	}
	u32 := func(v uint32) []byte { b := make([]byte, 4); binary.BigEndian.PutUint32(b, v); return b }
	paquet(1, u32(drm))
	paquet(2, u32(contenu))
	paquet(3, u32(drapeaux))
	paquet(8, []byte{0, 0x04, 0x21, 0x00, 0, 0, version[0], version[1]})
	h := make([]byte, 0xC0)
	copy(h, magicPKG3)
	binary.BigEndian.PutUint16(h[4:], 0x8000)
	binary.BigEndian.PutUint16(h[6:], plateforme)
	binary.BigEndian.PutUint32(h[8:], 0xC0)
	binary.BigEndian.PutUint32(h[12:], 4)
	binary.BigEndian.PutUint32(h[16:], uint32(len(meta)))
	donnees := make([]byte, 5000)
	total := 0xC0 + len(meta) + len(donnees)
	binary.BigEndian.PutUint64(h[0x18:], uint64(total))
	binary.BigEndian.PutUint64(h[0x20:], uint64(0xC0+len(meta)))
	binary.BigEndian.PutUint64(h[0x28:], uint64(len(donnees)))
	copy(h[0x30:], contentID)
	b := append(append(h, meta...), donnees...)
	return b[:len(b)-tronquer]
}

func TestAnalysePkgPS3(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	f := filepath.Join(home, "jeu.pkg")
	os.WriteFile(f, construirePKG3(1, "EP0001-NPEB00001_00-TESTTESTTESTTEST", 2, 5, 0x0E, [2]byte{1, 2}, 0), 0o644)
	i := analyserFichier(f)
	if i.Type != TypePS3 || i.Emulateur != "rpcs3" || i.TitleID != "NPEB00001" || i.ContentID != "EP0001-NPEB00001_00-TESTTESTTESTTEST" {
		t.Fatalf("identité : %+v", i)
	}
	if i.Version != "01.02" || i.Categorie != "Jeu" || !i.Licence || !i.Installable || i.Extractible || i.Probleme != "" || i.PS3 == nil || i.PS3.Firmware != "4.21" || i.TailleJeu != 5000 {
		t.Fatalf("détails : %+v %+v", i, i.PS3)
	}
	// mise à jour (drapeau PATCH), licence libre
	os.WriteFile(f, construirePKG3(1, "UP0001-BLUS30001_00-PATCHPATCHPATCH0", 3, 4, 0x10, [2]byte{1, 5}, 0), 0o644)
	i = analyserFichier(f)
	if i.Categorie != "Mise à jour" || i.Licence || i.TitleID != "BLUS30001" {
		t.Fatalf("mise à jour : %+v", i)
	}
	// PSP / Vita
	os.WriteFile(f, construirePKG3(2, "UP0001-PCSE00001_00-VITAVITAVITAVITA", 3, 0x15, 0, [2]byte{1, 0}, 0), 0o644)
	if i = analyserFichier(f); i.Installable || !strings.Contains(i.Probleme, "PS Vita") {
		t.Fatalf("vita : %+v", i)
	}
	// incomplet
	os.WriteFile(f, construirePKG3(1, "EP0001-NPEB00001_00-TESTTESTTESTTEST", 3, 5, 0, [2]byte{1, 0}, 1000), 0o644)
	if i = analyserFichier(f); !i.Incomplet || i.Installable {
		t.Fatalf("incomplet : %+v", i)
	}
	// déjà installé dans RPCS3 : nom repris
	jeu := filepath.Join(home, "RPCS3", "dev_hdd0", "game", "NPEB00001")
	fauxJeuPS3(t, jeu, false, "NPEB00001", "Jeu PSN", "HG")
	os.WriteFile(filepath.Join(home, "RPCS3", "rpcs3.exe"), []byte("x"), 0o644)
	os.WriteFile(f, construirePKG3(1, "EP0001-NPEB00001_00-TESTTESTTESTTEST", 3, 5, 0, [2]byte{1, 0}, 0), 0o644)
	if i = analyserFichier(f); !i.DejaInstalle || i.Titre != "Jeu PSN" || !i.Icone {
		t.Fatalf("déjà installé : %+v", i)
	}
}

// fauxJeuPS3 : disque (PS3_GAME/…) ou jeu PSN/installé (PARAM.SFO + USRDIR/EBOOT.BIN).
func fauxJeuPS3(t *testing.T, dir string, disque bool, id, titre, cat string) {
	base := dir
	if disque {
		base = filepath.Join(dir, "PS3_GAME")
	}
	os.MkdirAll(filepath.Join(base, "USRDIR"), 0o755)
	os.WriteFile(filepath.Join(base, "USRDIR", "EBOOT.BIN"), []byte("SCE"), 0o644)
	os.WriteFile(filepath.Join(base, "PARAM.SFO"), construireSFO(map[string]string{"TITLE": titre, "TITLE_ID": id, "APP_VER": "01.00", "CATEGORY": cat}), 0o644)
	os.WriteFile(filepath.Join(base, "ICON0.PNG"), png, 0o644)
}

func TestReconnaissanceJeuxPS3(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	disque := filepath.Join(home, "Jeux PS3", "Mon disque")
	fauxJeuPS3(t, disque, true, "BLES01234", "Jeu Disque", "DG")
	i := analyserDossier(disque)
	if i.Type != TypePS3 || i.TitleID != "BLES01234" || i.Titre != "Jeu Disque" || i.Categorie != "Jeu (disque)" || i.EbootDir != disque || !i.Icone || i.Emulateur != "rpcs3" {
		t.Fatalf("disque : %+v", i)
	}
	// dossier parent : le jeu est trouvé un niveau plus bas
	if trouverJeu(filepath.Join(home, "Jeux PS3")) != disque {
		t.Fatal("disque non trouvé depuis le dossier parent")
	}
	// jeu PSN avec noms en minuscules
	psn := filepath.Join(home, "Jeux PS3", "NPUB30001")
	os.MkdirAll(filepath.Join(psn, "usrdir"), 0o755)
	os.WriteFile(filepath.Join(psn, "usrdir", "eboot.bin"), []byte("SCE"), 0o644)
	os.WriteFile(filepath.Join(psn, "param.sfo"), construireSFO(map[string]string{"TITLE": "Jeu PSN", "TITLE_ID": "NPUB30001", "CATEGORY": "HG", "VERSION": "01.01"}), 0o644)
	if j := jeuPS3(psn); j == nil || j.Disque {
		t.Fatalf("PSN : %+v", j)
	}
	if i = analyserDossier(psn); i.Version != "01.01" || i.Titre != "Jeu PSN" {
		t.Fatalf("PSN : %+v", i)
	}
	// mise à jour seule : pas un jeu
	maj := filepath.Join(home, "maj", "BLES01234")
	fauxJeuPS3(t, maj, false, "BLES01234", "Jeu Disque", "GD")
	if estJeu(maj) || !strings.Contains(raisonPasJeu(maj), "mise à jour") {
		t.Fatalf("une mise à jour a été prise pour un jeu : %s", raisonPasJeu(maj))
	}
	// jeu incomplet
	inc := filepath.Join(home, "incomplet")
	os.MkdirAll(filepath.Join(inc, "PS3_GAME"), 0o755)
	os.WriteFile(filepath.Join(inc, "PS3_GAME", "PARAM.SFO"), construireSFO(map[string]string{"TITLE_ID": "BLES09999"}), 0o644)
	if estJeu(inc) || !strings.Contains(raisonPasJeu(inc), "EBOOT.BIN") {
		t.Fatalf("incomplet : %s", raisonPasJeu(inc))
	}
	// recherche : 2 jeux PS3, la mise à jour ignorée
	if n := len(chercherJeux(home)); n != 2 {
		t.Fatalf("recherche : %d jeux (%v)", n, chercherJeux(home))
	}
}

func TestBibliothequeRPCS3(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("BILLYPKG_DIR", filepath.Join(home, "billypkg"))
	rp := filepath.Join(home, "RPCS3")
	os.MkdirAll(rp, 0o755)
	os.WriteFile(filepath.Join(rp, "rpcs3.exe"), []byte("x"), 0o644)
	fauxJeuPS3(t, filepath.Join(rp, "dev_hdd0", "game", "NPEB00001"), false, "NPEB00001", "Jeu installé", "HG")
	fauxJeuPS3(t, filepath.Join(rp, "dev_hdd0", "game", "BLES01234"), false, "BLES01234", "MAJ", "GD")
	disque := filepath.Join(home, "D", "Jeu disque")
	fauxJeuPS3(t, disque, true, "BLES01234", "Jeu Disque", "DG")
	os.MkdirAll(filepath.Join(rp, "config"), 0o755)
	os.WriteFile(filepath.Join(rp, "config", "games.yml"), []byte("BLES01234: "+filepath.ToSlash(disque)+"/\nBLUS99999: /nexiste/pas/\n"), 0o644)
	config = Config{}
	l := bibliotheque()
	if len(l) != 2 {
		t.Fatalf("bibliothèque : %+v", l)
	}
	for _, j := range l {
		if j.Type != TypePS3 || j.Emulateur != "rpcs3" || j.Source != "rpcs3" {
			t.Fatalf("jeu : %+v", j)
		}
	}
}

func TestEcrireYAML(t *testing.T) {
	cle := []string{"Video", "Performance Overlay", "Enabled"}
	if got := ecrireYAML("", cle, "true"); got != "Video:\n  Performance Overlay:\n    Enabled: true\n" {
		t.Fatalf("vide : %q", got)
	}
	complet := "Core:\n  PPU Decoder: Recompiler (LLVM)\nVideo:\n  Renderer: Vulkan\n  Performance Overlay:\n    Enabled: false\n    Font size (px): 10\n  Vulkan:\n    Adapter: \"\"\nAudio:\n  Renderer: Cubeb\n"
	got := ecrireYAML(complet, cle, "true")
	if got != strings.Replace(complet, "Enabled: false", "Enabled: true", 1) {
		t.Fatalf("complet : %q", got)
	}
	sans := "Video:\n  Renderer: Vulkan\nAudio:\n  Renderer: Cubeb\n"
	got = ecrireYAML(sans, cle, "true")
	if got != "Video:\n  Renderer: Vulkan\n  Performance Overlay:\n    Enabled: true\nAudio:\n  Renderer: Cubeb\n" {
		t.Fatalf("ajout dans le bloc : %q", got)
	}
	// une clé « Enabled » d'un autre bloc ne doit pas être touchée
	autre := "Net:\n  Enabled: false\nVideo:\n  Vulkan:\n    Enabled: false\n"
	got = ecrireYAML(autre, cle, "true")
	if !strings.HasPrefix(got, "Net:\n  Enabled: false\nVideo:\n  Vulkan:\n    Enabled: false\n  Performance Overlay:\n    Enabled: true\n") {
		t.Fatalf("autre bloc : %q", got)
	}
	// fins de ligne Windows gardées
	if got = ecrireYAML("Video:\r\n  Renderer: Vulkan\r\n", cle, "false"); !strings.Contains(got, "\r\n    Enabled: false\r\n") {
		t.Fatalf("CRLF : %q", got)
	}
}

func TestProfilRPCS3EtReinitialisation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("BILLYPKG_DIR", filepath.Join(home, "billypkg"))
	os.MkdirAll(filepath.Join(home, "RPCS3"), 0o755)
	os.WriteFile(filepath.Join(home, "RPCS3", "rpcs3.exe"), []byte("x"), 0o644)
	config = Config{}
	p := profilDefaut()
	if err := appliquerProfilRPCS3("BLES01234", p); err != nil {
		t.Fatal(err)
	}
	f := cheminConfigRPCS3("BLES01234")
	b, _ := os.ReadFile(f)
	if string(b) != "Video:\n  Performance Overlay:\n    Enabled: true\n" {
		t.Fatalf("créé : %q", b)
	}
	retirerProfilRPCS3("BLES01234")
	if existe(f) {
		t.Fatal("notre fichier n'a pas été retiré")
	}
	// fichier de l'utilisateur : fusion puis original remis
	orig := "Core:\n  SPU Block Size: Safe\nVideo:\n  Resolution Scale: 150\n"
	os.WriteFile(f, []byte(orig), 0o644)
	p.AfficherFPS = false
	appliquerProfilRPCS3("BLES01234", p)
	b, _ = os.ReadFile(f)
	if !strings.Contains(string(b), "Resolution Scale: 150\n  Performance Overlay:\n    Enabled: false") {
		t.Fatalf("fusion : %q", b)
	}
	retirerProfilRPCS3("BLES01234")
	if b, _ = os.ReadFile(f); string(b) != orig {
		t.Fatalf("original non remis : %q", b)
	}
	// identifiant dangereux ignoré
	if appliquerProfilRPCS3("../../x", p) != nil || existe(filepath.Join(home, "RPCS3", "config", "custom_configs", "config_../../x.yml")) {
		t.Fatal("chemin dangereux")
	}
	j := &JeuPS3{Eboot: `C:\Jeux\X\PS3_GAME\USRDIR\EBOOT.BIN`}
	p.PleinEcran = true
	if a := strings.Join(argsRPCS3(j, p), " "); a != `--no-gui --fullscreen C:\Jeux\X\PS3_GAME\USRDIR\EBOOT.BIN` {
		t.Fatalf("arguments : %s", a)
	}
}

func TestDiagnosticRPCS3(t *testing.T) {
	cas := []struct {
		journal string
		code    int
		duree   int64
		cle     string
	}{
		{"RPCS3 v0.0.43-20664-6ecaa560 Alpha | master\n·E 0:00:00.5 SYS: Boot failed: reason: Firmware is missing, path: X", 1, 2, "firmware"},
		{"·E 0:00:01 SYS: The game's required firmware version is higher than the installed firmware's version.", 1, 2, "firmware-ancien"},
		{"·E 0:00:01 SELF: Can't find RAP file for NPDRM decryption!\n·F 0:00:01 SYS: Failed to decrypt content", 1, 3, "licence"},
		{"·E SYS: Boot failed: reason: Missing decryption key for the disc, path: X", 1, 3, "cle-disque"},
		{"·E SYS: Boot failed: reason: Invalid file or folder, path: X", 1, 1, "demarrage"},
		{"·E 0:01:00 PPU: LLVM: Failed to load module libfoo", 1, 100, "ppu-llvm"},
		// partie normale de 10 min avec des erreurs bénignes dans le journal : pas un plantage
		{"RPCS3 v0.0.43-20664-6ecaa560 Alpha\n·E 0:00:10 cellAudio: error something\n·W 0:00:11 sys_fs: missing file", 0, 600, "ferme"},
	}
	for _, c := range cas {
		d := diagnostiquer("rpcs3", c.journal, c.code, c.duree)
		if d.Cle != c.cle {
			t.Fatalf("%q → %s (attendu %s)", c.journal, d.Cle, c.cle)
		}
	}
	if d := diagnostiquer("rpcs3", "RPCS3 v0.0.43-20664-6ecaa560 Alpha", 0, 600); d.Version != "0.0.43-20664-6ecaa560" {
		t.Fatalf("version : %q", d.Version)
	}
	if niveauLigne("[RPCS3] ·F 0:00:01 SYS: boom") != "ko" || niveauLigne("·W 0:00:01 x") != "warn" || niveauLigne("·! 0:00:01 SYS: Boot successful.") != "" {
		t.Fatal("niveaux RPCS3")
	}
}

func TestFirmwareEtVersionRPCS3(t *testing.T) {
	d := t.TempDir()
	if firmwarePS3(d) != "" {
		t.Fatal("pas de firmware attendu")
	}
	os.MkdirAll(filepath.Join(d, "dev_flash", "vsh", "etc"), 0o755)
	os.WriteFile(filepath.Join(d, "dev_flash", "vsh", "etc", "version.txt"), []byte("release:04.9300:\nbuild:..."), 0o644)
	if v := firmwarePS3(d); v != "4.93" {
		t.Fatalf("firmware : %q", v)
	}
	if v := versionRPCS3Lisible("build-6ecaa5607ad5", "rpcs3-v0.0.43-20664-6ecaa560_win64_msvc.7z"); v != "0.0.43-20664" {
		t.Fatalf("version : %q", v)
	}
	if !memeVersion("git:6ecaa560", "build-6ecaa5607ad51159291a82ba78d54fae2fcb8f35") || memeVersion("git:9c93ec0b", "build-6ecaa5607ad51159291a82ba78d54fae2fcb8f35") {
		t.Fatal("comparaison des versions RPCS3")
	}
	m := reVersionRPCS3.FindStringSubmatch("RPCS3 0.0.43-20664-6ecaa560 Alpha")
	if m == nil || m[1] != "0.0.43-20664" || m[2] != "6ecaa560" {
		t.Fatalf("--version : %v", m)
	}
}

// TestInstallerSurPlace7z : une archive .7z (format de RPCS3) s'installe en gardant config/ et dev_*.
func TestInstallerSurPlace7z(t *testing.T) {
	if _, err := exec.LookPath("7z"); err != nil {
		t.Skip("7z absent")
	}
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "rpcs3.exe"), []byte("NOUVEAU"), 0o644)
	os.MkdirAll(filepath.Join(src, "config", "input_configs"), 0o755)
	os.WriteFile(filepath.Join(src, "config", "input_configs", "gamecontrollerdb.txt"), []byte("db"), 0o644)
	os.MkdirAll(filepath.Join(src, "GuiConfigs"), 0o755)
	os.WriteFile(filepath.Join(src, "GuiConfigs", "Darker Style by TheMitoSan.qss"), []byte("qss neuf"), 0o644)
	arch := filepath.Join(t.TempDir(), "rpcs3.7z.part")
	if out, err := exec.Command("7z", "a", "-t7z", "-bd", arch[:len(arch)-5], filepath.Join(src, "*")).CombinedOutput(); err != nil {
		t.Fatalf("7z : %v %s", err, out)
	}
	os.Rename(arch[:len(arch)-5], arch)
	dest := t.TempDir()
	os.MkdirAll(filepath.Join(dest, "config"), 0o755)
	os.WriteFile(filepath.Join(dest, "config", "config.yml"), []byte("mes réglages"), 0o644)
	os.MkdirAll(filepath.Join(dest, "dev_hdd0", "game"), 0o755)
	os.WriteFile(filepath.Join(dest, "dev_hdd0", "game", "save"), []byte("partie"), 0o644)
	os.WriteFile(filepath.Join(dest, "rpcs3.exe"), []byte("ANCIEN"), 0o644)
	os.MkdirAll(filepath.Join(dest, "GuiConfigs"), 0o755)
	os.WriteFile(filepath.Join(dest, "GuiConfigs", "CurrentSettings.ini"), []byte("ma fenêtre"), 0o644)
	if err := installerSurPlace(arch, dest); err != nil {
		t.Fatal(err)
	}
	lire := func(p ...string) string { b, _ := os.ReadFile(filepath.Join(append([]string{dest}, p...)...)); return string(b) }
	if lire("rpcs3.exe") != "NOUVEAU" || lire("config", "config.yml") != "mes réglages" || lire("dev_hdd0", "game", "save") != "partie" ||
		lire("GuiConfigs", "CurrentSettings.ini") != "ma fenêtre" || lire("GuiConfigs", "Darker Style by TheMitoSan.qss") != "qss neuf" {
		t.Fatal("contenu après installation 7z incorrect")
	}
}

func TestFrequenceShad(t *testing.T) {
	p := profilDefaut()
	if surchargesShad(p)["GPU"]["vblank_frequency"] != 60 {
		t.Fatal("60 par défaut")
	}
	p.Frequence = 144
	if surchargesShad(p)["GPU"]["vblank_frequency"] != 144 {
		t.Fatal("144")
	}
	p.Frequence = 0 // profil de la 1.1
	if surchargesShad(p)["GPU"]["vblank_frequency"] != 60 {
		t.Fatal("ancien profil")
	}
	p.Frequence = 1000
	if frequenceValide(p.Frequence) != 60 {
		t.Fatal("valeur folle acceptée")
	}
}

// TestInstallationPS3BoutEnBout : faux « rpcs3.exe » (script) qui fait ce que fait RPCS3 en --headless --installpkg.
func TestInstallationPS3BoutEnBout(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("BILLYPKG_DIR", filepath.Join(home, "billypkg"))
	t.Setenv("BILLYPKG_PROCESSUS", "")
	rp := filepath.Join(home, "RPCS3")
	os.MkdirAll(rp, 0o755)
	sfo := filepath.Join(home, "PARAM.SFO")
	os.WriteFile(sfo, construireSFO(map[string]string{"TITLE": "Jeu Installé", "TITLE_ID": "NPEB00001", "CATEGORY": "HG", "APP_VER": "01.00"}), 0o644)
	script := `#!/bin/sh
[ "$1" = "--headless" ] && [ "$2" = "--installpkg" ] || exit 3
mkdir -p log
if [ -f "$3.ko" ]; then echo "·E 0:00:01 SYS: Failed to install $3 (title_id=NPEB00001, title=Jeu Installé, version=01.00)." > log/RPCS3.log; exit 0; fi
mkdir -p dev_hdd0/game/NPEB00001/USRDIR
cp "` + sfo + `" dev_hdd0/game/NPEB00001/PARAM.SFO
echo SCE > dev_hdd0/game/NPEB00001/USRDIR/EBOOT.BIN
echo "·! 0:00:02 SYS: Successfully installed $3 (title_id=NPEB00001, title=Jeu Installé, version=01.00)." > log/RPCS3.log
`
	os.WriteFile(filepath.Join(rp, "rpcs3.exe"), []byte(script), 0o755)
	pkg := filepath.Join(home, "jeu.pkg")
	os.WriteFile(pkg, construirePKG3(1, "EP0001-NPEB00001_00-TESTTESTTESTTEST", 3, 5, 0, [2]byte{1, 0}, 0), 0o644)
	config = Config{}
	attendre := func() *Travail {
		for i := 0; i < 100; i++ {
			if c := travailCopie(); c != nil && c.Etat != "en_cours" {
				return c
			}
			time.Sleep(100 * time.Millisecond)
		}
		t.Fatal("installation jamais terminée")
		return nil
	}
	if err := demarrerInstallPS3(analyserFichier(pkg)); err != nil {
		t.Fatal(err)
	}
	c := attendre()
	if c.Etat != "fini" || c.Titre != "Jeu Installé" || !strings.HasSuffix(c.DossierJeu, filepath.Join("game", "NPEB00001")) {
		t.Fatalf("fin : %+v", c)
	}
	if len(config.Historique) != 1 || config.Historique[0].Etat != "fini" || config.Historique[0].Type != TypePS3 {
		t.Fatalf("historique : %+v", config.Historique)
	}
	if l := bibliotheque(); len(l) != 1 || l[0].Titre != "Jeu Installé" || l[0].Emulateur != "rpcs3" {
		t.Fatalf("bibliothèque : %+v", l)
	}
	// échec annoncé par RPCS3
	os.WriteFile(pkg+".ko", nil, 0o644)
	if err := demarrerInstallPS3(analyserFichier(pkg)); err != nil {
		t.Fatal(err)
	}
	if c = attendre(); c.Etat != "erreur" || !strings.Contains(c.Message, "RPCS3 a refusé") {
		t.Fatalf("échec : %+v", c)
	}
	// RPCS3 ouvert : refus clair
	t.Setenv("BILLYPKG_PROCESSUS", "rpcs3.exe")
	if err := demarrerInstallPS3(analyserFichier(pkg)); err == nil || !strings.Contains(err.Error(), "RPCS3 est ouvert") {
		t.Fatalf("RPCS3 ouvert : %v", err)
	}
}

func TestTraductionInstallPS3(t *testing.T) {
	// texte réel relevé sur le PC de l'utilisateur (RPCS3 0.0.43, faux paquet)
	j := "·E 0:00:00.331681 PKG: Unknown PKG platform (0x0)\n·E 0:00:00.331721 GUI: Cannot install invalid package: ''"
	if m := traduireErreurPS3(j, nil); !strings.Contains(m, "en-tête n'est pas valide") {
		t.Fatal(m)
	}
	if m := traduireErreurPS3("Partially installed x", nil); !strings.Contains(m, "arrêtée en cours de route") {
		t.Fatal(m)
	}
}
