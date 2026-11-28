package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDirectLignesEtNiveaux(t *testing.T) {
	d := nouveauDirect(nil)
	d.Write([]byte("[Info] démarrage\r\n[Error] plantage du GPU\nWarning: stub"))
	d.Write([]byte("bed\n\x1b[31mpartiel"))
	l, suiv, _ := d.depuis(1, 100)
	if len(l) != 3 || suiv != 4 {
		t.Fatalf("lignes=%d suiv=%d : %+v", len(l), suiv, l)
	}
	if l[0].Niveau != "" || l[1].Niveau != "ko" || l[2].Niveau != "warn" || l[2].Texte != "Warning: stubbed" {
		t.Fatalf("niveaux : %+v", l)
	}
	d.finir()
	l, suiv, _ = d.depuis(4, 100)
	if len(l) != 1 || l[0].Texte != "[31mpartiel" || suiv != 5 {
		t.Fatalf("fin : %+v %d", l, suiv)
	}
	if l, _, _ := d.depuis(99, 100); len(l) != 0 {
		t.Fatal("rien après la fin")
	}
}

func TestJournauxGardesEtSecurite(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BILLYPKG_DIR", dir)
	os.MkdirAll(dossierJournaux(), 0o755)
	base := time.Date(2026, 11, 28, 10, 0, 0, 0, time.Local)
	for i := 0; i < 8; i++ {
		os.WriteFile(cheminJournal("cusa12345", "id"+string(rune('a'+i)), base.Add(time.Duration(i)*time.Minute)), []byte("x\n"), 0o644)
	}
	os.WriteFile(cheminJournal("PPSA01234", "zz", base), []byte("y\n"), 0o644)
	nettoyerJournaux("CUSA12345")
	j := journauxDe("CUSA12345")
	if len(j) != 5 || !strings.Contains(j[0].Fichier, "10-07-00") {
		t.Fatalf("garder 5 : %+v", j)
	}
	if len(journauxDe("PPSA01234")) != 1 {
		t.Fatal("l'autre jeu ne doit pas être touché")
	}
	for _, mauvais := range []string{"../config.json", `..\x.log`, "/etc/passwd", "a/b.log", ""} {
		if _, ok := lireJournalGarde(mauvais); ok {
			t.Fatalf("accepté : %q", mauvais)
		}
	}
	if s, ok := lireJournalGarde(j[0].Fichier); !ok || s != "x\n" {
		t.Fatal("lecture d'un journal gardé")
	}
}

// Partie complète avec un faux émulateur qui écrit sur les deux sorties puis plante.
func TestPartieJournalDirectEtDiagnostic(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("BILLYPKG_DIR", dir)
	os.MkdirAll(dossierJournaux(), 0o755)
	p := &Partie{ID: "test1", Emulateur: "kyty", Titre: "Jeu", TitleID: "PPSA99999", Debut: time.Now().Unix(), Etat: "en_cours"}
	p.Journal = cheminJournal(p.TitleID, p.ID, time.Now())
	f, _ := os.Create(p.Journal)
	d := nouveauDirect(f)
	c := exec.Command("sh", "-c", `echo "Official build KytyPS5-0.4.2"; sleep 0.3; echo "VK_ERROR_OUT_OF_DEVICE_MEMORY" 1>&2; exit 3`)
	c.Stdout, c.Stderr = d, d
	if err := c.Start(); err != nil {
		t.Skip(err)
	}
	p.cmd, p.direct = c, d
	muPartie.Lock()
	partie = p
	muPartie.Unlock()
	time.Sleep(150 * time.Millisecond)
	if l, _, _ := d.depuis(1, 10); len(l) != 1 {
		t.Fatalf("en direct, la 1re ligne doit déjà être là : %+v", l)
	}
	stop := make(chan struct{})
	attendrePartie(p, f, d, stop)
	if p.Etat != "plante" || p.Code != 3 || p.Diagnostic == nil {
		t.Fatalf("état %s code %d diag %+v", p.Etat, p.Code, p.Diagnostic)
	}
	b, _ := os.ReadFile(p.Journal)
	if !strings.Contains(string(b), "OUT_OF_DEVICE_MEMORY") || !strings.Contains(string(b), "== fin : plante") {
		t.Fatalf("fichier : %s", b)
	}
	if filepath.Dir(p.Journal) != dossierJournaux() {
		t.Fatal("dossier des journaux")
	}
	muPartie.Lock()
	partie = nil
	muPartie.Unlock()
	muConfig.Lock()
	config.Parties = nil
	muConfig.Unlock()
}

// FPS affichés par défaut : vrais noms d'options vérifiés dans shadPS4 v0.21.0 (emulator_settings.h,
// main.cpp) et dans « kyty_emulator --help » (--perf-overlay).
func TestFPSParDefaut(t *testing.T) {
	p := profilDefaut()
	if !p.AfficherFPS {
		t.Fatal("FPS non activés par défaut")
	}
	if v, _ := surchargesShad(p)["General"]["show_fps_counter"].(bool); !v {
		t.Fatal("shadPS4 : General.show_fps_counter absent")
	}
	if !strings.Contains(strings.Join(argsKyty("/jeu/app0", p), " "), "--perf-overlay") {
		t.Fatal("KytyPS5 : --perf-overlay absent")
	}
}
