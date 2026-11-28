package main

// Jeux déjà extraits (1.1) : reconnaissance d'un dossier de jeu, ajout à la bibliothèque avec une ligne
// « Ajouté (déjà extrait) » dans l'historique, recherche dans un dossier, reprise de l'historique 1.0.
//
// Un jeu = eboot.bin + sce_sys/param.sfo (PS4) ou sce_sys/param.json (PS5), à la racine du dossier choisi,
// dans app0/, dans un sous-dossier (CUSAxxxxx, PPSAxxxxx…) ou un niveau plus bas
// (« Jeu (extrait)\CUSA01163 » quand on choisit le dossier du dessus).

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// estJeu : ce dossier contient directement un jeu reconnu.
func estJeu(dir string) bool {
	if estFichierISO(dir) {
		return isoJouable(dir)
	}
	if estFichierSwitch(dir) {
		return switchJouable(dir)
	}
	if !existe(filepath.Join(dir, "eboot.bin")) {
		return estJeuPS3(dir)
	}
	return existe(filepath.Join(dir, "sce_sys", "param.sfo")) || existe(filepath.Join(dir, "sce_sys", "param.json"))
}

// sousDossiers : sous-dossiers triés, ceux qui ressemblent à un identifiant de jeu (CUSA…, PPSA…) et app0 d'abord.
func sousDossiers(dir string) []string {
	ents, _ := os.ReadDir(dir)
	var prio, autres []string
	for _, e := range ents {
		if !e.IsDir() {
			continue
		}
		n := e.Name()
		l := strings.ToLower(n)
		if strings.HasPrefix(l, ".") || l == "sce_sys" || l == "sce_module" || l == "$recycle.bin" || l == "usrdir" || l == "ps3_game" || l == "ps3_update" || l == "trophy" {
			continue
		}
		if l == "app0" || reIDJeu.MatchString(strings.ToUpper(n)) {
			prio = append(prio, filepath.Join(dir, n))
		} else {
			autres = append(autres, filepath.Join(dir, n))
		}
	}
	sort.Strings(prio)
	sort.Strings(autres)
	return append(prio, autres...)
}

// raisonPasJeu : explication claire quand un dossier n'est pas reconnu.
func raisonPasJeu(dir string) string {
	if !existe(dir) {
		return "Ce dossier n'existe plus."
	}
	if estFichierISO(dir) {
		i := &Info{}
		analyserISO(dir, i)
		if i.Probleme != "" {
			return i.Probleme
		}
	}
	if estFichierSwitch(dir) {
		i := &Info{}
		analyserSwitch(dir, i)
		if i.Probleme != "" {
			return i.Probleme
		}
	}
	eboot := existe(filepath.Join(dir, "eboot.bin"))
	if !eboot {
		for _, s := range sousDossiers(dir) {
			if existe(filepath.Join(s, "eboot.bin")) {
				eboot = true
				break
			}
		}
	}
	if eboot {
		return "Ce dossier contient un eboot.bin, mais pas de dossier sce_sys avec param.sfo (PS4) ou param.json (PS5) : ce n'est pas un jeu complet."
	}
	if fichierCI(dir, "PARAM.SFO") != "" || fichierCI(dir, "PS3_GAME") != "" {
		if b, err := os.ReadFile(fichierCI(dir, "PARAM.SFO")); err == nil && strings.EqualFold(lireSFO(b)["CATEGORY"], "GD") {
			return "C'est une mise à jour PS3 (pas un jeu) : elle s'applique au jeu qui a le même identifiant."
		}
		return "Ce dossier ressemble à un jeu PS3, mais il manque USRDIR/EBOOT.BIN : ce n'est pas un jeu complet."
	}
	return "Ce dossier n'est pas un jeu reconnu. PS4/PS5 : un fichier eboot.bin et un dossier sce_sys (param.sfo ou param.json). PS3 : PS3_GAME/PARAM.SFO et PS3_GAME/USRDIR/EBOOT.BIN (disque) ou PARAM.SFO et USRDIR/EBOOT.BIN (jeu PSN)."
}

var errPasJeu = errors.New("pas un jeu")

// cleJeu : clé anti-doublon (identifiant + chemin).
func cleJeu(titleID, chemin string) string {
	return strings.ToUpper(titleID) + "|" + strings.ToLower(filepath.Clean(chemin))
}

type ResultatAjout struct {
	Chemin  string `json:"chemin"`
	Titre   string `json:"titre"`
	TitleID string `json:"titleId"`
	Type    string `json:"type"`
	Nouveau bool   `json:"nouveau"`
}

// ajouterJeuExtrait : ajoute un jeu déjà extrait à la bibliothèque (+ ligne d'historique la première fois).
func ajouterJeuExtrait(dir string) (*ResultatAjout, error) {
	dir = filepath.Clean(dir)
	jeu := trouverJeu(dir)
	if jeu == "" {
		return nil, errPasJeu
	}
	i := analyserDossier(jeu)
	if i.EbootDir == "" || i.Type == TypeInconnu {
		return nil, errPasJeu
	}
	titre := i.Titre
	if titre == "" {
		titre = filepath.Base(jeu)
		if strings.EqualFold(titre, "app0") {
			titre = strings.TrimSuffix(filepath.Base(filepath.Dir(jeu)), " (extrait)")
		}
	}
	res := &ResultatAjout{Chemin: jeu, Titre: titre, TitleID: i.TitleID, Type: i.Type}
	cle := cleJeu(i.TitleID, jeu)
	muConfig.Lock()
	deja := false
	for _, j := range config.BiblioJeux {
		if strings.EqualFold(filepath.Clean(j), jeu) || strings.EqualFold(filepath.Clean(trouverJeuCache(j)), jeu) {
			deja = true
		}
	}
	dejaHisto := false
	for _, h := range config.Historique {
		if (h.Etat == "fini" || h.Etat == "ajoute") && h.DossierJeu != "" && cleJeu(h.TitleID, h.DossierJeu) == cle {
			dejaHisto = true
		}
	}
	masque := false
	for _, m := range config.BiblioMasques {
		if strings.EqualFold(filepath.Clean(m), jeu) {
			masque = true
		}
	}
	for _, d := range config.BiblioDossiers { // déjà visible grâce à un dossier surveillé
		if rel, err := filepath.Rel(filepath.Clean(d), jeu); err == nil && !strings.HasPrefix(rel, "..") && strings.Count(rel, string(os.PathSeparator)) < 3 {
			deja = true
		}
	}
	res.Nouveau = !(deja || dejaHisto) || masque
	config.BiblioJeux = ajouterUnique(config.BiblioJeux, jeu)
	config.BiblioMasques = retirer(config.BiblioMasques, jeu)
	if !dejaHisto {
		config.Historique = append([]Historique{{
			ID: idCourt(), Date: time.Now().Unix(), Type: i.Type, Titre: titre, TitleID: i.TitleID,
			Source: dir, Sortie: jeu, DossierJeu: jeu, Emulateur: i.Emulateur, Etat: "ajoute", Taille: i.TailleJeu,
			Message: "Ajouté (déjà extrait)",
		}}, config.Historique...)
		if len(config.Historique) > 40 {
			config.Historique = config.Historique[:40]
		}
	}
	muConfig.Unlock()
	sauverConfig()
	return res, nil
}

// trouverJeuCache : comme trouverJeu, mais sans relire le disque pour un chemin déjà connu comme jeu.
func trouverJeuCache(p string) string {
	if estJeu(p) {
		return p
	}
	return trouverJeu(p)
}

// rechercherEtAjouter : cherche tous les jeux sous racine (3 niveaux) et les ajoute, sans doublon.
func rechercherEtAjouter(racine string) (trouves []ResultatAjout, err error) {
	racine = filepath.Clean(racine)
	if !existe(racine) {
		return nil, os.ErrNotExist
	}
	vus := map[string]bool{}
	for _, d := range chercherJeux(racine) {
		r, e := ajouterJeuExtrait(d)
		if e != nil {
			continue
		}
		k := cleJeu(r.TitleID, r.Chemin)
		if vus[k] {
			continue
		}
		vus[k] = true
		trouves = append(trouves, *r)
	}
	return trouves, nil
}

// reprendreHistorique : au démarrage, les jeux extraits avec la 1.0 (historique « fini ») entrent
// dans la bibliothèque pour de bon, même si on efface l'historique ensuite.
func reprendreHistorique() int {
	muConfig.Lock()
	h := append([]Historique(nil), config.Historique...)
	muConfig.Unlock()
	n := 0
	for _, x := range h {
		if x.Etat != "fini" || x.DossierJeu == "" || !estJeu(x.DossierJeu) {
			continue
		}
		muConfig.Lock()
		avant := len(config.BiblioJeux)
		config.BiblioJeux = ajouterUnique(config.BiblioJeux, x.DossierJeu)
		if len(config.BiblioJeux) > avant {
			n++
		}
		muConfig.Unlock()
	}
	if n > 0 {
		sauverConfig()
		logf("bibliothèque : %d jeu(x) repris de l'historique", n)
	}
	return n
}

// retrouverDossier : un dossier glissé dans la fenêtre n'a pas de chemin (limite du navigateur) :
// on le cherche par son nom là où les jeux sont d'habitude, et on ne garde qu'un dossier qui contient des jeux.
func retrouverDossier(nom string) string {
	u := os.Getenv("USERPROFILE")
	if u == "" {
		u, _ = os.UserHomeDir()
	}
	muConfig.Lock()
	racines := []string{config.DernierDossier, config.DernierSortie, filepath.Dir(config.DernierSortie), filepath.Dir(filepath.Dir(config.DernierSortie))}
	for _, h := range config.Historique {
		racines = append(racines, filepath.Dir(h.Sortie), filepath.Dir(h.Source))
	}
	racines = append(racines, config.BiblioDossiers...)
	muConfig.Unlock()
	racines = append(racines, filepath.Join(u, "Downloads"), filepath.Join(u, "Desktop"), filepath.Join(u, "Documents"), u)
	racines = append(racines, lecteurs()...)
	fin := time.Now().Add(6 * time.Second)
	vus := map[string]bool{}
	for _, r := range racines {
		if r == "" || r == "." || vus[strings.ToLower(r)] || !existe(r) {
			continue
		}
		vus[strings.ToLower(r)] = true
		if p := chercherNomDossier(r, nom, 3, fin); p != "" {
			return p
		}
		if time.Now().After(fin) {
			break
		}
	}
	return ""
}

func chercherNomDossier(racine, nom string, prof int, fin time.Time) string {
	if prof < 0 || time.Now().After(fin) {
		return ""
	}
	if strings.EqualFold(filepath.Base(racine), nom) && (trouverJeu(racine) != "" || len(chercherJeux(racine)) > 0) {
		return racine
	}
	ents, err := os.ReadDir(racine)
	if err != nil {
		return ""
	}
	for _, e := range ents {
		n := e.Name()
		l := strings.ToLower(n)
		if !e.IsDir() || strings.HasPrefix(l, ".") || strings.HasPrefix(l, "$") || l == "windows" || l == "appdata" ||
			l == "program files" || l == "program files (x86)" || l == "programdata" || l == "sce_sys" || l == "sce_module" {
			continue
		}
		if p := chercherNomDossier(filepath.Join(racine, n), nom, prof-1, fin); p != "" {
			return p
		}
	}
	return ""
}
