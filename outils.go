package main

// Les outils d'extraction (téléchargés à la demande, vérifiés par SHA-256) et les émulateurs (détectés).

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Outil struct {
	ID      string `json:"id"`
	Nom     string `json:"nom"`
	Role    string `json:"role"`
	Version string `json:"version"`
	Source  string `json:"source"` // page officielle
	url     string
	sha256  string
	exe     string // chemin de l'exe dans l'archive décompressée
	// état
	Installe bool   `json:"installe"`
	Chemin   string `json:"chemin"`
	Etat     string `json:"etat"` // "", "téléchargement", "erreur : …"
}

var (
	outils = []*Outil{
		{
			ID: "ps5", Nom: "pkg-to-anyps5", Role: "Extrait les pkg PS5 (fpkg, développement)",
			Version: "0.2.5", Source: "https://github.com/awake-devel/pkg-to-anyps5/releases/tag/v0.2.5",
			url:    "https://github.com/awake-devel/pkg-to-anyps5/releases/download/v0.2.5/pkg-to-anyps5-v0.2.5-windows-x86_64.zip",
			sha256: "af7e551e646c5430438b2a7f979d02484a537b2a1c30fd2fa9065cd6d07ba9b3",
			exe:    "pkg-to-anyps5-v0.2.5-windows-x86_64/pkg-to-anyps5.exe",
		},
		{
			ID: "ps4", Nom: "ShadPS4Plus PKG Extractor", Role: "Extrait les pkg PS4",
			Version: "1.1", Source: "https://github.com/AzaharPlus/shadPS4Plus/releases/tag/PKG_EXTRACTOR_1_1",
			url:    "https://github.com/AzaharPlus/shadPS4Plus/releases/download/PKG_EXTRACTOR_1_1/ShadPs4Plus-PkgExtractor-1.1-windows.zip",
			sha256: "a6a6dee84c1283949245c868e580ff8d0049d0e73df9de3096460ee26c6f04d7",
			exe:    "ShadPs4Plus-PkgExtractor-1.1-windows/pkg_extractor.exe",
		},
	}
	muOutils sync.Mutex
)

func outilParID(id string) *Outil {
	for _, o := range outils {
		if o.ID == id {
			return o
		}
	}
	return nil
}

func dossierOutil(o *Outil) string {
	return filepath.Join(dossierLocal(), "outils", o.ID+"-"+o.Version)
}

func rafraichirOutils() {
	muOutils.Lock()
	defer muOutils.Unlock()
	for _, o := range outils {
		p := filepath.Join(dossierOutil(o), filepath.FromSlash(o.exe))
		o.Chemin, o.Installe = p, existe(p)
	}
}

// installerOutil : télécharge l'archive officielle, vérifie son empreinte, la décompresse.
func installerOutil(o *Outil) error {
	muOutils.Lock()
	if o.Etat == "téléchargement" {
		muOutils.Unlock()
		return fmt.Errorf("déjà en cours")
	}
	o.Etat = "téléchargement"
	muOutils.Unlock()
	err := func() error {
		c := &http.Client{Timeout: 10 * time.Minute}
		r, err := c.Get(o.url)
		if err != nil {
			return fmt.Errorf("pas de connexion Internet (%v)", err)
		}
		defer r.Body.Close()
		if r.StatusCode != 200 {
			return fmt.Errorf("le serveur répond %s", r.Status)
		}
		tmp := filepath.Join(dossierLocal(), "outils", o.ID+".zip.part")
		os.MkdirAll(filepath.Dir(tmp), 0o755)
		f, err := os.Create(tmp)
		if err != nil {
			return err
		}
		h := sha256.New()
		_, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(r.Body, 200<<20))
		f.Close()
		defer os.Remove(tmp)
		if err != nil {
			return err
		}
		if hex.EncodeToString(h.Sum(nil)) != o.sha256 {
			return fmt.Errorf("le fichier téléchargé ne correspond pas à l'original (empreinte différente) : refusé")
		}
		dest := dossierOutil(o)
		os.RemoveAll(dest)
		return dezipper(tmp, dest)
	}()
	muOutils.Lock()
	if err != nil {
		o.Etat = "erreur : " + err.Error()
	} else {
		o.Etat = ""
	}
	muOutils.Unlock()
	rafraichirOutils()
	return err
}

func dezipper(zipPath, dest string) error {
	z, err := zip.OpenReader(zipPath)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		cible := filepath.Join(dest, filepath.FromSlash(f.Name))
		if !strings.HasPrefix(cible, filepath.Clean(dest)+string(os.PathSeparator)) {
			return fmt.Errorf("chemin dangereux dans l'archive : %s", f.Name)
		}
		if f.FileInfo().IsDir() {
			os.MkdirAll(cible, 0o755)
			continue
		}
		os.MkdirAll(filepath.Dir(cible), 0o755)
		r, err := f.Open()
		if err != nil {
			return err
		}
		w, err := os.Create(cible)
		if err != nil {
			r.Close()
			return err
		}
		_, err = io.Copy(w, r)
		w.Close()
		r.Close()
		if err != nil {
			return err
		}
	}
	return nil
}

// outilPret : renvoie le chemin de l'exe, en l'installant si besoin.
func outilPret(id string) (string, error) {
	o := outilParID(id)
	rafraichirOutils()
	if !o.Installe {
		if err := installerOutil(o); err != nil {
			return "", fmt.Errorf("installation de %s impossible : %v", o.Nom, err)
		}
	}
	return o.Chemin, nil
}
