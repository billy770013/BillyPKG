package main

// Canal de shadPS4 (1.3) : d'où vient le moteur shadPS4 installé par BillyPKG.
//   - stable  : dernière version officielle (tags « v.0.21.0 », archive shadps4-win64-sdl-0.21.0.zip) ;
//   - nightly : dernière pré-version officielle du jour (tag « Pre-release-shadPS4-AAAA-MM-JJ-<sha> »,
//               archive shadps4-win64-sdl-AAAA-MM-JJ-<sha7>.zip), relevé sur l'API GitHub le 28/11/2026 ;
//   - perso   : version corrigée publiée par nous sur NOTRE serveur (pas de jeton GitHub dans l'exe) :
//               <dossierMaj>shadps4/shadps4-perso.json = {version, fichier, sha256, taille, depot, tag, notes}
//               et l'archive à côté. L'empreinte SHA-256 est toujours exigée et vérifiée.
// L'interface Qt (shadps4qt) suit toujours la version officielle. Installation sur place, réglages, caches et
// dossier user jamais touchés, jamais pendant une partie (mêmes règles que le reste, voir installerComposant).

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	CanalStable  = "stable"
	CanalNightly = "nightly"
	CanalPerso   = "perso"
)

var (
	motifShadStable  = regexp.MustCompile(`(?i)^shadps4-win64-sdl-(?:\d{4}-)?\d+\.\d+\.\d+\.zip$`)
	motifShadNightly = regexp.MustCompile(`(?i)^shadps4-win64-sdl-\d{4}-\d{2}-\d{2}-[0-9a-f]{7,40}\.zip$`)
	reTagNightly     = regexp.MustCompile(`^Pre-release-shadPS4-(\d{4}-\d{2}-\d{2})-([0-9a-f]{7,40})$`)
	reFichierPerso   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,120}\.(?:zip|7z)$`)
	reSha256         = regexp.MustCompile(`^[0-9a-f]{64}$`)
	urlPersoShad     = dossierMaj + "shadps4/" // remplacé dans les tests
)

// canalShad : canal choisi (l'ancienne option « versions de test » de la 1.1 vaut « nightly »).
func canalShad() string {
	muConfig.Lock()
	defer muConfig.Unlock()
	switch config.ShadCanal {
	case CanalStable, CanalNightly, CanalPerso:
		return config.ShadCanal
	}
	if config.ShadTest {
		return CanalNightly
	}
	return CanalStable
}

// canalDeTag : canal d'une version installée, d'après son tag.
func canalDeTag(tag string) string {
	switch {
	case tag == "" || tag == "?":
		return ""
	case strings.HasPrefix(tag, "perso:"):
		return CanalPerso
	case reTagNightly.MatchString(tag):
		return CanalNightly
	}
	return CanalStable
}

func nomCanal(c string) string {
	switch c {
	case CanalNightly:
		return "Nightly"
	case CanalPerso:
		return "Personnalisée"
	case CanalStable:
		return "Stable"
	}
	return ""
}

// versionShadLisible : « Pre-release-shadPS4-2026-11-28-62434bde… » → « Nightly 2026-11-28 (62434bd) ».
func versionShadLisible(tag string) string {
	if m := reTagNightly.FindStringSubmatch(tag); m != nil {
		return "Nightly " + m[1] + " (" + m[2][:7] + ")"
	}
	if strings.HasPrefix(tag, "perso:") {
		return "Personnalisée " + strings.TrimPrefix(tag, "perso:")
	}
	return tag
}

// choisirReleaseShad : la plus récente du canal, avec la bonne archive Windows et une empreinte publiée.
func choisirReleaseShad(rels []Release, canal string) (*Release, *Asset) {
	var meilleure *Release
	var asset *Asset
	for i := range rels {
		r := &rels[i]
		if r.Draft {
			continue
		}
		motif := motifShadStable
		if canal == CanalNightly {
			if !r.Pre || !reTagNightly.MatchString(r.Tag) {
				continue
			}
			motif = motifShadNightly
		} else if r.Pre {
			continue
		}
		var a *Asset
		for j := range r.Assets {
			x := &r.Assets[j]
			if motif.MatchString(x.Nom) && strings.HasPrefix(strings.ToLower(x.Digest), "sha256:") {
				a = x
				break
			}
		}
		if a == nil {
			continue
		}
		if meilleure == nil || r.Publie.After(meilleure.Publie) {
			meilleure, asset = r, a
		}
	}
	return meilleure, asset
}

// PersoShad : fiche de la version personnalisée servie par notre serveur.
type PersoShad struct {
	Version string `json:"version"`
	Fichier string `json:"fichier"`
	Sha256  string `json:"sha256"`
	Taille  int64  `json:"taille"`
	Depot   string `json:"depot"` // pour information (ex. billy770013/shadPS4)
	Tag     string `json:"tag"`
	Date    string `json:"date"` // AAAA-MM-JJ
	Notes   string `json:"notes"`
}

// lirePersoShad : télécharge et valide shadps4-perso.json, puis en fait une « release » à une seule archive.
func lirePersoShad() (*Release, *Asset, *PersoShad, error) {
	if urlPersoShad == "" || urlPersoShad == "shadps4/" {
		return nil, nil, nil, fmt.Errorf("aucun serveur de versions personnalisées n'est configuré dans cette compilation de BillyPKG")
	}
	c := &http.Client{Timeout: 20 * time.Second}
	req, _ := http.NewRequest("GET", urlPersoShad+"shadps4-perso.json", nil)
	req.Header.Set("User-Agent", "BillyPKG")
	req.Header.Set("Cache-Control", "no-cache")
	r, err := c.Do(req)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("pas de connexion au serveur de BillyPKG")
	}
	defer r.Body.Close()
	if r.StatusCode == 404 {
		return nil, nil, nil, fmt.Errorf("aucune version personnalisée de shadPS4 n'est publiée pour l'instant")
	}
	if r.StatusCode != 200 {
		return nil, nil, nil, fmt.Errorf("le serveur répond %s", r.Status)
	}
	var p PersoShad
	if err := json.NewDecoder(io.LimitReader(r.Body, 64<<10)).Decode(&p); err != nil {
		return nil, nil, nil, fmt.Errorf("fiche de la version personnalisée illisible")
	}
	p.Sha256 = strings.ToLower(strings.TrimSpace(p.Sha256))
	p.Version = strings.TrimSpace(p.Version)
	switch {
	case p.Version == "" || len(p.Version) > 60:
		return nil, nil, nil, fmt.Errorf("fiche personnalisée : version manquante")
	case !reFichierPerso.MatchString(p.Fichier) || filepath.Base(p.Fichier) != p.Fichier:
		return nil, nil, nil, fmt.Errorf("fiche personnalisée : nom d'archive refusé")
	case !reSha256.MatchString(p.Sha256):
		return nil, nil, nil, fmt.Errorf("fiche personnalisée : empreinte SHA-256 manquante ou invalide")
	}
	publie := time.Now()
	if t, err := time.Parse("2006-01-02", p.Date); err == nil {
		publie = t
	}
	rel := &Release{Tag: "perso:" + p.Version, Publie: publie}
	a := &Asset{Nom: p.Fichier, URL: urlPersoShad + p.Fichier, Taille: p.Taille, Digest: "sha256:" + p.Sha256}
	rel.Assets = []Asset{*a}
	return rel, a, &p, nil
}

// verifierShad : comme verifierComposant, selon le canal choisi.
func verifierShad(c *Composant) error {
	canal := canalShad()
	var rel *Release
	var a *Asset
	var err error
	if canal == CanalPerso {
		rel, a, _, err = lirePersoShad()
	} else {
		var rels []Release
		rels, err = lireReleases(c.Depot, false)
		if err == nil {
			rel, a = choisirReleaseShad(rels, canal)
			if rel == nil {
				err = fmt.Errorf("aucune version %s Windows vérifiable publiée", strings.ToLower(nomCanal(canal)))
			}
		}
	}
	inst := versionInstallee(c)
	muEmu.Lock()
	defer muEmu.Unlock()
	c.Installe = existe(filepath.Join(dossierEmulateur(c.Emulateur), c.exe))
	c.Version = inst
	c.Canal = canal
	if err != nil {
		return err
	}
	c.release, c.asset = rel, a
	c.Derniere, c.DerniereDate = rel.Tag, rel.Publie.Unix()
	c.AJour = c.Installe && memeVersion(inst, rel.Tag)
	c.Verifie = time.Now().Unix()
	return nil
}
