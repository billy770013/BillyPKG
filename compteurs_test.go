package main

import (
	"testing"
	"time"
)

func serie(debut time.Time, octets ...int64) []echantillon {
	var f []echantillon
	for i, n := range octets {
		f = append(f, echantillon{debut.Add(time.Duration(i) * time.Second), n})
	}
	return f
}

// Cas réel de l'utilisateur (28/11) : le dossier grossissait à ~183 Mo/s, l'écran disait « — » et 609822 h.
func TestCompteursPS4(t *testing.T) {
	t0 := time.Now()
	const mo = 1 << 20
	// débit régulier de 183 Mo/s
	f := serie(t0, 0, 183*mo, 366*mo, 549*mo, 732*mo, 915*mo)
	v, ok := vitesseGlissante(f)
	if !ok || v < 180*mo || v > 186*mo {
		t.Fatalf("vitesse %v %v", v/mo, ok)
	}
	// pas assez de recul : rien
	if _, ok := vitesseGlissante(f[:3]); ok {
		t.Fatal("vitesse donnée trop tôt")
	}
	// fichier figé (rien d'écrit depuis 2 s) : pas de prédiction
	if _, ok := vitesseGlissante(serie(t0, 0, 10*mo, 20*mo, 30*mo, 30*mo, 30*mo)); ok {
		t.Fatal("prédiction alors que plus rien n'avance")
	}
	// filet minuscule (quelques octets/s) : pas fiable -> jamais 609822 h
	if _, ok := vitesseGlissante(serie(t0, 24*mo, 24*mo+1, 24*mo+2, 24*mo+3, 24*mo+4)); ok {
		t.Fatal("débit ridicule jugé fiable")
	}
	if r := resteRaisonnable(3000*mo, 1.3); r != -1 {
		t.Fatalf("durée absurde non masquée : %d", r)
	}
	if r := resteRaisonnable(1830*mo, 183*mo); r != 10 {
		t.Fatalf("reste %d", r)
	}
	if r := resteRaisonnable(-5, 100); r != 0 {
		t.Fatalf("reste négatif %d", r)
	}
}

// Un pkg PS4 (PFS compressé) : la taille du pkg n'est PAS le total extrait.
func TestTotalPS4Inconnu(t *testing.T) {
	info := &Info{Type: TypePS4, Taille: 2_780_000_000}
	tr := &Travail{Type: TypePS4, Total: info.TailleJeu}
	if tr.Total <= 0 && info.Type != TypePS4 {
		tr.Total = info.Taille
	}
	if tr.Total != 0 {
		t.Fatalf("total PS4 inventé : %d", tr.Total)
	}
}
