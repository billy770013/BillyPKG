package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func fauxJeu(t *testing.T, dir, typ, id, titre string) {
	t.Helper()
	os.MkdirAll(filepath.Join(dir, "sce_sys"), 0o755)
	os.WriteFile(filepath.Join(dir, "eboot.bin"), []byte("\x7fELF"), 0o644)
	if typ == "PS4" {
		os.WriteFile(filepath.Join(dir, "sce_sys", "param.sfo"), construireSFO(map[string]string{"TITLE": titre, "TITLE_ID": id, "APP_VER": "01.00", "CATEGORY": "gd"}), 0o644)
	} else {
		os.WriteFile(filepath.Join(dir, "sce_sys", "param.json"), []byte(`{"titleId":"`+id+`","contentVersion":"01.000.000","localizedParameters":{"defaultLanguage":"fr-FR","fr-FR":{"titleName":"`+titre+`"}}}`), 0o644)
	}
}

func TestReconnaissanceDossiers(t *testing.T) {
	base := t.TempDir()
	// PS4 à la racine
	ps4 := filepath.Join(base, "racine4")
	fauxJeu(t, ps4, "PS4", "CUSA00001", "Racine PS4")
	// PS4 dans un sous-dossier CUSA : « …(extrait)\CUSA00003 »
	rl := filepath.Join(base, "PKG", "Jeu.Exemple.PS4-CUSA00003")
	os.MkdirAll(rl, 0o755)
	os.WriteFile(filepath.Join(rl, "Jeu.Exemple.pkg"), []byte("x"), 0o644)
	rlJeu := filepath.Join(rl, "Jeu.Exemple.PS4-CUSA00003 (extrait)", "CUSA00003")
	fauxJeu(t, rlJeu, "PS4", "CUSA00003", "Jeu exemple")
	// PS5 à la racine et dans app0
	ps5 := filepath.Join(base, "racine5")
	fauxJeu(t, ps5, "PS5", "PPSA00001", "Racine PS5")
	app0 := filepath.Join(base, "Jeu PS5 (extrait)", "app0")
	fauxJeu(t, app0, "PS5", "PPSA00002", "App0 PS5")
	// pas des jeux
	vide := filepath.Join(base, "vide")
	os.MkdirAll(vide, 0o755)
	seul := filepath.Join(base, "eboot_seul")
	os.MkdirAll(seul, 0o755)
	os.WriteFile(filepath.Join(seul, "eboot.bin"), []byte("x"), 0o644)

	cas := []struct{ dossier, attendu string }{
		{ps4, ps4},
		{rlJeu, rlJeu},
		{filepath.Dir(rlJeu), rlJeu}, // le dossier « (extrait) »
		{rl, rlJeu},                  // deux niveaux au-dessus
		{ps5, ps5},
		{filepath.Dir(app0), app0},
		{vide, ""},
		{seul, ""},
		{base, ""}, // plusieurs jeux : une collection, pas un jeu
	}
	for _, c := range cas {
		if g := trouverJeu(c.dossier); g != c.attendu {
			t.Errorf("trouverJeu(%s) = %q, attendu %q", c.dossier, g, c.attendu)
		}
	}
	i := analyserDossier(rl)
	if i.Type != TypePS4 || i.TitleID != "CUSA00003" || i.Titre != "Jeu exemple" || i.Emulateur != "shadps4" {
		t.Errorf("Jeu exemple : %+v", i)
	}
	i = analyserDossier(filepath.Dir(app0))
	if i.Type != TypePS5 || i.TitleID != "PPSA00002" || i.Emulateur != "kyty" {
		t.Errorf("PS5 app0 : %+v", i)
	}
	if r := raisonPasJeu(seul); !strings.Contains(r, "param.sfo") || !strings.Contains(r, "pas un jeu complet") {
		t.Errorf("message eboot seul : %s", r)
	}
	if r := raisonPasJeu(vide); !strings.Contains(r, "n'est pas un jeu reconnu") {
		t.Errorf("message vide : %s", r)
	}
	if p := analyserDossier(vide).Probleme; p == "" {
		t.Error("un dossier vide doit avoir un message")
	}
}

func TestAjoutJeuxExtraitsHistoriqueEtDoublons(t *testing.T) {
	base := t.TempDir()
	t.Setenv("BILLYPKG_DIR", filepath.Join(base, "billypkg"))
	config = Config{}
	jeu := filepath.Join(base, "Jeux", "Exemple (extrait)", "CUSA00003")
	fauxJeu(t, jeu, "PS4", "CUSA00003", "Jeu exemple")
	fauxJeu(t, filepath.Join(base, "Jeux", "Autre", "app0"), "PS5", "PPSA00002", "Autre")
	fauxJeu(t, filepath.Join(base, "Jeux", "a", "b", "Profond"), "PS4", "CUSA00003", "Profond")

	r, err := ajouterJeuExtrait(filepath.Dir(jeu))
	if err != nil || !r.Nouveau || r.Chemin != jeu || r.Titre != "Jeu exemple" {
		t.Fatalf("ajout : %+v %v", r, err)
	}
	if len(config.Historique) != 1 || config.Historique[0].Etat != "ajoute" || config.Historique[0].Message != "Ajouté (déjà extrait)" {
		t.Fatalf("historique : %+v", config.Historique)
	}
	if r, _ := ajouterJeuExtrait(jeu); r.Nouveau || len(config.Historique) != 1 {
		t.Fatal("le même jeu ajouté deux fois")
	}
	if _, err := ajouterJeuExtrait(filepath.Join(base, "Jeux")); err != errPasJeu {
		t.Fatal("une collection n'est pas un jeu")
	}
	trouves, _ := rechercherEtAjouter(filepath.Join(base, "Jeux"))
	if len(trouves) != 3 {
		t.Fatalf("recherche : %+v", trouves)
	}
	nouveaux := 0
	for _, x := range trouves {
		if x.Nouveau {
			nouveaux++
		}
	}
	if nouveaux != 2 || len(config.Historique) != 3 {
		t.Fatalf("nouveaux=%d historique=%d", nouveaux, len(config.Historique))
	}
	if n := len(bibliotheque()); n != 3 {
		t.Fatalf("bibliothèque : %d", n)
	}
	// historique 1.0 : un jeu extrait (« fini ») est repris dans la bibliothèque, même si on efface l'historique
	ancien := filepath.Join(base, "PKG", "X (extrait)", "CUSA09999")
	fauxJeu(t, ancien, "PS4", "CUSA09999", "Ancien")
	config.Historique = append(config.Historique, Historique{ID: "v10", Etat: "fini", Type: "PS4", TitleID: "CUSA09999", DossierJeu: ancien, Sortie: filepath.Dir(ancien)})
	if n := reprendreHistorique(); n != 1 {
		t.Fatalf("repris : %d", n)
	}
	config.Historique = nil
	if n := len(bibliotheque()); n != 4 {
		t.Fatalf("après effacement de l'historique : %d", n)
	}
	if reprendreHistorique() != 0 {
		t.Fatal("reprise en double")
	}
	config = Config{}
}

func TestRetrouverDossierGlisse(t *testing.T) {
	base := t.TempDir()
	t.Setenv("BILLYPKG_DIR", filepath.Join(base, "billypkg"))
	config = Config{DernierSortie: filepath.Join(base, "PKG", "x")}
	jeu := filepath.Join(base, "PKG", "Mon Jeu (extrait)", "CUSA00003")
	fauxJeu(t, jeu, "PS4", "CUSA00003", "Mon Jeu")
	os.MkdirAll(filepath.Join(base, "PKG", "Mon Jeu (extrait) vide"), 0o755)
	if p := retrouverDossier("Mon Jeu (extrait)"); p != filepath.Dir(jeu) {
		t.Fatalf("retrouvé : %q", p)
	}
	if p := retrouverDossier("Mon Jeu (extrait) vide"); p != "" {
		t.Fatalf("un dossier sans jeu ne doit pas être retenu : %q", p)
	}
	config = Config{}
}
