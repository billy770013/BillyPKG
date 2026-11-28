package main

import (
	"crypto/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// fauxISO : vraie image ISO9660 (genisoimage) avec l'arborescence d'un disque PS3.
// chiffre = contenu de PARAM.SFO et EBOOT.BIN remplacé par du bruit, comme un disque Redump non déchiffré.
func fauxISO(t *testing.T, dest string, ps3, chiffre bool) {
	t.Helper()
	if _, err := exec.LookPath("genisoimage"); err != nil {
		t.Skip("genisoimage absent")
	}
	src := t.TempDir()
	bruit := func(n int) []byte { b := make([]byte, n); rand.Read(b); return b }
	if ps3 {
		os.MkdirAll(filepath.Join(src, "PS3_GAME", "USRDIR"), 0o755)
		sfb := append([]byte(".SFB\x00\x00\x01\x00"), make([]byte, 0x200)...)
		copy(sfb[0x10:], "HYBRID_FLAG")
		copy(sfb[0x30:], "TITLE_ID")
		copy(sfb[0x220-0x200+0x100:], "BLES-01234")
		os.WriteFile(filepath.Join(src, "PS3_DISC.SFB"), sfb, 0o644)
		sfo := construireSFO(map[string]string{"TITLE": "Jeu Disque ISO", "TITLE_ID": "BLES01234", "APP_VER": "01.02", "CATEGORY": "DG"})
		eboot := append([]byte("SCE\x00"), make([]byte, 4000)...)
		if chiffre {
			sfo, eboot = bruit(len(sfo)), bruit(len(eboot))
		}
		os.WriteFile(filepath.Join(src, "PS3_GAME", "PARAM.SFO"), sfo, 0o644)
		os.WriteFile(filepath.Join(src, "PS3_GAME", "USRDIR", "EBOOT.BIN"), eboot, 0o644)
		os.WriteFile(filepath.Join(src, "PS3_GAME", "ICON0.PNG"), png, 0o644)
	} else {
		os.WriteFile(filepath.Join(src, "README.TXT"), []byte("pas un jeu"), 0o644)
	}
	if out, err := exec.Command("genisoimage", "-quiet", "-iso-level", "3", "-o", dest, src).CombinedOutput(); err != nil {
		t.Fatalf("genisoimage : %v %s", err, out)
	}
}

func TestISOPS3(t *testing.T) {
	home := t.TempDir()
	t.Setenv("USERPROFILE", home)
	t.Setenv("BILLYPKG_DIR", filepath.Join(home, "billypkg"))
	jeux := filepath.Join(home, "Jeux PS3")
	os.MkdirAll(jeux, 0o755)

	// 1. image déchiffrée : jouable telle quelle
	ok := filepath.Join(jeux, "Mon jeu.iso")
	fauxISO(t, ok, true, false)
	i := analyserFichier(ok)
	if i.Type != TypePS3 || !i.ISO || i.Chiffre || i.EbootDir != ok || i.Titre != "Jeu Disque ISO" || i.TitleID != "BLES01234" || i.Version != "01.02" || !i.Icone || i.Probleme != "" || i.Emulateur != "rpcs3" {
		t.Fatalf("ISO déchiffré : %+v", i)
	}
	if trouverJeu(ok) != ok || !estJeu(ok) {
		t.Fatal("l'ISO devrait être un jeu")
	}

	// 2. image chiffrée sans clé : message clair, pas jouable
	ko := filepath.Join(jeux, "Chiffre.iso")
	fauxISO(t, ko, true, true)
	i = analyserFichier(ko)
	if !i.Chiffre || i.EbootDir != "" || !strings.Contains(i.Probleme, "chiffrée") || !strings.Contains(i.Probleme, "BillyPKG ne déchiffre pas") || i.TitleID != "BLES01234" {
		t.Fatalf("ISO chiffré : %+v", i)
	}
	if estJeu(ko) || !strings.Contains(raisonPasJeu(ko), "chiffrée") {
		t.Fatal("un ISO chiffré sans clé ne doit pas être jouable")
	}

	// 3. chiffrée mais avec la clé de l'utilisateur à côté : RPCS3 la lit lui-même
	cle := filepath.Join(home, "AvecCle.iso")
	fauxISO(t, cle, true, true)
	os.WriteFile(filepath.Join(home, "AvecCle.dkey"), []byte("0123456789abcdef0123456789abcdef"), 0o644)
	if i = analyserFichier(cle); i.EbootDir != cle || !i.Chiffre || i.Probleme != "" {
		t.Fatalf("ISO + .dkey : %+v", i)
	}

	// 4. 3k3y chiffré (filigrane à 0xF70)
	k3 := filepath.Join(home, "k3.iso")
	fauxISO(t, k3, true, true)
	f, _ := os.OpenFile(k3, os.O_WRONLY, 0)
	f.WriteAt([]byte("Encrypted 3K BLD"), 0xF70)
	f.Close()
	if i = analyserFichier(k3); i.EbootDir != k3 || i.Probleme != "" {
		t.Fatalf("3k3y : %+v", i)
	}

	// 5. ISO qui n'est pas un disque PS3, et faux .iso
	autre := filepath.Join(home, "autre.iso")
	fauxISO(t, autre, false, false)
	if i = analyserFichier(autre); !strings.Contains(i.Probleme, "pas un jeu PS3") {
		t.Fatalf("ISO non PS3 : %+v", i)
	}
	faux := filepath.Join(home, "faux.iso")
	os.WriteFile(faux, make([]byte, 100000), 0o644)
	if i = analyserFichier(faux); !strings.Contains(i.Probleme, "ISO9660") {
		t.Fatalf("faux ISO : %+v", i)
	}

	// 6. recherche et bibliothèque : seul l'ISO jouable est ajouté
	config = Config{}
	if l := chercherJeux(jeux); len(l) != 1 || l[0] != ok {
		t.Fatalf("recherche : %v", l)
	}
	if r, err := ajouterJeuExtrait(ok); err != nil || r.Type != TypePS3 || r.Titre != "Jeu Disque ISO" {
		t.Fatalf("ajout : %+v %v", r, err)
	}
	if _, err := ajouterJeuExtrait(ko); err == nil {
		t.Fatal("ISO chiffré ajouté")
	}
	b := bibliotheque()
	if len(b) != 1 || b[0].Chemin != ok || b[0].Emulateur != "rpcs3" || !b[0].Icone {
		t.Fatalf("bibliothèque : %+v", b)
	}
	if len(config.Historique) != 1 || config.Historique[0].Message != "Ajouté (déjà extrait)" {
		t.Fatalf("historique : %+v", config.Historique)
	}
	// 7. lancement : RPCS3 reçoit l'image elle-même
	p := profilDefaut()
	if a := strings.Join(argsRPCS3(&JeuPS3{Eboot: ok}, p), "|"); a != "--no-gui|"+ok {
		t.Fatalf("arguments : %s", a)
	}
}

func TestVersion121PlusRecente(t *testing.T) {
	if !plusRecente("1.2.1", "1.2") || plusRecente("1.2", "1.2.1") || !plusRecente("1.3", "1.2.1") {
		t.Fatal("comparaison 1.2.1")
	}
}
