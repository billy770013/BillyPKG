package main

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func faireZip(t *testing.T, fichiers map[string]string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, c := range fichiers {
		w, err := z.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(c))
	}
	z.Close()
	return b.Bytes()
}

func TestChoisirReleaseLaPlusRecenteParDate(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.Parse(time.RFC3339, s); return x }
	rels := []Release{ // ordre de l'API volontairement trompeur (vrai cas KytyPS5 du 26/11)
		{Tag: "KytyPS5-2026-11-26-b3d8c04", Publie: d("2026-11-26T20:06:36Z"), Assets: []Asset{{Nom: "KytyPS5-2026-11-26-b3d8c04-Windows-x64.zip", Digest: "sha256:aa"}}},
		{Tag: "KytyPS5-2026-11-26-9cbaf94", Publie: d("2026-11-26T19:46:21Z"), Assets: []Asset{{Nom: "KytyPS5-2026-11-26-9cbaf94-Windows-x64.zip", Digest: "sha256:bb"}}},
		{Tag: "KytyPS5-2026-11-26-61db2f8", Publie: d("2026-11-26T23:01:43Z"), Assets: []Asset{{Nom: "KytyPS5-2026-11-26-61db2f8-Windows-x64.zip", Digest: "sha256:cc"}}},
		{Tag: "KytyPS5-2026-11-27-sansasset", Publie: d("2026-11-27T10:00:00Z")},
		{Tag: "KytyPS5-2026-11-28-sansdigest", Publie: d("2026-11-28T10:00:00Z"), Assets: []Asset{{Nom: "KytyPS5-2026-11-28-x-Windows-x64.zip"}}},
	}
	r, a := choisirRelease(rels, composantParID("kyty").motif, true)
	if r == nil || r.Tag != "KytyPS5-2026-11-26-61db2f8" || !strings.HasSuffix(a.Digest, "cc") {
		t.Fatalf("mauvais choix : %+v", r)
	}
	shad := []Release{
		{Tag: "Pre-release-shadPS4-2026-11-28-3af540b", Pre: true, Publie: d("2026-11-28T08:29:37Z"), Assets: []Asset{{Nom: "shadps4-win64-sdl-2026-11-28-3af540b.zip", Digest: "sha256:01"}}},
		{Tag: "v.0.21.0", Publie: d("2026-10-30T13:38:45Z"), Assets: []Asset{{Nom: "shadps4-win64-sdl-0.21.0.zip", Digest: "sha256:02"}, {Nom: "shadps4-linux-sdl.zip", Digest: "sha256:03"}}},
	}
	if r, _ := choisirRelease(shad, composantParID("shadps4").motif, false); r == nil || r.Tag != "v.0.21.0" {
		t.Fatalf("stable attendue : %+v", r)
	}
	if r, _ := choisirRelease(shad, composantParID("shadps4").motif, true); r == nil || !r.Pre {
		t.Fatalf("version de test attendue : %+v", r)
	}
}

func TestMemeVersion(t *testing.T) {
	cas := []struct {
		inst, tag string
		ok        bool
	}{
		{"v.0.21.0", "v.0.21.0", true},
		{"v.0.21.0", "v.0.22.0", false},
		{"git:61db2f8", "KytyPS5-2026-11-26-61db2f8", true},
		{"git:61db2f8", "KytyPS5-2026-11-26-b3d8c04", false},
		{"git:1c35b9b147a8e67474fba6500bdfc309bef6f8e1", "shadPS4QtLauncher-2026-11-19-1c35b9b147a8e67474fba6500bdfc309bef6f8e1", true},
		{"?", "v.0.21.0", false},
		{"", "v.0.21.0", false},
	}
	for _, c := range cas {
		if memeVersion(c.inst, c.tag) != c.ok {
			t.Errorf("memeVersion(%q,%q) != %v", c.inst, c.tag, c.ok)
		}
	}
}

func TestVersionExe(t *testing.T) {
	b := append([]byte("MZ...."), utf16le("ProductVersion")...)
	b = append(b, 0, 0, 0, 0)
	b = append(b, utf16le("0.21.0.0")...)
	b = append(b, 0, 0)
	p := filepath.Join(t.TempDir(), "x.exe")
	os.WriteFile(p, b, 0o644)
	if v := versionExe(p); v != "0.21.0.0" {
		t.Fatalf("version lue : %q", v)
	}
}

func TestInstallerSurPlaceGardeLesReglages(t *testing.T) {
	dest := t.TempDir()
	os.WriteFile(filepath.Join(dest, "shadPS4.exe"), []byte("ancien exe"), 0o644)
	os.WriteFile(filepath.Join(dest, "config.json"), []byte("réglages perso"), 0o644)
	os.MkdirAll(filepath.Join(dest, "user"), 0o755)
	os.WriteFile(filepath.Join(dest, "user", "sauvegarde.bin"), []byte("save"), 0o644)
	os.WriteFile(filepath.Join(dest, "perso.txt"), []byte("à moi"), 0o644)
	z := faireZip(t, map[string]string{
		"shadps4/shadPS4.exe":          "nouvel exe",
		"shadps4/config.json":          "réglages par défaut",
		"shadps4/user/sauvegarde.bin":  "écrasé ?",
		"shadps4/Qt6Core.dll":          "dll",
		"shadps4/plugins/qwindows.dll": "plugin",
	})
	zp := filepath.Join(t.TempDir(), "a.zip")
	os.WriteFile(zp, z, 0o644)
	if err := installerSurPlace(zp, dest); err != nil {
		t.Fatal(err)
	}
	lire := func(n string) string { b, _ := os.ReadFile(filepath.Join(dest, n)); return string(b) }
	if lire("shadPS4.exe") != "nouvel exe" || lire("Qt6Core.dll") != "dll" || lire("plugins/qwindows.dll") != "plugin" {
		t.Fatal("fichiers du programme non mis à jour")
	}
	if lire("config.json") != "réglages perso" || lire("user/sauvegarde.bin") != "save" || lire("perso.txt") != "à moi" {
		t.Fatal("un réglage ou une sauvegarde a été écrasé")
	}
	if m, _ := filepath.Glob(filepath.Join(dest, "*.billypkg-*")); len(m) != 0 {
		t.Fatalf("restes : %v", m)
	}
	// archive piégée : refusée, rien de modifié
	zp2 := filepath.Join(t.TempDir(), "b.zip")
	os.WriteFile(zp2, faireZip(t, map[string]string{"../evade.exe": "x", "ok.dll": "y"}), 0o644)
	if err := installerSurPlace(zp2, dest); err == nil {
		t.Fatal("chemin dangereux accepté")
	}
	if existe(filepath.Join(filepath.Dir(dest), "evade.exe")) {
		t.Fatal("fichier écrit hors du dossier")
	}
}

// Faux GitHub : vérification + installation complète d'un composant, avec contrôle de l'empreinte.
func TestVerifierEtInstallerComposant(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("BILLYPKG_DIR", filepath.Join(home, "billypkg"))
	os.MkdirAll(filepath.Join(home, "KytyPS5"), 0o755)
	os.WriteFile(filepath.Join(home, "KytyPS5", "kyty_emulator.exe"), []byte("#!/bin/sh\necho 'Release, ver = 0.3.0, git = 61db2f8'\n"), 0o755)
	os.WriteFile(filepath.Join(home, "KytyPS5", "settings.ini"), []byte("à garder"), 0o644)
	z := faireZip(t, map[string]string{"kyty_emulator.exe": "#!/bin/sh\necho 'git = b9a1c2d'\n", "kyty_launcher.exe": "l", "settings.ini": "défaut"})
	h := sha256.Sum256(z)
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases"):
			json.NewEncoder(w).Encode([]Release{
				{Tag: "KytyPS5-2026-11-26-61db2f8", Publie: time.Now().Add(-48 * time.Hour), Assets: []Asset{{Nom: "KytyPS5-2026-11-26-61db2f8-Windows-x64.zip", URL: srv.URL + "/vieux.zip", Digest: "sha256:00"}}},
				{Tag: "KytyPS5-2026-11-28-b9a1c2d", Publie: time.Now(), Assets: []Asset{{Nom: "KytyPS5-2026-11-28-b9a1c2d-Windows-x64.zip", URL: srv.URL + "/neuf.zip", Taille: int64(len(z)), Digest: "sha256:" + hex.EncodeToString(h[:])}}},
			})
		case r.URL.Path == "/neuf.zip":
			w.Write(z)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	apiGitHub = srv.URL
	defer func() { apiGitHub = "https://api.github.com" }()
	c := composantParID("kyty")
	*c = Composant{ID: c.ID, Nom: c.Nom, Role: c.Role, Emulateur: c.Emulateur, Depot: c.Depot, motif: c.motif, preOK: c.preOK, exe: c.exe}
	if err := verifierComposant(c); err != nil {
		t.Fatal(err)
	}
	if c.Version != "git:61db2f8" || c.Derniere != "KytyPS5-2026-11-28-b9a1c2d" || c.AJour {
		t.Fatalf("état inattendu : version=%q derniere=%q ajour=%v", c.Version, c.Derniere, c.AJour)
	}
	if !aMettreAJour("kyty") {
		t.Fatal("la mise à jour aurait dû être proposée")
	}
	// bloqué pendant que l'émulateur tourne
	t.Setenv("BILLYPKG_PROCESSUS", "kyty_launcher.exe")
	muProcTest()
	if err := installerComposant(c); err == nil || !strings.Contains(err.Error(), "ouvert") {
		t.Fatalf("aurait dû refuser pendant que KytyPS5 tourne : %v", err)
	}
	t.Setenv("BILLYPKG_PROCESSUS", "")
	majEtatComposant(c, "", 0)
	if err := installerComposant(c); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(filepath.Join(home, "KytyPS5", "settings.ini"))
	if string(b) != "à garder" {
		t.Fatal("réglage écrasé")
	}
	if m := lireMarque(c); m == nil || m.Tag != "KytyPS5-2026-11-28-b9a1c2d" {
		t.Fatalf("marque absente : %+v", m)
	}
	if err := verifierComposant(c); err != nil || !c.AJour {
		t.Fatalf("devrait être à jour : %v %v", err, c.AJour)
	}
	// empreinte fausse : refus
	c.asset.Digest = "sha256:" + strings.Repeat("0", 64)
	c.AJour = false
	if err := installerComposant(c); err == nil || !strings.Contains(err.Error(), "empreinte") {
		t.Fatalf("empreinte fausse acceptée : %v", err)
	}
}

func muProcTest() {} // processusOuverts lit la variable à chaque appel sur Linux

const plantageKyty = `Initialized: Config
Initialized: Graphics
--- Guest fault context ---
thread: MainThread
rax=0000000000000000 rbx=000000090c3760b0
--- Build ---
Official build KytyPS5-2026-11-26-61db2f8
--- Error ---
Unhandled host exception: type=1 code=3221225477 pc=0x0000000906f57a8f access=1 address=0xffffffffffffffff
 in D:\a\KytyPS5\KytyPS5\src\loader\runtimeLinker.cpp:702
`

func TestDiagnosticPlantageKytyReel(t *testing.T) {
	d := diagnostiquer("kyty", plantageKyty, -1073741819, 12)
	if !d.Grave || d.Cle != "fonction-manquante" {
		t.Fatalf("diagnostic : %+v", d)
	}
	if d.Version != "KytyPS5-2026-11-26-61db2f8" {
		t.Fatalf("version : %q", d.Version)
	}
	if !strings.Contains(d.Explication, "runtimeLinker.cpp") || !strings.Contains(d.Explication, "702") {
		t.Fatalf("explication : %s", d.Explication)
	}
	if !strings.Contains(d.Extrait, "Unhandled host exception") {
		t.Fatalf("extrait : %s", d.Extrait)
	}
	if !strings.Contains(codeLisible(-1073741819), "accès mémoire interdit") {
		t.Fatal(codeLisible(-1073741819))
	}
}

func TestDiagnosticsAutres(t *testing.T) {
	cas := []struct {
		journal string
		code    int
		cle     string
	}{
		{"[Render.Vulkan] <Critical> vk_memory: VK_ERROR_OUT_OF_DEVICE_MEMORY", 1, "vram"},
		{"[Render.Vulkan] <Error> VK_ERROR_DEVICE_LOST while submitting", 1, "carte-graphique"},
		{"Unhandled host exception: type=1 code=3221225477 pc=0x1 access=1 address=0x10", -1073741819, "acces-memoire"},
		{"[Lib.Kernel] <Error> unresolved NID ZJCgt+aPHAU", 1, "fonction-manquante"},
		{"", -1073741515, "emulateur-abime"},
		{"Game exited normally", 0, "ferme"},
	}
	for _, c := range cas {
		d := diagnostiquer("shadps4", c.journal, c.code, 30)
		if d.Cle != c.cle {
			t.Errorf("%q → %s, attendu %s", c.journal, d.Cle, c.cle)
		}
	}
	if d := diagnostiquer("kyty", "Game exited normally", 0, 600); d.Grave {
		t.Fatal("une fermeture normale ne doit pas être un plantage")
	}
}

func TestArgsKytyEtProfilShad(t *testing.T) {
	p := profilDefaut()
	p.PleinEcran, p.AMDCPU, p.Resolution = true, true, "2560x1440"
	a := strings.Join(argsKyty(`C:\Jeux\Mon jeu\app0`, p), " ")
	for _, attendu := range []string{"--game C:\\Jeux\\Mon jeu\\app0", "--screen-width 2560", "--screen-height 1440", "--fullscreen", "--shader-cache", "--amd-cpu", "--console-language 2", "--no-splash", "--present-mode Mailbox"} {
		if !strings.Contains(a, attendu) {
			t.Errorf("manque %q dans %s", attendu, a)
		}
	}
	if strings.Contains(a, "--gpu") || strings.Contains(a, "--trinity") {
		t.Errorf("options en trop : %s", a)
	}

	home := t.TempDir()
	t.Setenv("APPDATA", home)
	t.Setenv("BILLYPKG_DIR", filepath.Join(home, "billypkg"))
	config.ShadFichiers = nil
	dir := filepath.Join(home, "shadPS4", "custom_configs")
	os.MkdirAll(dir, 0o755)
	f := filepath.Join(dir, "CUSA00419.json")
	os.WriteFile(f, []byte(`{"General":{"neo_mode":true},"Input":{"special_pad_class":2}}`), 0o644)
	p.ModePro = false
	if err := appliquerProfilShad("cusa00419", p); err != nil {
		t.Fatal(err)
	}
	var cfg map[string]map[string]any
	b, _ := os.ReadFile(f)
	json.Unmarshal(b, &cfg)
	if cfg["GPU"]["window_width"].(float64) != 2560 || cfg["Vulkan"]["pipeline_cache_enabled"] != true || cfg["General"]["neo_mode"] != false {
		t.Fatalf("surcharges : %s", b)
	}
	if cfg["Input"]["special_pad_class"].(float64) != 2 {
		t.Fatal("réglage de l'utilisateur perdu")
	}
	retirerProfilShad("CUSA00419")
	b, _ = os.ReadFile(f)
	if string(b) != `{"General":{"neo_mode":true},"Input":{"special_pad_class":2}}` {
		t.Fatalf("original non restauré : %s", b)
	}
	// fichier créé par nous → supprimé à la réinitialisation
	if err := appliquerProfilShad("CUSA11111", p); err != nil {
		t.Fatal(err)
	}
	retirerProfilShad("CUSA11111")
	if existe(filepath.Join(dir, "CUSA11111.json")) {
		t.Fatal("notre fichier aurait dû être supprimé")
	}
}

func TestMajLogique(t *testing.T) {
	if !plusRecente("1.10", "1.9") || plusRecente("1.1", "1.1") || !plusRecente("1.1", "1.0") {
		t.Fatal("comparaison de versions")
	}
	n := time.Now()
	if !fautVerifier(n, time.Time{}) || fautVerifier(n, n.Add(-10*time.Second)) || !fautVerifier(n, n.Add(-31*time.Second)) || !fautVerifier(n, n.Add(time.Hour)) {
		t.Fatal("rythme des vérifications")
	}
	muPartie.Lock()
	partie = &Partie{Etat: "en_cours"}
	muPartie.Unlock()
	if r := raisonAttenteMaj(); r != "partie en cours" {
		t.Fatalf("raison : %q", r)
	}
	if r := raisonBlocageEmu("kyty"); r == "" {
		t.Fatal("pas de mise à jour d'émulateur pendant une partie")
	}
	muPartie.Lock()
	partie = nil
	muPartie.Unlock()
	if r := raisonAttenteMaj(); r != "" {
		t.Fatalf("raison inattendue : %q", r)
	}
	// faux serveur de mise à jour : version plus récente détectée, même version ignorée
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"version":"9.9","fichier":"BillyPKG-9.9.exe","sha256":"aa","taille":1}`)
	}))
	defer srv.Close()
	t.Setenv("BILLYPKG_MAJ", srv.URL+"/")
	if m := verifierMaj(); m == nil || m.Version != "9.9" {
		t.Fatalf("maj non vue : %+v", m)
	}
}

func TestBibliotheque(t *testing.T) {
	home := t.TempDir()
	t.Setenv("BILLYPKG_DIR", filepath.Join(home, "billypkg"))
	jeux := filepath.Join(home, "Jeux")
	ps4 := filepath.Join(jeux, "Mon jeu PS4", "CUSA00001")
	ps5 := filepath.Join(jeux, "Mon jeu PS5 (extrait)", "app0")
	for _, d := range []string{ps4, ps5} {
		os.MkdirAll(filepath.Join(d, "sce_sys"), 0o755)
		os.WriteFile(filepath.Join(d, "eboot.bin"), []byte("elf"), 0o644)
	}
	os.WriteFile(filepath.Join(ps4, "sce_sys", "param.sfo"), construireSFO(map[string]string{"TITLE": "Jeu Quatre", "TITLE_ID": "CUSA00001", "APP_VER": "01.00", "CATEGORY": "gd"}), 0o644)
	os.WriteFile(filepath.Join(ps5, "sce_sys", "param.json"), []byte(`{"titleId":"PPSA00002","contentVersion":"01.000.000","localizedParameters":{"defaultLanguage":"fr-FR","fr-FR":{"titleName":"Jeu Cinq"}}}`), 0o644)
	os.WriteFile(filepath.Join(ps5, "sce_sys", "icon0.png"), png, 0o644)
	config = Config{}
	if n, err := ajouterDossierBiblio(jeux); err != nil || n != 2 {
		t.Fatalf("trouvés : %d %v", n, err)
	}
	l := bibliotheque()
	if len(l) != 2 {
		t.Fatalf("bibliothèque : %+v", l)
	}
	types := map[string]JeuBiblio{}
	for _, j := range l {
		types[j.Type] = j
	}
	if types[TypePS4].Titre != "Jeu Quatre" || types[TypePS4].Emulateur != "shadps4" || types[TypePS5].TitleID != "PPSA00002" || types[TypePS5].Emulateur != "kyty" || !types[TypePS5].Icone {
		t.Fatalf("contenu : %+v", types)
	}
	masquerJeu(ps4)
	if len(bibliotheque()) != 1 {
		t.Fatal("jeu masqué toujours visible")
	}
}
