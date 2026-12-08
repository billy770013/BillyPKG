// BillyPKG — ouvre, analyse et extrait les paquets PS4 et PS5, puis les lance dans l'émulateur.
// Une seule fenêtre (Edge en mode appli) servie en local sur 127.0.0.1 ; rien n'est accessible depuis le réseau.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	version = "1.5"
	port    = 47931
)

//go:embed web
var webFS embed.FS

var (
	jeton            string
	muConfig         sync.Mutex
	config           Config
	muCache          sync.Mutex
	analyses         = map[string]*Info{} // dernières analyses (pour l'icône et l'extraction)
	muVie            sync.Mutex
	dernierBattement = time.Now()
	attente          string // fichier reçu par un second lancement (glissé sur l'icône)
	ecouteur         net.Listener
)

type Fenetre struct {
	X int `json:"x"`
	Y int `json:"y"`
	W int `json:"w"`
	H int `json:"h"`
}

type Historique struct {
	ID         string `json:"id"`
	Date       int64  `json:"date"`
	Type       string `json:"type"`
	Titre      string `json:"titre"`
	TitleID    string `json:"titleId"`
	Source     string `json:"source"`
	Sortie     string `json:"sortie"`
	DossierJeu string `json:"dossierJeu"`
	Emulateur  string `json:"emulateur"`
	Etat       string `json:"etat"`
	Duree      int64  `json:"duree"`
	Taille     int64  `json:"taille"`
	Message    string `json:"message"`
}

type Config struct {
	Fenetre        Fenetre      `json:"fenetre"`
	DernierDossier string       `json:"dernierDossier"`
	DernierSortie  string       `json:"dernierSortie"`
	Historique     []Historique `json:"historique"`

	// 1.1 : émulateurs, bibliothèque, réglages par jeu, parties
	EmuMajManuelle bool              `json:"emuMajManuelle"` // false = mises à jour automatiques des émulateurs
	ShadTest       bool              `json:"shadTest"`       // 1.1-1.2 : « versions de test » (= canal nightly si ShadCanal est vide)
	ShadCanal      string            `json:"shadCanal"`      // 1.3 : stable · nightly · perso
	Profils        map[string]Profil `json:"profils"`        // réglages propres à un jeu (par identifiant)
	ProfilCommun   *Profil           `json:"profilCommun"`   // réglages de tous les autres jeux
	ShadFichiers   map[string]string `json:"shadFichiers"`   // custom_configs écrits par BillyPKG : cree / fusionne
	BiblioDossiers []string          `json:"biblioDossiers"` // dossiers où chercher des jeux
	BiblioJeux     []string          `json:"biblioJeux"`     // jeux ajoutés un par un
	BiblioMasques  []string          `json:"biblioMasques"`  // jeux retirés de la bibliothèque
	Parties        []Partie          `json:"parties"`        // 25 dernières parties

	// 1.2 : RPCS3
	RPCS3Fichiers map[string]string `json:"rpcs3Fichiers"` // custom_configs écrits par BillyPKG : cree / fusionne

	// 1.3 : Switch (Eden)
	EdenDossier string `json:"edenDossier"` // dossier d'Eden choisi par l'utilisateur ("" = recherche automatique)

	// 1.4 : envoi sur une PS4 débloquée (FTP de GoldHEN)
	PS4IP   string `json:"ps4IP"`
	PS4Port int    `json:"ps4Port"` // 0 = 2121

	// 1.5 : envoi sur une PS5 débloquée (installateur DPI d'etaHEN)
	PS5IP   string `json:"ps5IP"`
	PS5Port int    `json:"ps5Port"` // 0 = 9090
}

func cheminConfig() string { return filepath.Join(dossierAppli(), "config.json") }

func chargerConfig() {
	muConfig.Lock()
	defer muConfig.Unlock()
	config = Config{Fenetre: Fenetre{X: -1, Y: -1, W: 1180, H: 800}}
	if b, err := os.ReadFile(cheminConfig()); err == nil {
		json.Unmarshal(b, &config)
	}
	if config.Fenetre.W < 900 || config.Fenetre.H < 620 {
		config.Fenetre.W, config.Fenetre.H = 1180, 800
	}
}

func sauverConfig() {
	muConfig.Lock()
	b, _ := json.MarshalIndent(config, "", "  ")
	muConfig.Unlock()
	os.MkdirAll(dossierAppli(), 0o755)
	tmp := cheminConfig() + ".tmp"
	if os.WriteFile(tmp, b, 0o644) == nil {
		os.Rename(tmp, cheminConfig())
	}
}

func ajouterHistorique(t Travail) {
	muConfig.Lock()
	h := Historique{ID: t.ID, Date: t.Fin, Type: t.Type, Titre: t.Titre, TitleID: t.TitleID, Source: t.Source,
		Sortie: t.Sortie, DossierJeu: t.DossierJeu, Emulateur: t.Emulateur, Etat: t.Etat, Duree: t.Fin - t.Debut,
		Taille: t.Fait, Message: t.Message}
	config.Historique = append([]Historique{h}, config.Historique...)
	if len(config.Historique) > 40 {
		config.Historique = config.Historique[:40]
	}
	muConfig.Unlock()
	sauverConfig()
}

func logf(format string, a ...any) {
	l := time.Now().Format("2006-01-02 15:04:05  ") + fmt.Sprintf(format, a...)
	os.MkdirAll(dossierAppli(), 0o755)
	if f, err := os.OpenFile(filepath.Join(dossierAppli(), "journal.txt"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644); err == nil {
		fmt.Fprintln(f, l)
		f.Close()
	}
}

// ---------- outils HTTP ----------

func jsonOK(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	json.NewEncoder(w).Encode(v)
}

func jsonErr(w http.ResponseWriter, code int, msg string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(map[string]any{"ok": false, "erreur": msg})
}

func lireCorps(r *http.Request, v any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v)
}

// protege : refuse tout appel sans le jeton de session (une autre page web ne peut rien piloter).
func protege(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Jeton") != jeton && r.URL.Query().Get("t") != jeton {
			jsonErr(w, 403, "accès refusé")
			return
		}
		h(w, r)
	}
}

func analyserEtGarder(chemin string) *Info {
	info := analyserFichier(chemin)
	muCache.Lock()
	analyses[chemin] = info
	muCache.Unlock()
	if d := filepath.Dir(chemin); d != "" {
		muConfig.Lock()
		config.DernierDossier = d
		muConfig.Unlock()
		sauverConfig()
	}
	return info
}

func infoGardee(chemin string) *Info {
	muCache.Lock()
	defer muCache.Unlock()
	return analyses[chemin]
}

// retrouver : un fichier glissé dans la fenêtre n'arrive qu'avec son nom et sa taille ; on le cherche
// dans les dossiers habituels (Téléchargements, Bureau, dernier dossier, racines des disques).
func retrouver(nom string, taille int64) string {
	u := os.Getenv("USERPROFILE")
	muConfig.Lock()
	dernier := config.DernierDossier
	muConfig.Unlock()
	var dirs []string
	for _, d := range []string{dernier, filepath.Join(u, "Downloads"), filepath.Join(u, "Desktop"), filepath.Join(u, "Documents"),
		filepath.Join(u, "Videos"), u} {
		if d != "" {
			dirs = append(dirs, d)
		}
	}
	dirs = append(dirs, lecteurs()...)
	ctx, stop := context.WithTimeout(context.Background(), 6*time.Second)
	defer stop()
	vus := map[string]bool{}
	for _, racine := range dirs {
		if vus[racine] {
			continue
		}
		vus[racine] = true
		trouve := ""
		profondeurBase := strings.Count(filepath.Clean(racine), string(os.PathSeparator))
		filepath.WalkDir(racine, func(p string, d fs.DirEntry, err error) error {
			if ctx.Err() != nil || trouve != "" {
				return filepath.SkipAll
			}
			if err != nil {
				return nil
			}
			if d.IsDir() {
				n := d.Name()
				if strings.HasPrefix(n, ".") || strings.EqualFold(n, "Windows") || strings.EqualFold(n, "AppData") ||
					strings.EqualFold(n, "Program Files") || strings.EqualFold(n, "Program Files (x86)") || strings.EqualFold(n, "$Recycle.Bin") {
					return filepath.SkipDir
				}
				if strings.Count(p, string(os.PathSeparator))-profondeurBase > 3 {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.EqualFold(d.Name(), nom) {
				if i, e := d.Info(); e == nil && (taille <= 0 || i.Size() == taille) {
					trouve = p
					return filepath.SkipAll
				}
			}
			return nil
		})
		if trouve != "" {
			return trouve
		}
	}
	return ""
}

// ---------- serveur ----------

func serveur(ln net.Listener) {
	mux := http.NewServeMux()
	sous, _ := fs.Sub(webFS, "web")
	mux.Handle("/", http.FileServer(http.FS(sous)))

	// second lancement (fichier glissé sur l'icône) : sans jeton, mais seulement depuis la machine elle-même
	mux.HandleFunc("/instance", func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.RemoteAddr, "127.0.0.1:") || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var q struct{ Chemin string }
		json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&q)
		muVie.Lock()
		if q.Chemin != "" {
			attente = q.Chemin
		}
		ouverte := time.Since(dernierBattement) < 10*time.Second
		muVie.Unlock()
		if !ouverte {
			ouvrirMaFenetre()
		}
		w.WriteHeader(204)
	})
	mux.HandleFunc("/api/etat", protege(func(w http.ResponseWriter, r *http.Request) {
		rafraichirOutils()
		muVie.Lock()
		dernierBattement = time.Now()
		a := attente
		attente = ""
		muVie.Unlock()
		muConfig.Lock()
		f := config.Fenetre
		muConfig.Unlock()
		muConfig.Lock()
		majAuto, shadTest := !config.EmuMajManuelle, config.ShadTest
		muConfig.Unlock()
		shadCanal := canalShad()
		jsonOK(w, map[string]any{"version": version, "outils": outils, "emulateurs": emulateurs(), "composants": copieComposants(),
			"travail": travailCopie(), "attente": a, "fenetre": f, "maj": etatMaj(), "partie": partieCopie(),
			"majAuto": majAuto, "shadTest": shadTest, "shadCanal": shadCanal})
	}))
	mux.HandleFunc("/api/battement", protege(func(w http.ResponseWriter, r *http.Request) {
		muVie.Lock()
		dernierBattement = time.Now()
		a := attente
		attente = ""
		muVie.Unlock()
		jsonOK(w, map[string]any{"ok": true, "attente": a, "travail": travailCopie(), "partie": partieCopie(), "version": version})
	}))
	mux.HandleFunc("/api/fenetre", protege(func(w http.ResponseWriter, r *http.Request) {
		var f Fenetre
		if lireCorps(r, &f) == nil && f.W >= 600 && f.H >= 400 && f.W < 10000 && f.H < 10000 {
			muConfig.Lock()
			config.Fenetre = f
			muConfig.Unlock()
			sauverConfig()
		}
		jsonOK(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/choisir-fichier", protege(func(w http.ResponseWriter, r *http.Request) {
		muConfig.Lock()
		d := config.DernierDossier
		muConfig.Unlock()
		if d == "" || !existe(d) {
			d = filepath.Join(os.Getenv("USERPROFILE"), "Downloads")
		}
		p, err := choisirFichier(d)
		if err != nil {
			jsonErr(w, 500, "la fenêtre de choix n'a pas pu s'ouvrir")
			return
		}
		jsonOK(w, map[string]any{"ok": true, "chemin": p})
	}))
	mux.HandleFunc("/api/choisir-dossier", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Depart, Titre string }
		lireCorps(r, &q)
		if q.Depart == "" || !existe(q.Depart) {
			muConfig.Lock()
			q.Depart = config.DernierSortie
			muConfig.Unlock()
		}
		if q.Titre == "" {
			q.Titre = "Choisis un dossier"
		}
		p, err := choisirDossier(parentExistant(q.Depart), q.Titre)
		if err != nil {
			jsonErr(w, 500, "la fenêtre de choix n'a pas pu s'ouvrir")
			return
		}
		jsonOK(w, map[string]any{"ok": true, "chemin": p})
	}))
	mux.HandleFunc("/api/retrouver", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Nom     string
			Taille  int64
			Dossier bool
		}
		if lireCorps(r, &q) != nil || q.Nom == "" {
			jsonErr(w, 400, "requête invalide")
			return
		}
		if q.Dossier {
			jsonOK(w, map[string]any{"ok": true, "chemin": retrouverDossier(q.Nom)})
			return
		}
		jsonOK(w, map[string]any{"ok": true, "chemin": retrouver(q.Nom, q.Taille)})
	}))
	mux.HandleFunc("/api/analyser", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Chemin string }
		if lireCorps(r, &q) != nil || strings.TrimSpace(q.Chemin) == "" {
			jsonErr(w, 400, "chemin manquant")
			return
		}
		chemin := filepath.Clean(strings.Trim(strings.TrimSpace(q.Chemin), `"`))
		info := analyserEtGarder(chemin)
		sortie := ""
		if info.Extractible {
			sortie = dossierSortieParDefaut(chemin)
		}
		var libre int64 = -1
		if sortie != "" {
			if l, err := placeLibre(parentExistant(sortie)); err == nil {
				libre = l
			}
		}
		jsonOK(w, map[string]any{"ok": true, "info": info, "sortie": sortie, "libre": libre,
			"besoin": placeNecessaire(info, false), "besoinRapide": placeNecessaire(info, true)})
	}))
	mux.HandleFunc("/api/place", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Dossier string }
		lireCorps(r, &q)
		l, err := placeLibre(parentExistant(q.Dossier))
		if err != nil {
			l = -1
		}
		jsonOK(w, map[string]any{"ok": true, "libre": l})
	}))
	mux.HandleFunc("/api/liste", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Chemin string }
		lireCorps(r, &q)
		info := infoGardee(q.Chemin)
		if info == nil {
			info = analyserEtGarder(q.Chemin)
		}
		var l Liste
		switch {
		case info.EstDossier && info.EbootDir != "":
			l = listeDossier(info.EbootDir, 20000)
		case info.Type == TypePS5 && info.Extractible:
			exe, err := outilPret("ps5")
			if err != nil {
				jsonErr(w, 500, err.Error())
				return
			}
			ctx, stop := context.WithTimeout(r.Context(), 5*time.Minute)
			defer stop()
			var out, errb bytes.Buffer
			c := cache(exec.CommandContext(ctx, exe, info.Chemin, "--list"))
			c.Stdout, c.Stderr = &out, &errb
			if err := c.Run(); err != nil {
				jsonOK(w, map[string]any{"ok": false, "erreur": traduireErreur(errb.String(), err), "detail": strings.TrimSpace(errb.String())})
				return
			}
			l = lireListe(out.String())
			if l.Total > 0 {
				muCache.Lock()
				info.TailleJeu, info.NbFichiers = l.Total, len(l.Fichiers)
				muCache.Unlock()
			}
		case info.Type == TypePS4:
			jsonOK(w, map[string]any{"ok": false, "erreur": "La liste détaillée d'un pkg PS4 apparaît après l'extraction."})
			return
		default:
			jsonOK(w, map[string]any{"ok": false, "erreur": "Pas de liste pour ce fichier."})
			return
		}
		jsonOK(w, map[string]any{"ok": true, "liste": l, "info": info, "besoin": placeNecessaire(info, false)})
	}))
	mux.HandleFunc("/api/icone", protege(func(w http.ResponseWriter, r *http.Request) {
		info := infoGardee(r.URL.Query().Get("chemin"))
		if info == nil || len(info.icone) == 0 {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "max-age=3600")
		w.Write(info.icone)
	}))
	mux.HandleFunc("/api/extraire", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Chemin, Sortie string
			Rapide         bool
		}
		if lireCorps(r, &q) != nil || q.Chemin == "" || q.Sortie == "" {
			jsonErr(w, 400, "requête invalide")
			return
		}
		info := analyserEtGarder(q.Chemin) // ré-analyse : le fichier a pu changer depuis
		if old := infoGardee(q.Chemin); old != nil && old.TailleJeu > 0 {
			info.TailleJeu = old.TailleJeu
		}
		if err := demarrerExtraction(info, q.Sortie, q.Rapide); err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		muConfig.Lock()
		config.DernierSortie = filepath.Dir(q.Sortie)
		muConfig.Unlock()
		sauverConfig()
		jsonOK(w, map[string]any{"ok": true, "travail": travailCopie()})
	}))
	mux.HandleFunc("/api/travail", protege(func(w http.ResponseWriter, r *http.Request) {
		jsonOK(w, map[string]any{"ok": true, "travail": travailCopie()})
	}))
	mux.HandleFunc("/api/annuler", protege(func(w http.ResponseWriter, r *http.Request) {
		if err := annulerExtraction(); err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		jsonOK(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/supprimer-partiel", protege(func(w http.ResponseWriter, r *http.Request) {
		if err := supprimerPartiel(); err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		jsonOK(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/ouvrir", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Chemin       string
			Selectionner bool
		}
		lireCorps(r, &q)
		if q.Chemin == "" || !existe(q.Chemin) {
			jsonErr(w, 400, "ce dossier n'existe plus")
			return
		}
		if st, err := os.Stat(q.Chemin); err == nil && !st.IsDir() {
			q.Selectionner = true // un fichier (image .iso, jeu Switch) : on le montre dans son dossier, on ne l'ouvre pas
		}
		ouvrirExplorateur(q.Chemin, q.Selectionner)
		jsonOK(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/lancer", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct {
			Emulateur, Dossier string
			Lanceur            bool
		}
		lireCorps(r, &q)
		if q.Lanceur {
			if err := ouvrirLanceur(q.Emulateur, q.Dossier); err != nil {
				jsonErr(w, 400, err.Error())
				return
			}
			jsonOK(w, map[string]any{"ok": true})
			return
		}
		p, err := lancerPartie(q.Emulateur, q.Dossier)
		if err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		jsonOK(w, map[string]any{"ok": true, "partie": p})
	}))
	mux.HandleFunc("/api/historique", protege(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var q struct{ Effacer string }
			lireCorps(r, &q)
			muConfig.Lock()
			var garde []Historique
			for _, h := range config.Historique {
				if q.Effacer != "*" && h.ID != q.Effacer {
					garde = append(garde, h)
				}
			}
			config.Historique = garde
			muConfig.Unlock()
			sauverConfig()
		}
		muConfig.Lock()
		h := append([]Historique(nil), config.Historique...)
		muConfig.Unlock()
		type ligne struct {
			Historique
			Existe bool `json:"existe"`
		}
		out := []ligne{}
		for _, x := range h {
			out = append(out, ligne{x, x.Sortie != "" && existe(x.Sortie)})
		}
		sort.SliceStable(out, func(a, b int) bool { return out[a].Date > out[b].Date })
		jsonOK(w, map[string]any{"ok": true, "historique": out})
	}))
	mux.HandleFunc("/api/outils/installer", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ ID string }
		lireCorps(r, &q)
		o := outilParID(q.ID)
		if o == nil {
			jsonErr(w, 400, "outil inconnu")
			return
		}
		go installerOutil(o)
		jsonOK(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/outils/ouvrir", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ ID string }
		lireCorps(r, &q)
		if o := outilParID(q.ID); o != nil && o.Installe {
			ouvrirExplorateur(o.Chemin, true)
		} else if e := emulateurParID(q.ID); e != nil && e.Installe {
			ouvrirExplorateur(e.Chemin, true)
		} else if c := composantParID(q.ID); c != nil {
			ouvrirExplorateur(dossierEmulateur(c.Emulateur), false)
		}
		jsonOK(w, map[string]any{"ok": true})
	}))

	routes11(mux)
	routesPS4(mux)
	routesPS5(mux)
	http.Serve(ln, mux)
}

// surveillerVie : quitte quand la fenêtre est fermée (plus de battement) et qu'aucune extraction ne tourne.
func surveillerVie() {
	for {
		time.Sleep(5 * time.Second)
		muVie.Lock()
		silence := time.Since(dernierBattement)
		muVie.Unlock()
		if silence > 25*time.Second && !enCours() && !partieEnCours() && !majEmuOccupe() {
			logf("fenêtre fermée : arrêt")
			os.Exit(0)
		}
	}
}

func ouvrirMaFenetre() {
	muConfig.Lock()
	f := config.Fenetre
	muConfig.Unlock()
	ouvrirFenetre(fmt.Sprintf("http://127.0.0.1:%d/?t=%s", port, jeton), f.X, f.Y, f.W, f.H)
}

func main() {
	fichier, apresMaj, jetonGarde := "", false, ""
	for _, a := range os.Args[1:] {
		switch {
		case a == "--apres-maj":
			apresMaj = true
		case strings.HasPrefix(a, "--jeton="):
			jetonGarde = strings.TrimPrefix(a, "--jeton=")
		case !strings.HasPrefix(a, "--"):
			fichier = a
		}
	}
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	for k := 0; err != nil && apresMaj && k < 60; k++ { // après une mise à jour : l'ancienne version libère le port
		time.Sleep(250 * time.Millisecond)
		ln, err = net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	}
	if err != nil {
		// déjà ouvert : on lui passe le fichier et on lui demande de se montrer
		b, _ := json.Marshal(map[string]string{"chemin": fichier})
		c := &http.Client{Timeout: 3 * time.Second}
		c.Post(fmt.Sprintf("http://127.0.0.1:%d/instance", port), "application/json", bytes.NewReader(b))
		return
	}
	chargerConfig()
	go reprendreHistorique()
	rb := make([]byte, 16)
	rand.Read(rb)
	jeton = hex.EncodeToString(rb)
	if j := os.Getenv("BILLYPKG_JETON_TEST"); j != "" { // essais automatiques seulement
		jeton = j
	}
	if apresMaj && len(jetonGarde) == 32 { // la fenêtre déjà ouverte garde sa session
		jeton = jetonGarde
	}
	ecouteur = ln
	logf("BillyPKG %s démarré", version)
	rafraichirOutils()
	if fichier != "" {
		attente = fichier
	}
	go serveur(ln)
	go nettoyerAncienne()
	if os.Getenv("BILLYPKG_SANS_MAJ") == "" {
		go boucleMaj()
		go boucleEmulateurs()
	}
	if os.Getenv("BILLYPKG_SANS_FENETRE") == "" && !apresMaj { // essais automatiques seulement
		ouvrirMaFenetre()
	}
	if apresMaj {
		logf("BillyPKG %s : mise à jour terminée, la fenêtre se reconnecte", version)
	}
	surveillerVie()
}
