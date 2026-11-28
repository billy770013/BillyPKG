package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// relsShadReelles : la liste telle que la renvoie l'API GitHub de shadps4-emu/shadPS4 (relevée le 28/11/2026),
// avec en plus les pièges : pré-version sans empreinte, archive Linux/macOS, pré-version d'un autre nom.
func relsShadReelles(srv string) []Release {
	j := func(n int) time.Time { return time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC).AddDate(0, 0, -n) }
	d := func(c string) string { return "sha256:" + strings.Repeat(c, 64) }
	return []Release{
		{Tag: "Pre-release-shadPS4-2026-11-28-62434bde858c385dcae1d00661f02395509b4039", Pre: true, Publie: j(0), Assets: []Asset{
			{Nom: "shadps4-linux-sdl-2026-11-28-62434bd.zip", Digest: d("1")},
			{Nom: "shadps4-macos-sdl-2026-11-28-62434bd.zip", Digest: d("2")},
			{Nom: "shadps4-win64-sdl-2026-11-28-62434bd.zip", URL: srv + "/nightly.zip", Digest: d("3")}}},
		{Tag: "Pre-release-shadPS4-2026-11-29-aaaaaaa", Pre: true, Publie: j(-1), Assets: []Asset{ // plus récente mais sans empreinte : ignorée
			{Nom: "shadps4-win64-sdl-2026-11-29-aaaaaaa.zip"}}},
		{Tag: "test-build-qt", Pre: true, Publie: j(-2), Assets: []Asset{{Nom: "shadps4-win64-sdl-2026-11-30-bbbbbbb.zip", Digest: d("4")}}},
		{Tag: "v.0.21.0", Publie: j(29), Assets: []Asset{
			{Nom: "shadps4-linux-sdl-0.21.0.zip", Digest: d("5")},
			{Nom: "shadps4-win64-sdl-0.21.0.zip", URL: srv + "/stable.zip", Digest: d("6")}}},
		{Tag: "v.0.20.0", Publie: j(45), Assets: []Asset{{Nom: "shadps4-win64-sdl-2026-0.20.0.zip", Digest: d("7")}}},
		{Tag: "v.0.22.0-brouillon", Draft: true, Publie: j(-3), Assets: []Asset{{Nom: "shadps4-win64-sdl-0.22.0.zip", Digest: d("8")}}},
	}
}

func TestChoisirReleaseShad(t *testing.T) {
	rels := relsShadReelles("http://x")
	r, a := choisirReleaseShad(rels, CanalStable)
	if r == nil || r.Tag != "v.0.21.0" || a.Nom != "shadps4-win64-sdl-0.21.0.zip" {
		t.Fatalf("stable : %+v %+v", r, a)
	}
	r, a = choisirReleaseShad(rels, CanalNightly)
	if r == nil || !strings.HasPrefix(r.Tag, "Pre-release-shadPS4-2026-11-28-") || a.Nom != "shadps4-win64-sdl-2026-11-28-62434bd.zip" {
		t.Fatalf("nightly : %+v %+v", r, a)
	}
	// l'ancien nom d'archive « 2026-0.20.0 » reste reconnu comme stable
	if r, _ := choisirReleaseShad(rels[4:5], CanalStable); r == nil || r.Tag != "v.0.20.0" {
		t.Fatal("v.0.20.0 non reconnue")
	}
	if r, _ := choisirReleaseShad(rels[3:], CanalNightly); r != nil {
		t.Fatalf("aucune nightly dans les versions stables : %+v", r)
	}
}

func TestCanalShadEtVersions(t *testing.T) {
	t.Setenv("BILLYPKG_DIR", t.TempDir())
	muConfig.Lock()
	sauve := config
	config.ShadCanal, config.ShadTest = "", false
	muConfig.Unlock()
	defer func() { muConfig.Lock(); config = sauve; muConfig.Unlock() }()
	if canalShad() != CanalStable {
		t.Fatal("défaut = stable")
	}
	muConfig.Lock()
	config.ShadTest = true // réglage « versions de test » de la 1.1
	muConfig.Unlock()
	if canalShad() != CanalNightly {
		t.Fatal("l'ancienne option doit donner nightly")
	}
	muConfig.Lock()
	config.ShadCanal = CanalPerso
	muConfig.Unlock()
	if canalShad() != CanalPerso {
		t.Fatal("choix explicite")
	}
	tag := "Pre-release-shadPS4-2026-11-28-62434bde858c385dcae1d00661f02395509b4039"
	if versionShadLisible(tag) != "Nightly 2026-11-28 (62434bd)" || versionShadLisible("v.0.21.0") != "v.0.21.0" || versionShadLisible("perso:0.21.0-billy1") != "Personnalisée 0.21.0-billy1" {
		t.Fatal("versions lisibles")
	}
	if canalDeTag(tag) != CanalNightly || canalDeTag("v.0.21.0") != CanalStable || canalDeTag("perso:1") != CanalPerso || canalDeTag("?") != "" {
		t.Fatal("canal d'après le tag")
	}
}

func TestPersoShad(t *testing.T) {
	z := faireZip(t, map[string]string{"shadPS4.exe": "perso", "SDL3.dll": "d"})
	h := sha256.Sum256(z)
	fiche := map[string]any{"version": "0.21.0-billy1", "fichier": "shadps4-billy-0.21.0-billy1.zip", "sha256": strings.ToUpper(hex.EncodeToString(h[:])),
		"taille": len(z), "depot": "billy770013/shadPS4", "tag": "v0.21.0-billy1", "date": "2026-11-28"}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/shadps4/shadps4-perso.json":
			json.NewEncoder(w).Encode(fiche)
		case "/shadps4/shadps4-billy-0.21.0-billy1.zip":
			w.Write(z)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	urlPersoShad = srv.URL + "/shadps4/"
	defer func() { urlPersoShad = dossierMaj + "shadps4/" }()
	rel, a, p, err := lirePersoShad()
	if err != nil || rel.Tag != "perso:0.21.0-billy1" || a.URL != srv.URL+"/shadps4/shadps4-billy-0.21.0-billy1.zip" || a.Digest != "sha256:"+hex.EncodeToString(h[:]) || p.Depot != "billy770013/shadPS4" {
		t.Fatalf("fiche perso : %v %+v %+v", err, rel, a)
	}
	for nom, mauvaise := range map[string]map[string]any{
		"sans empreinte": {"version": "1", "fichier": "a.zip"},
		"chemin":         {"version": "1", "fichier": "../a.zip", "sha256": strings.Repeat("a", 64)},
		"sans version":   {"fichier": "a.zip", "sha256": strings.Repeat("a", 64)},
	} {
		fiche = mauvaise
		if _, _, _, err := lirePersoShad(); err == nil {
			t.Fatalf("fiche %s acceptée", nom)
		}
	}
	urlPersoShad = srv.URL + "/rien/"
	if _, _, _, err := lirePersoShad(); err == nil || !strings.Contains(err.Error(), "aucune version personnalisée") {
		t.Fatalf("404 : %v", err)
	}
}

// Faux GitHub + faux serveur : on passe de stable à nightly puis à perso, installation vérifiée à chaque fois,
// réglages de shadPS4 jamais touchés.
func TestCanauxShadInstallation(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	t.Setenv("APPDATA", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("BILLYPKG_DIR", filepath.Join(home, "billypkg"))
	muConfig.Lock()
	sauve := config
	config.ShadCanal, config.ShadTest = CanalStable, false
	muConfig.Unlock()
	defer func() { muConfig.Lock(); config = sauve; muConfig.Unlock() }()
	shad := filepath.Join(home, "shadPS4")
	os.MkdirAll(filepath.Join(shad, "user"), 0o755)
	os.WriteFile(filepath.Join(shad, "shadPS4.exe"), []byte("ancien"), 0o644)
	os.WriteFile(filepath.Join(shad, "user", "config.toml"), []byte("à garder"), 0o644)

	zips := map[string][]byte{
		"stable.zip":  faireZip(t, map[string]string{"shadPS4.exe": "stable"}),
		"nightly.zip": faireZip(t, map[string]string{"shadPS4.exe": "nightly"}),
		"perso.zip":   faireZip(t, map[string]string{"shadPS4.exe": "perso", "user/config.toml": "écrasé ?"}),
	}
	dig := func(n string) string { h := sha256.Sum256(zips[n]); return hex.EncodeToString(h[:]) }
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/releases"):
			rels := relsShadReelles(srv.URL)
			rels[0].Assets[2].Digest, rels[3].Assets[1].Digest = "sha256:"+dig("nightly.zip"), "sha256:"+dig("stable.zip")
			json.NewEncoder(w).Encode(rels)
		case r.URL.Path == "/perso/shadps4-perso.json":
			json.NewEncoder(w).Encode(PersoShad{Version: "0.21.0-billy1", Fichier: "perso.zip", Sha256: dig("perso.zip")})
		case r.URL.Path == "/perso/perso.zip":
			w.Write(zips["perso.zip"])
		default:
			if b, ok := zips[strings.TrimPrefix(r.URL.Path, "/")]; ok {
				w.Write(b)
				return
			}
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	apiGitHub, urlPersoShad = srv.URL, srv.URL+"/perso/"
	defer func() { apiGitHub, urlPersoShad = "https://api.github.com", dossierMaj+"shadps4/" }()
	c := composantParID("shadps4")
	*c = Composant{ID: c.ID, Nom: c.Nom, Role: c.Role, Emulateur: c.Emulateur, Depot: c.Depot, motif: c.motif, preOK: c.preOK, exe: c.exe}

	for _, cas := range []struct{ canal, contenu, tag string }{
		{CanalStable, "stable", "v.0.21.0"},
		{CanalNightly, "nightly", "Pre-release-shadPS4-2026-11-28-62434bde858c385dcae1d00661f02395509b4039"},
		{CanalPerso, "perso", "perso:0.21.0-billy1"},
	} {
		muConfig.Lock()
		config.ShadCanal = cas.canal
		muConfig.Unlock()
		if err := verifierComposant(c); err != nil {
			t.Fatalf("%s : %v", cas.canal, err)
		}
		if c.Derniere != cas.tag || c.AJour || c.Canal != cas.canal {
			t.Fatalf("%s : derniere=%q ajour=%v canal=%q", cas.canal, c.Derniere, c.AJour, c.Canal)
		}
		majEtatComposant(c, "", 0)
		if err := installerComposant(c); err != nil {
			t.Fatalf("%s : installation %v", cas.canal, err)
		}
		if b, _ := os.ReadFile(filepath.Join(shad, "shadPS4.exe")); string(b) != cas.contenu {
			t.Fatalf("%s : exe installé = %q", cas.canal, b)
		}
		if b, _ := os.ReadFile(filepath.Join(shad, "user", "config.toml")); string(b) != "à garder" {
			t.Fatalf("%s : réglages écrasés (%q)", cas.canal, b)
		}
		if err := verifierComposant(c); err != nil || !c.AJour {
			t.Fatalf("%s : devrait être à jour (%v)", cas.canal, err)
		}
		e := emulateurParID("shadps4")
		if e.Canal != cas.canal || e.CanalInstalle != cas.canal || e.Version != versionShadLisible(cas.tag) {
			t.Fatalf("%s : fiche émulateur %+v", cas.canal, e)
		}
	}
}
