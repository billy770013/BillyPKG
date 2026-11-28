package main

// Routes ajoutées en 1.1 : bibliothèque, parties, réglages par jeu, émulateurs, mise à jour.

import (
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

func majEmuOccupe() bool {
	muEmu.Lock()
	defer muEmu.Unlock()
	if majEmuEnCours {
		return true
	}
	for _, c := range composants {
		if strings.HasPrefix(c.Etat, "téléchargement") || c.Etat == "installation" {
			return true
		}
	}
	return false
}

func routes11(mux *http.ServeMux) {
	// ---------- bibliothèque ----------
	mux.HandleFunc("/api/biblio", protege(func(w http.ResponseWriter, r *http.Request) {
		muConfig.Lock()
		dossiers := append([]string{}, config.BiblioDossiers...)
		muConfig.Unlock()
		jsonOK(w, map[string]any{"ok": true, "jeux": bibliotheque(), "dossiers": dossiers, "emulateurs": emulateurs(), "partie": partieCopie()})
	}))
	mux.HandleFunc("/api/biblio/icone", protege(func(w http.ResponseWriter, r *http.Request) {
		b := iconeJeu(r.URL.Query().Get("chemin"))
		if len(b) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Write(b)
	}))
	mux.HandleFunc("/api/biblio/ajouter", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Chemin string }
		lireCorps(r, &q)
		if q.Chemin == "" {
			muConfig.Lock()
			d := config.DernierSortie
			muConfig.Unlock()
			p, err := choisirDossier(parentExistant(d), "Choisis un dossier de jeux (ou un jeu extrait)")
			if err != nil {
				jsonErr(w, 500, "la fenêtre de choix n'a pas pu s'ouvrir")
				return
			}
			if p == "" {
				jsonOK(w, map[string]any{"ok": true, "annule": true})
				return
			}
			q.Chemin = p
		}
		n, err := ajouterDossierBiblio(q.Chemin)
		if err != nil {
			jsonErr(w, 400, "ce dossier n'existe plus")
			return
		}
		jsonOK(w, map[string]any{"ok": true, "trouves": n, "chemin": q.Chemin})
	}))
	// jeu déjà extrait : un dossier de jeu, ou un dossier qui en contient plusieurs (tous ajoutés)
	ajoutJeux := func(w http.ResponseWriter, r *http.Request, recherche bool) {
		var q struct{ Chemin string }
		lireCorps(r, &q)
		if q.Chemin == "" {
			muConfig.Lock()
			d := config.DernierSortie
			muConfig.Unlock()
			titre := "Choisis le dossier du jeu déjà extrait"
			if recherche {
				titre = "Choisis le dossier où chercher tes jeux"
			}
			p, err := choisirDossier(parentExistant(d), titre)
			if err != nil {
				jsonErr(w, 500, "la fenêtre de choix n'a pas pu s'ouvrir")
				return
			}
			if p == "" {
				jsonOK(w, map[string]any{"ok": true, "annule": true})
				return
			}
			q.Chemin = p
		}
		if !existe(q.Chemin) {
			jsonErr(w, 400, "Ce dossier n'existe plus.")
			return
		}
		var jeux []ResultatAjout
		if !recherche {
			if res, err := ajouterJeuExtrait(q.Chemin); err == nil {
				jeux = []ResultatAjout{*res}
			}
		}
		if len(jeux) == 0 { // pas un jeu à lui seul : on cherche dedans
			jeux, _ = rechercherEtAjouter(q.Chemin)
		}
		if len(jeux) == 0 {
			msg := raisonPasJeu(q.Chemin)
			if recherche {
				msg = "Aucun jeu PS4 ou PS5 trouvé dans ce dossier (ni dans ses sous-dossiers, sur 3 niveaux). Un jeu, c'est un eboot.bin et un dossier sce_sys avec param.sfo (PS4) ou param.json (PS5)."
			}
			jsonErr(w, 400, msg)
			return
		}
		nouveaux := 0
		for _, j := range jeux {
			if j.Nouveau {
				nouveaux++
			}
		}
		jsonOK(w, map[string]any{"ok": true, "jeux": jeux, "trouves": len(jeux), "nouveaux": nouveaux, "chemin": q.Chemin})
	}
	mux.HandleFunc("/api/biblio/ajouter-jeu", protege(func(w http.ResponseWriter, r *http.Request) { ajoutJeux(w, r, false) }))
	mux.HandleFunc("/api/biblio/rechercher", protege(func(w http.ResponseWriter, r *http.Request) { ajoutJeux(w, r, true) }))
	mux.HandleFunc("/api/biblio/masquer", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Chemin string }
		lireCorps(r, &q)
		if q.Chemin != "" {
			masquerJeu(q.Chemin)
		}
		jsonOK(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/biblio/retirer-dossier", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Chemin string }
		lireCorps(r, &q)
		retirerDossierBiblio(q.Chemin)
		jsonOK(w, map[string]any{"ok": true})
	}))

	// ---------- parties ----------
	mux.HandleFunc("/api/jouer", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Dossier, Emulateur string }
		lireCorps(r, &q)
		if q.Emulateur == "" {
			if i := infoJeu(trouverJeu(q.Dossier)); i != nil {
				q.Emulateur = i.Emulateur
			}
		}
		p, err := lancerPartie(q.Emulateur, q.Dossier)
		if err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		jsonOK(w, map[string]any{"ok": true, "partie": p})
	}))
	mux.HandleFunc("/api/parties", protege(func(w http.ResponseWriter, r *http.Request) {
		muConfig.Lock()
		h := append([]Partie{}, config.Parties...)
		muConfig.Unlock()
		jsonOK(w, map[string]any{"ok": true, "enCours": partieCopie(), "parties": h})
	}))
	mux.HandleFunc("/api/partie/arreter", protege(func(w http.ResponseWriter, r *http.Request) {
		if err := arreterPartie(); err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		jsonOK(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/partie/rapport", protege(func(w http.ResponseWriter, r *http.Request) {
		p := partieParID(r.URL.Query().Get("id"))
		if p == nil {
			jsonErr(w, 404, "partie introuvable")
			return
		}
		jsonOK(w, map[string]any{"ok": true, "texte": rapportTexte(p)})
	}))
	mux.HandleFunc("/api/partie/journal", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ ID string }
		lireCorps(r, &q)
		p := partieParID(q.ID)
		if p == nil || !existe(p.Journal) {
			jsonErr(w, 404, "journal introuvable")
			return
		}
		ouvrirExplorateur(p.Journal, true)
		jsonOK(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/parties/effacer", protege(func(w http.ResponseWriter, r *http.Request) {
		muConfig.Lock()
		for _, p := range config.Parties {
			if p.Journal != "" {
				removeQuiet(p.Journal)
			}
		}
		config.Parties = nil
		muConfig.Unlock()
		sauverConfig()
		jsonOK(w, map[string]any{"ok": true})
	}))

	// ---------- journal en direct ----------
	mux.HandleFunc("/api/partie/direct", protege(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		depuis, _ := strconv.Atoi(q.Get("depuis"))
		if depuis < 1 {
			depuis = 1
		}
		id := q.Get("id")
		muPartie.Lock()
		cur := partie
		var c Partie
		var d *direct
		if cur != nil && (id == "" || id == cur.ID) {
			c, d = *cur, cur.direct
		}
		muPartie.Unlock()
		if d == nil {
			pp := partieParID(id)
			if pp == nil {
				jsonOK(w, map[string]any{"ok": true, "aucune": true})
				return
			}
			c = *pp
		}
		rep := map[string]any{"ok": true, "id": c.ID, "titre": c.Titre, "titleId": c.TitleID, "emulateur": c.Emulateur,
			"etat": c.Etat, "debut": c.Debut, "fin": c.Fin, "diagnostic": c.Diagnostic, "fichier": filepath.Base(c.Journal)}
		if c.Etat != "en_cours" {
			rep["code"] = codeLisible(c.Code)
		}
		if d != nil {
			l, suiv, coupe := d.depuis(depuis, 3000)
			rep["lignes"], rep["suivant"], rep["coupe"] = l, suiv, coupe
		} else {
			txt, _ := lireJournalGarde(filepath.Base(c.Journal))
			l := lignesDeTexte(txt)
			if depuis-1 < len(l) {
				l = l[depuis-1:]
			} else {
				l = nil
			}
			rep["lignes"], rep["suivant"] = l, depuis+len(l)
		}
		jsonOK(w, rep)
	}))
	mux.HandleFunc("/api/journaux", protege(func(w http.ResponseWriter, r *http.Request) {
		jsonOK(w, map[string]any{"ok": true, "journaux": journauxDe(r.URL.Query().Get("titleId")), "dossier": dossierJournaux()})
	}))
	mux.HandleFunc("/api/journal/lire", protege(func(w http.ResponseWriter, r *http.Request) {
		txt, ok := lireJournalGarde(r.URL.Query().Get("fichier"))
		if !ok {
			jsonErr(w, 404, "ce journal n'existe plus")
			return
		}
		jsonOK(w, map[string]any{"ok": true, "lignes": lignesDeTexte(txt)})
	}))
	mux.HandleFunc("/api/journaux/ouvrir", protege(func(w http.ResponseWriter, r *http.Request) {
		os.MkdirAll(dossierJournaux(), 0o755)
		ouvrirExplorateur(dossierJournaux(), false)
		jsonOK(w, map[string]any{"ok": true})
	}))

	// ---------- réglages par jeu ----------
	mux.HandleFunc("/api/profil", protege(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var q struct {
				TitleID string
				Commun  bool
				Profil  Profil
			}
			if lireCorps(r, &q) != nil {
				jsonErr(w, 400, "requête invalide")
				return
			}
			id := strings.ToUpper(strings.TrimSpace(q.TitleID))
			if q.Commun {
				id = ""
			}
			enregistrerProfil(id, q.Profil)
			jsonOK(w, map[string]any{"ok": true})
			return
		}
		id := strings.ToUpper(r.URL.Query().Get("titleId"))
		p, propre := profilPour(id)
		muConfig.Lock()
		commun := profilDefaut()
		if config.ProfilCommun != nil {
			commun = *config.ProfilCommun
			commun.Frequence = frequenceValide(commun.Frequence)
		}
		muConfig.Unlock()
		jsonOK(w, map[string]any{"ok": true, "profil": p, "propre": propre, "commun": commun, "defaut": profilDefaut()})
	}))
	mux.HandleFunc("/api/profil/oublier", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ TitleID string }
		lireCorps(r, &q)
		if q.TitleID != "" {
			oublierProfil(q.TitleID)
		}
		jsonOK(w, map[string]any{"ok": true})
	}))

	// ---------- émulateurs ----------
	mux.HandleFunc("/api/emu/verifier", protege(func(w http.ResponseWriter, r *http.Request) {
		var erreurs []string
		for _, c := range composants {
			majEtatComposant(c, "vérification", 0)
			if err := verifierComposant(c); err != nil {
				majEtatComposant(c, "erreur : "+err.Error(), 0)
				erreurs = append(erreurs, c.Nom+" : "+err.Error())
			} else {
				majEtatComposant(c, "", 0)
			}
		}
		jsonOK(w, map[string]any{"ok": len(erreurs) == 0, "erreur": strings.Join(erreurs, " · "), "composants": copieComposants(), "emulateurs": emulateurs()})
	}))
	mux.HandleFunc("/api/emu/maj", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Emulateur string }
		lireCorps(r, &q)
		if q.Emulateur == "eden" {
			jsonErr(w, 400, "Eden se met à jour à la main : télécharge la nouvelle version sur sa page officielle et remplace son dossier.")
			return
		}
		if q.Emulateur != "kyty" && q.Emulateur != "shadps4" && q.Emulateur != "rpcs3" {
			jsonErr(w, 400, "émulateur inconnu")
			return
		}
		if raison := raisonBlocageEmu(q.Emulateur); raison != "" {
			jsonErr(w, 409, "Pas maintenant : "+raison+".")
			return
		}
		go func() {
			if err := majEmulateur(q.Emulateur); err != nil {
				logf("mise à jour %s : %v", q.Emulateur, err)
			}
		}()
		jsonOK(w, map[string]any{"ok": true})
	}))
	// ---------- Eden (Switch) ----------
	mux.HandleFunc("/api/eden/dossier", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Chemin string }
		lireCorps(r, &q)
		d := filepath.Clean(strings.Trim(strings.TrimSpace(q.Chemin), `"`))
		if q.Chemin == "" {
			muConfig.Lock()
			config.EdenDossier = ""
			muConfig.Unlock()
			sauverConfig()
			jsonOK(w, map[string]any{"ok": true, "emulateurs": emulateurs()})
			return
		}
		if strings.EqualFold(filepath.Base(d), "eden.exe") {
			d = filepath.Dir(d)
		}
		if !existe(filepath.Join(d, "eden.exe")) {
			jsonErr(w, 400, "Pas d'eden.exe dans ce dossier : choisis le dossier où se trouve eden.exe.")
			return
		}
		muConfig.Lock()
		config.EdenDossier = d
		muConfig.Unlock()
		sauverConfig()
		jsonOK(w, map[string]any{"ok": true, "emulateurs": emulateurs()})
	}))
	mux.HandleFunc("/api/eden/ouvrir", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Quoi string }
		lireCorps(r, &q)
		d := dossierEden()
		if !existe(filepath.Join(d, "eden.exe")) {
			jsonErr(w, 400, "Eden n'est pas trouvé : choisis son dossier d'abord.")
			return
		}
		var cible string
		switch q.Quoi {
		case "cles":
			cible = dossierClesEden(d)
		case "firmware":
			cible = filepath.Join(dossierUtilisateurEden(d), "nand", "system", "Contents", "registered")
		case "journal":
			cible = filepath.Join(dossierUtilisateurEden(d), "log")
		default:
			cible = dossierUtilisateurEden(d)
		}
		if err := os.MkdirAll(cible, 0o755); err != nil { // Eden crée lui-même ces dossiers : on fait pareil
			jsonErr(w, 500, "Impossible de créer "+cible)
			return
		}
		ouvrirExplorateur(cible, false)
		jsonOK(w, map[string]any{"ok": true, "chemin": cible})
	}))
	mux.HandleFunc("/api/emu/options", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			MajAuto   *bool
			ShadTest  *bool
			ShadCanal *string
		}
		lireCorps(r, &q)
		muConfig.Lock()
		if q.MajAuto != nil {
			config.EmuMajManuelle = !*q.MajAuto
		}
		changeShad := q.ShadTest != nil && *q.ShadTest != config.ShadTest
		if q.ShadTest != nil {
			config.ShadTest = *q.ShadTest
		}
		if q.ShadCanal != nil {
			switch *q.ShadCanal {
			case CanalStable, CanalNightly, CanalPerso:
				changeShad = changeShad || *q.ShadCanal != config.ShadCanal
				config.ShadCanal = *q.ShadCanal
				config.ShadTest = *q.ShadCanal == CanalNightly
			default:
				muConfig.Unlock()
				jsonErr(w, 400, "canal inconnu")
				return
			}
		}
		muConfig.Unlock()
		sauverConfig()
		if changeShad { // nouvelle vérification tout de suite : l'écran montre la version du nouveau canal (ou pourquoi il n'y en a pas)
			go func() {
				c := composantParID("shadps4")
				if err := verifierComposant(c); err != nil {
					majEtatComposant(c, "erreur : "+err.Error(), 0)
				} else {
					majEtatComposant(c, "", 0)
				}
			}()
		}
		jsonOK(w, map[string]any{"ok": true})
	}))
	// ---------- PS3 (1.2) ----------
	mux.HandleFunc("/api/installer-ps3", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Chemin string }
		if lireCorps(r, &q) != nil || q.Chemin == "" {
			jsonErr(w, 400, "requête invalide")
			return
		}
		info := analyserEtGarder(q.Chemin)
		if err := demarrerInstallPS3(info); err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		jsonOK(w, map[string]any{"ok": true, "travail": travailCopie()})
	}))
	mux.HandleFunc("/api/rpcs3/firmware", protege(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			muEmu.Lock()
			occupe := etatFirmware.Etat == "téléchargement" || etatFirmware.Etat == "installation"
			muEmu.Unlock()
			if occupe {
				jsonErr(w, 409, "déjà en cours")
				return
			}
			if raison := raisonBlocageEmu("rpcs3"); raison != "" {
				jsonErr(w, 409, "Pas maintenant : "+raison+".")
				return
			}
			go func() {
				if err := installerFirmwarePS3(); err != nil {
					logf("firmware PS3 : %v", err)
				}
			}()
		}
		muEmu.Lock()
		et := etatFirmware
		muEmu.Unlock()
		jsonOK(w, map[string]any{"ok": true, "etat": et.Etat, "progres": et.Progres, "firmware": firmwarePS3(dossierRPCS3())})
	}))
	mux.HandleFunc("/api/maj/installer", protege(func(w http.ResponseWriter, r *http.Request) {
		v, err := installerMaintenant()
		if err != nil {
			jsonErr(w, 409, err.Error())
			return
		}
		jsonOK(w, map[string]any{"ok": true, "version": v})
	}))
	mux.HandleFunc("/api/maj/verifier", protege(func(w http.ResponseWriter, r *http.Request) {
		verifierMaj()
		jsonOK(w, map[string]any{"ok": true, "maj": etatMaj()})
	}))
}

func removeQuiet(p string) {
	c := filepath.Clean(p)
	if p != "" && (strings.HasPrefix(c, filepath.Clean(dossierAppli())) || strings.HasPrefix(c, filepath.Clean(dossierJournaux()))) {
		_ = os.Remove(p)
	}
}
