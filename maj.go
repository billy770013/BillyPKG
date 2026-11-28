package main

// Mise à jour automatique de BillyPKG lui-même (même principe que BillyRemote 1.4) :
// maj.json lu toutes les 30 s à l'horloge murale (la veille du PC est comptée), jamais pendant une
// extraction, une partie ou une mise à jour d'émulateur. Nouvelle version → téléchargement → SHA-256 →
// l'exe actuel devient .old, le nouveau prend sa place et est relancé avec « --apres-maj --jeton=… » :
// il garde le même jeton, la fenêtre déjà ouverte se reconnecte et se recharge toute seule.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
)

const intervalleMaj = 30 * time.Second

type InfosMaj struct {
	Version string `json:"version"`
	Fichier string `json:"fichier"`
	Sha256  string `json:"sha256"`
	Taille  int64  `json:"taille"`
	Notes   string `json:"notes"`
}

var (
	majMu    sync.Mutex
	majEtat  = "" // "", téléchargement, installation, attente : …, erreur : …
	majVu    = ""
	majDispo *InfosMaj
)

func fautVerifier(maintenant, derniere time.Time) bool {
	if derniere.IsZero() {
		return true
	}
	ecart := maintenant.Round(0).Sub(derniere.Round(0))
	return ecart >= intervalleMaj || ecart < 0
}

// plusRecente : « 1.10 » > « 1.9 »
func plusRecente(a, b string) bool {
	pa, pb := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(pa) || i < len(pb); i++ {
		var x, y int
		if i < len(pa) {
			x, _ = strconv.Atoi(pa[i])
		}
		if i < len(pb) {
			y, _ = strconv.Atoi(pb[i])
		}
		if x != y {
			return x > y
		}
	}
	return false
}

func adresseMaj() string {
	if u := os.Getenv("BILLYPKG_MAJ"); u != "" { // essais uniquement
		return u
	}
	return dossierMaj
}

// raisonAttenteMaj : pourquoi on ne peut pas se mettre à jour maintenant ("" = on peut).
func raisonAttenteMaj() string {
	switch {
	case enCours():
		return "extraction en cours"
	case partieEnCours():
		return "partie en cours"
	}
	muEmu.Lock()
	defer muEmu.Unlock()
	if majEmuEnCours {
		return "mise à jour d'un émulateur en cours"
	}
	return ""
}

func verifierMaj() *InfosMaj {
	if adresseMaj() == "" { // aucun serveur de mises à jour configuré
		return nil
	}
	c := &http.Client{Timeout: 20 * time.Second}
	r, err := c.Get(adresseMaj() + "maj.json?t=" + strconv.FormatInt(time.Now().Unix(), 10))
	majMu.Lock()
	defer majMu.Unlock()
	majVu = time.Now().Format("15:04")
	if err != nil {
		return nil
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return nil
	}
	var m InfosMaj
	if json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&m) != nil || m.Version == "" || !plusRecente(m.Version, version) {
		majDispo = nil
		return nil
	}
	majDispo = &m
	return &m
}

func boucleMaj() {
	time.Sleep(8 * time.Second)
	var derniere time.Time
	t := time.NewTicker(5 * time.Second)
	defer t.Stop()
	for {
		if fautVerifier(time.Now(), derniere) {
			derniere = time.Now()
			if m := verifierMaj(); m != nil {
				if r := raisonAttenteMaj(); r != "" {
					majMu.Lock()
					majEtat = "attente : " + r
					majMu.Unlock()
				} else {
					logf("mise à jour %s trouvée : installation", m.Version)
					if err := installerMaj(m); err != nil {
						logf("mise à jour impossible : %v", err)
					}
				}
			}
		}
		<-t.C
	}
}

// installerMaintenant : bouton « Mettre à jour » de l'écran Outils.
func installerMaintenant() (string, error) {
	if r := raisonAttenteMaj(); r != "" {
		return "", errors.New("impossible pendant : " + r)
	}
	m := verifierMaj()
	if m == nil {
		return "", errors.New("tu as déjà la dernière version (" + version + ")")
	}
	go func() {
		time.Sleep(500 * time.Millisecond)
		if err := installerMaj(m); err != nil {
			logf("mise à jour impossible : %v", err)
		}
	}()
	return m.Version, nil
}

func installerMaj(m *InfosMaj) error {
	moi, err := os.Executable()
	if err != nil {
		return err
	}
	majMu.Lock()
	if majEtat == "téléchargement" || majEtat == "installation" {
		majMu.Unlock()
		return errors.New("déjà en cours")
	}
	majEtat = "téléchargement"
	majMu.Unlock()
	echec := func(e error) error { majMu.Lock(); majEtat = "erreur : " + e.Error(); majMu.Unlock(); return e }

	c := &http.Client{Timeout: 10 * time.Minute}
	r, err := c.Get(adresseMaj() + m.Fichier)
	if err != nil {
		return echec(errors.New("pas de connexion"))
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return echec(fmt.Errorf("serveur : %s", r.Status))
	}
	neuf := moi + ".new"
	f, err := os.Create(neuf)
	if err != nil {
		return echec(err)
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(r.Body, 200<<20))
	f.Close()
	if err != nil {
		os.Remove(neuf)
		return echec(err)
	}
	if hex.EncodeToString(h.Sum(nil)) != strings.ToLower(m.Sha256) || (m.Taille > 0 && n != m.Taille) {
		os.Remove(neuf)
		return echec(errors.New("fichier abîmé pendant le téléchargement"))
	}
	if r := raisonAttenteMaj(); r != "" { // quelque chose a démarré pendant le téléchargement
		os.Remove(neuf)
		majMu.Lock()
		majEtat = "attente : " + r
		majMu.Unlock()
		return nil
	}
	os.Chmod(neuf, 0o755)
	vieux := moi + ".old"
	os.Remove(vieux)
	if err := os.Rename(moi, vieux); err != nil {
		os.Remove(neuf)
		return echec(err)
	}
	if err := os.Rename(neuf, moi); err != nil {
		os.Rename(vieux, moi)
		return echec(err)
	}
	majMu.Lock()
	majEtat = "installation"
	majMu.Unlock()
	logf("passage à la version %s", m.Version)
	ln := ecouteur // libère le port pour la nouvelle version
	if ln != nil {
		ln.Close()
	}
	if err := exec.Command(moi, "--apres-maj", "--jeton="+jeton).Start(); err != nil {
		os.Rename(moi, moi+".rate")
		os.Rename(vieux, moi)
		logf("relance impossible (%v) : retour à %s", err, version)
		exec.Command(moi, "--apres-maj", "--jeton="+jeton).Start()
		os.Exit(0)
	}
	time.Sleep(200 * time.Millisecond)
	os.Exit(0)
	return nil
}

func nettoyerAncienne() {
	if moi, err := os.Executable(); err == nil {
		for i := 0; i < 20; i++ {
			e1 := os.Remove(moi + ".old")
			if e1 == nil || os.IsNotExist(e1) {
				os.Remove(moi + ".rate")
				return
			}
			time.Sleep(time.Second)
		}
	}
}

func etatMaj() map[string]any {
	majMu.Lock()
	defer majMu.Unlock()
	return map[string]any{"version": version, "etat": majEtat, "verifie": majVu, "dispo": majDispo}
}
