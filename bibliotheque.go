package main

// Bibliothèque : tous les jeux extraits (historique + dossiers choisis par l'utilisateur), PS4 et PS5,
// avec jaquette (sce_sys/icon0.png), nom, identifiant, version et taille.

import (
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type JeuBiblio struct {
	Chemin      string `json:"chemin"` // dossier qui contient eboot.bin
	Type        string `json:"type"`
	Titre       string `json:"titre"`
	TitleID     string `json:"titleId"`
	Version     string `json:"version"`
	Categorie   string `json:"categorie"`
	Taille      int64  `json:"taille"`
	NbFichiers  int    `json:"nbFichiers"`
	Icone       bool   `json:"icone"`
	Emulateur   string `json:"emulateur"`
	Ajoute      int64  `json:"ajoute"`    // date d'extraction ou d'ajout
	Source      string `json:"source"`    // historique · dossier · ajout
	ProfilJeu   bool   `json:"profilJeu"` // a des réglages propres
	DernierJeu  int64  `json:"dernierJeu"`
	DernierEtat string `json:"dernierEtat"`
}

type entreeCache struct {
	info  *Info
	mtime time.Time
}

var (
	muBiblio    sync.Mutex
	cacheBiblio = map[string]entreeCache{}
)

// infoJeu : analyse d'un dossier de jeu, gardée en mémoire tant que le dossier ne change pas.
func infoJeu(dir string) *Info {
	st, err := os.Stat(dir)
	if err != nil {
		return nil
	}
	muBiblio.Lock()
	e, ok := cacheBiblio[dir]
	muBiblio.Unlock()
	if ok && e.mtime.Equal(st.ModTime()) {
		return e.info
	}
	i := analyserDossier(dir)
	if i.EbootDir == "" {
		return nil
	}
	muBiblio.Lock()
	cacheBiblio[dir] = entreeCache{i, st.ModTime()}
	muBiblio.Unlock()
	return i
}

// chercherJeux : dossiers de jeux sous racine (3 niveaux au plus, sans entrer dans un jeu trouvé).
func chercherJeux(racine string) []string {
	var out []string
	base := strings.Count(filepath.Clean(racine), string(os.PathSeparator))
	filepath.WalkDir(racine, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if !d.IsDir() { // images disque PS3 et jeux Switch (pas les .nca isolés : un jeu en contient des dizaines)
			ext := strings.ToLower(filepath.Ext(p))
			if ext == ".iso" && isoJouable(p) {
				out = append(out, p)
			} else if ext != ".nca" && ext != ".nso" && estFichierSwitch(p) && switchJouable(p) {
				out = append(out, p)
			}
			return nil
		}
		n := strings.ToLower(d.Name())
		if p != racine && (strings.HasPrefix(n, ".") || n == "$recycle.bin" || n == "windows" || n == "appdata" || n == "sce_sys" || n == "sce_module" || n == "usrdir" || n == "ps3_game") {
			return filepath.SkipDir
		}
		if estJeu(p) {
			out = append(out, p)
			return filepath.SkipDir
		}
		if strings.Count(p, string(os.PathSeparator))-base >= 3 {
			return filepath.SkipDir
		}
		return nil
	})
	return out
}

func bibliotheque() []JeuBiblio {
	muConfig.Lock()
	histo := append([]Historique(nil), config.Historique...)
	dossiers := append([]string(nil), config.BiblioDossiers...)
	ajouts := append([]string(nil), config.BiblioJeux...)
	masques := map[string]bool{}
	for _, m := range config.BiblioMasques {
		masques[strings.ToLower(m)] = true
	}
	profils := map[string]bool{}
	for k := range config.Profils {
		profils[k] = true
	}
	parties := append([]Partie(nil), config.Parties...)
	muConfig.Unlock()

	type cand struct {
		chemin, source string
		date           int64
	}
	var cands []cand
	for _, h := range histo {
		if h.Etat == "fini" && h.DossierJeu != "" {
			cands = append(cands, cand{h.DossierJeu, "historique", h.Date})
		}
	}
	for _, a := range ajouts {
		cands = append(cands, cand{a, "ajout", 0})
	}
	for _, d := range dossiers {
		for _, j := range chercherJeux(d) {
			cands = append(cands, cand{j, "dossier", 0})
		}
	}
	for _, j := range jeuxRPCS3() { // jeux installés dans RPCS3 et ceux de sa liste
		cands = append(cands, cand{j, "rpcs3", 0})
	}
	vus := map[string]bool{}
	var out []JeuBiblio
	for _, c := range cands {
		jeu := trouverJeu(c.chemin)
		if jeu == "" {
			continue
		}
		k := strings.ToLower(filepath.Clean(jeu))
		if vus[k] || masques[k] {
			continue
		}
		vus[k] = true
		i := infoJeu(jeu)
		if i == nil {
			continue
		}
		date := c.date
		if date == 0 {
			if st, err := os.Stat(jeu); err == nil {
				date = st.ModTime().Unix()
			}
		}
		j := JeuBiblio{Chemin: jeu, Type: i.Type, Titre: i.Titre, TitleID: i.TitleID, Version: i.Version, Categorie: i.Categorie,
			Taille: i.TailleJeu, NbFichiers: i.NbFichiers, Icone: i.Icone, Emulateur: i.Emulateur, Ajoute: date, Source: c.source,
			ProfilJeu: profils[strings.ToUpper(i.TitleID)]}
		if j.Titre == "" {
			j.Titre = filepath.Base(jeu)
			if strings.EqualFold(j.Titre, "app0") {
				j.Titre = strings.TrimSuffix(filepath.Base(filepath.Dir(jeu)), " (extrait)")
			}
		}
		for _, p := range parties {
			if strings.EqualFold(filepath.Clean(p.Dossier), filepath.Clean(jeu)) {
				j.DernierJeu, j.DernierEtat = p.Debut, p.Etat
				break
			}
		}
		out = append(out, j)
	}
	sort.SliceStable(out, func(a, b int) bool {
		da, db := out[a].DernierJeu, out[b].DernierJeu
		if da != db {
			return da > db // joué récemment d'abord
		}
		return out[a].Ajoute > out[b].Ajoute
	})
	return out
}

func iconeJeu(dir string) []byte {
	if i := infoJeu(dir); i != nil {
		return i.icone
	}
	return nil
}

func ajouterDossierBiblio(d string) (int, error) {
	d = filepath.Clean(d)
	if !existe(d) {
		return 0, os.ErrNotExist
	}
	if trouverJeu(d) != "" { // c'est directement un jeu
		muConfig.Lock()
		config.BiblioJeux = ajouterUnique(config.BiblioJeux, d)
		config.BiblioMasques = retirer(config.BiblioMasques, trouverJeu(d))
		muConfig.Unlock()
		sauverConfig()
		return 1, nil
	}
	n := len(chercherJeux(d))
	muConfig.Lock()
	config.BiblioDossiers = ajouterUnique(config.BiblioDossiers, d)
	muConfig.Unlock()
	sauverConfig()
	return n, nil
}

func masquerJeu(chemin string) {
	muConfig.Lock()
	config.BiblioMasques = ajouterUnique(config.BiblioMasques, filepath.Clean(chemin))
	config.BiblioJeux = retirer(config.BiblioJeux, chemin)
	muConfig.Unlock()
	sauverConfig()
}

func retirerDossierBiblio(d string) {
	muConfig.Lock()
	config.BiblioDossiers = retirer(config.BiblioDossiers, d)
	muConfig.Unlock()
	sauverConfig()
}

func ajouterUnique(l []string, v string) []string {
	for _, x := range l {
		if strings.EqualFold(filepath.Clean(x), filepath.Clean(v)) {
			return l
		}
	}
	return append(l, v)
}

func retirer(l []string, v string) []string {
	var out []string
	for _, x := range l {
		if !strings.EqualFold(filepath.Clean(x), filepath.Clean(v)) {
			out = append(out, x)
		}
	}
	return out
}
