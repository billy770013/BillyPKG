package main

// 1.5 : « Envoyer sur la PS5 » — envoie un pkg PS5 par le réseau sur une PS5
// débloquée (etaHEN), sans clé USB.
//
// Ça ne marche PAS comme la PS4. Sur PS4, on pousse le fichier en FTP et
// l'utilisateur lance le Package Installer. Sur PS5, le DPI d'etaHEN écoute en
// TCP sur le port 9090 : on lui envoie {"url":"http://…"} et c'est LA CONSOLE
// qui télécharge le paquet elle-même, puis l'installe.
//
// Donc BillyPKG fait le serveur : il publie le pkg en HTTP sur le réseau local
// (sur un port libre, avec un jeton dans l'adresse pour que rien d'autre ne
// soit accessible), donne l'adresse à la PS5, et suit l'avancement en comptant
// les octets que la console télécharge.
//
// Sur la PS5, avant : etaHEN chargé, et le DPI activé dans
// /data/etaHEN/config.ini (DPI=1). Le port 1337 (FTP d'etaHEN) n'est pas
// utilisé ici : déposer un fichier ne l'installe pas.

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// portDPI : le port du Direct PKG Installer d'etaHEN.
const portDPI = 9090

// attenteDebut : temps laissé à la console avant qu'elle commence à télécharger.
const attenteDebut = 3 * time.Minute

// attenteSansProgres : si plus un octet ne passe pendant ce temps, on abandonne.
const attenteSansProgres = 3 * time.Minute

// ---------- état de l'envoi ----------

type EnvoiPS5 struct {
	EnCours bool    `json:"enCours"`
	Fichier string  `json:"fichier"`
	Envoye  int64   `json:"envoye"`
	Total   int64   `json:"total"`
	Vitesse float64 `json:"vitesse"` // octets/s
	Fini    bool    `json:"fini"`
	Erreur  string  `json:"erreur"`
	debut   time.Time
	annuler context.CancelFunc
}

var (
	muEnvoi5 sync.Mutex
	envoi5   EnvoiPS5
)

func adressePS5() (string, error) {
	muConfig.Lock()
	ip, port := strings.TrimSpace(config.PS5IP), config.PS5Port
	muConfig.Unlock()
	if port <= 0 {
		port = portDPI
	}
	if net.ParseIP(ip) == nil {
		return "", fmt.Errorf("indique d'abord l'adresse IP de la PS5 (Réglages → Réseau → Afficher l'état de la connexion)")
	}
	return net.JoinHostPort(ip, strconv.Itoa(port)), nil
}

func erreurPS5Fr(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "refused") || strings.Contains(s, "actively refused"):
		return "La PS5 répond mais l'installateur est fermé. Dans /data/etaHEN/config.ini, mets DPI=1, puis relance etaHEN."
	case strings.Contains(s, "timeout") || strings.Contains(s, "i/o timeout") || strings.Contains(s, "no route"):
		return "PS5 introuvable sur le réseau. Vérifie qu'elle est allumée, débloquée (etaHEN chargé) et que l'adresse IP est la bonne."
	}
	return s
}

func estPkgPS5(chemin string) bool {
	if info := analyserEtGarder(chemin); info != nil && info.Type == TypePS5 && !info.EstDossier {
		return true
	}
	f, err := os.Open(chemin)
	if err != nil {
		return false
	}
	defer f.Close()
	var b [4]byte
	if _, err := io.ReadFull(f, b[:]); err != nil {
		return false
	}
	return b == [4]byte{0x7F, 'F', 'I', 'H'}
}

// ---------- l'adresse du PC vue par la PS5 ----------

// ipLocalePour : l'adresse du PC sur le bon réseau pour joindre la console.
// Un Dial UDP n'envoie aucun paquet : il demande juste sa route au système.
func ipLocalePour(ipConsole string) (string, error) {
	c, err := net.Dial("udp", net.JoinHostPort(ipConsole, "9"))
	if err != nil {
		return "", fmt.Errorf("aucune route vers la PS5 : %v", err)
	}
	defer c.Close()
	a, ok := c.LocalAddr().(*net.UDPAddr)
	if !ok || a.IP == nil {
		return "", errors.New("adresse locale introuvable")
	}
	return a.IP.String(), nil
}

// ---------- le serveur qui publie le pkg ----------

type compteurHTTP struct {
	http.ResponseWriter
	envoye *int64
	mu     *sync.Mutex
}

func (c compteurHTTP) Write(p []byte) (int, error) {
	n, err := c.ResponseWriter.Write(p)
	if n > 0 {
		c.mu.Lock()
		*c.envoye += int64(n)
		c.mu.Unlock()
	}
	return n, err
}

type serveurPkg struct {
	srv    *http.Server
	url    string
	fermer func()
}

// publierPkg : ouvre un serveur HTTP sur le réseau local qui ne sert QUE ce
// fichier, à une adresse imprévisible. demarre reçoit un signal au premier octet.
func publierPkg(chemin, ipLocale string, envoye *int64, mu *sync.Mutex, demarre chan<- struct{}) (*serveurPkg, error) {
	st, err := os.Stat(chemin)
	if err != nil {
		return nil, fmt.Errorf("impossible de lire le fichier : %v", err)
	}
	var brut [16]byte
	if _, err := rand.Read(brut[:]); err != nil {
		return nil, err
	}
	jeton := hex.EncodeToString(brut[:])
	nom := nomPS4Sur(st.Name()) // même nettoyage que pour la PS4

	ecoute, err := net.Listen("tcp", ":0")
	if err != nil {
		return nil, fmt.Errorf("impossible d'ouvrir un port sur le PC : %v", err)
	}
	port := ecoute.Addr().(*net.TCPAddr).Port

	chemain := "/" + jeton + "/" + nom
	var unFois sync.Once
	mux := http.NewServeMux()
	mux.HandleFunc(chemain, func(w http.ResponseWriter, r *http.Request) {
		unFois.Do(func() {
			if demarre != nil {
				close(demarre)
			}
		})
		f, err := os.Open(chemin)
		if err != nil {
			http.Error(w, "fichier illisible", 500)
			return
		}
		defer f.Close()
		w.Header().Set("Content-Type", "application/octet-stream")
		http.ServeContent(compteurHTTP{w, envoye, mu}, r, nom, st.ModTime(), f)
	})

	srv := &http.Server{Handler: mux}
	go srv.Serve(ecoute)
	s := &serveurPkg{
		srv: srv,
		url: "http://" + net.JoinHostPort(ipLocale, strconv.Itoa(port)) + chemain,
	}
	s.fermer = func() {
		ctx, stop := context.WithTimeout(context.Background(), 3*time.Second)
		defer stop()
		srv.Shutdown(ctx)
		ecoute.Close()
	}
	return s, nil
}

// ---------- la commande d'installation ----------

// dpiInstaller : ouvre le TCP vers etaHEN, envoie {"url":…}, lit {"res":"0"}.
// etaHEN ferme la connexion après sa réponse.
func dpiInstaller(ctx context.Context, adr, url string) error {
	var d net.Dialer
	c, err := d.DialContext(ctx, "tcp", adr)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(60 * time.Second))
	corps, err := json.Marshal(map[string]string{"url": url})
	if err != nil {
		return err
	}
	if _, err := c.Write(corps); err != nil {
		return fmt.Errorf("la PS5 a coupé pendant l'envoi de la commande : %v", err)
	}
	brut, err := io.ReadAll(io.LimitReader(c, 8192))
	if err != nil && len(brut) == 0 {
		return fmt.Errorf("pas de réponse de l'installateur : %v", err)
	}
	txt := strings.TrimSpace(string(brut))
	if txt == "" {
		return errors.New("l'installateur de la PS5 n'a rien répondu")
	}
	var rep map[string]any
	if err := json.Unmarshal([]byte(txt), &rep); err != nil {
		return fmt.Errorf("réponse incomprise de la PS5 : %s", court2(txt, 120))
	}
	res, ok := rep["res"]
	if !ok {
		return fmt.Errorf("réponse sans résultat : %s", court2(txt, 120))
	}
	if r := strings.TrimSpace(fmt.Sprint(res)); r != "0" {
		return fmt.Errorf("l'installateur de la PS5 a refusé (code %s)", r)
	}
	return nil
}

func court2(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		return s[:n] + "…"
	}
	return s
}

// ---------- l'envoi complet ----------

func envoyerPS5(ctx context.Context, adr, chemin string, envoye *int64, mu *sync.Mutex, total int64) error {
	hote, _, err := net.SplitHostPort(adr)
	if err != nil {
		return err
	}
	ipLocale, err := ipLocalePour(hote)
	if err != nil {
		return err
	}
	demarre := make(chan struct{})
	s, err := publierPkg(chemin, ipLocale, envoye, mu, demarre)
	if err != nil {
		return err
	}
	defer s.fermer()

	if err := dpiInstaller(ctx, adr, s.url); err != nil {
		return err
	}

	// On attend que la console commence, puis qu'elle finisse.
	select {
	case <-demarre:
	case <-ctx.Done():
		return errEnvoi5Annule
	case <-time.After(attenteDebut):
		return errors.New("la PS5 a accepté la commande mais n'a jamais commencé à télécharger. Vérifie que le pare-feu de Windows ne bloque pas BillyPKG sur le réseau privé.")
	}

	dernier, immobileDepuis := int64(0), time.Now()
	for {
		mu.Lock()
		fait := *envoye
		mu.Unlock()
		if fait >= total && total > 0 {
			return nil
		}
		if fait != dernier {
			dernier, immobileDepuis = fait, time.Now()
		} else if time.Since(immobileDepuis) > attenteSansProgres {
			return fmt.Errorf("le téléchargement s'est arrêté à %d octets sur %d", fait, total)
		}
		select {
		case <-ctx.Done():
			return errEnvoi5Annule
		case <-time.After(500 * time.Millisecond):
		}
	}
}

var errEnvoi5Annule = errors.New("envoi annulé")

// ---------- les routes ----------

func routesPS5(mux *http.ServeMux) {
	mux.HandleFunc("/api/ps5/reglage", protege(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			var q struct {
				IP   string
				Port int
			}
			if lireCorps(r, &q) != nil {
				jsonErr(w, 400, "requête invalide")
				return
			}
			q.IP = strings.TrimSpace(q.IP)
			if q.IP != "" && net.ParseIP(q.IP) == nil {
				jsonErr(w, 400, "adresse IP invalide (exemple : 192.168.1.80)")
				return
			}
			if q.Port <= 0 || q.Port > 65535 {
				q.Port = portDPI
			}
			muConfig.Lock()
			config.PS5IP, config.PS5Port = q.IP, q.Port
			muConfig.Unlock()
			sauverConfig()
		}
		muConfig.Lock()
		ip, port := config.PS5IP, config.PS5Port
		muConfig.Unlock()
		if port <= 0 {
			port = portDPI
		}
		jsonOK(w, map[string]any{"ok": true, "ip": ip, "port": port})
	}))
	mux.HandleFunc("/api/ps5/tester", protege(func(w http.ResponseWriter, r *http.Request) {
		adr, err := adressePS5()
		if err != nil {
			jsonOK(w, map[string]any{"ok": false, "erreur": err.Error()})
			return
		}
		ctx, stop := context.WithTimeout(r.Context(), 15*time.Second)
		defer stop()
		var d net.Dialer
		c, err := d.DialContext(ctx, "tcp", adr)
		if err != nil {
			jsonOK(w, map[string]any{"ok": false, "erreur": erreurPS5Fr(err)})
			return
		}
		c.Close() // on ouvre et on referme : rien n'est installé
		hote, _, _ := net.SplitHostPort(adr)
		ipLocale, err := ipLocalePour(hote)
		if err != nil {
			jsonOK(w, map[string]any{"ok": false, "erreur": err.Error()})
			return
		}
		jsonOK(w, map[string]any{"ok": true, "ipPC": ipLocale})
	}))
	mux.HandleFunc("/api/ps5/envoyer", protege(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Chemin string }
		if lireCorps(r, &q) != nil || strings.TrimSpace(q.Chemin) == "" {
			jsonErr(w, 400, "chemin manquant")
			return
		}
		chemin := filepath.Clean(strings.Trim(strings.TrimSpace(q.Chemin), `"`))
		st, err := os.Stat(chemin)
		if err != nil || st.IsDir() {
			jsonErr(w, 400, "fichier introuvable")
			return
		}
		if !estPkgPS5(chemin) {
			jsonErr(w, 400, "Seuls les pkg PS5 s'envoient sur la PS5.")
			return
		}
		if t := travailCopie(); t != nil && t.Etat == "en_cours" {
			jsonErr(w, 409, "Une extraction est en cours : attends qu'elle finisse.")
			return
		}
		adr, err := adressePS5()
		if err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		muEnvoi5.Lock()
		if envoi5.EnCours {
			muEnvoi5.Unlock()
			jsonErr(w, 409, "Un envoi est déjà en cours.")
			return
		}
		ctx, annuler := context.WithCancel(context.Background())
		envoi5 = EnvoiPS5{EnCours: true, Fichier: st.Name(), Total: st.Size(), debut: time.Now(), annuler: annuler}
		muEnvoi5.Unlock()
		go func() {
			err := envoyerPS5(ctx, adr, chemin, &envoi5.Envoye, &muEnvoi5, st.Size())
			muEnvoi5.Lock()
			envoi5.EnCours = false
			if err != nil {
				if errors.Is(err, errEnvoi5Annule) || ctx.Err() != nil {
					envoi5.Erreur = "Envoi annulé."
				} else {
					envoi5.Erreur = erreurPS5Fr(err)
				}
			} else {
				envoi5.Fini = true
			}
			muEnvoi5.Unlock()
			annuler()
		}()
		jsonOK(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/ps5/etat", protege(func(w http.ResponseWriter, r *http.Request) {
		muEnvoi5.Lock()
		e := envoi5
		if d := time.Since(e.debut).Seconds(); e.EnCours && d > 0.5 {
			e.Vitesse = float64(e.Envoye) / d
		} else if !e.debut.IsZero() && e.Fini {
			e.Vitesse = 0
		}
		muEnvoi5.Unlock()
		b, _ := json.Marshal(e)
		var m map[string]any
		json.Unmarshal(b, &m)
		m["ok"] = true
		jsonOK(w, m)
	}))
	mux.HandleFunc("/api/ps5/annuler", protege(func(w http.ResponseWriter, r *http.Request) {
		muEnvoi5.Lock()
		if envoi5.EnCours && envoi5.annuler != nil {
			envoi5.annuler()
		}
		muEnvoi5.Unlock()
		jsonOK(w, map[string]any{"ok": true})
	}))
}
