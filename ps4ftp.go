package main

// 1.4 : « Envoyer sur la PS4 » — envoie un pkg PS4 par le réseau sur une PS4
// débloquée (serveur FTP de GoldHEN, port 2121, anonyme), toujours dans /data/pkg.
// Sur la PS4 : Debug Settings → Package Installer, Package source sur ALL.

import (
	"bufio"
	"context"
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

// dossierPS4 : le SEUL dossier où BillyPKG écrit sur la console.
const dossierPS4 = "/data/pkg"

// ---------- mini client FTP ----------

type ftpConn struct {
	c  net.Conn
	rd *bufio.Reader
}

func ftpOuvrir(ctx context.Context, adr string) (*ftpConn, error) {
	d := net.Dialer{Timeout: 6 * time.Second}
	c, err := d.DialContext(ctx, "tcp", adr)
	if err != nil {
		return nil, err
	}
	f := &ftpConn{c: c, rd: bufio.NewReader(c)}
	if code, msg, err := f.lire(); err != nil || code != 220 {
		c.Close()
		return nil, fmt.Errorf("accueil FTP inattendu : %d %s %v", code, msg, err)
	}
	if code, _, err := f.cmd("USER anonymous"); err != nil || (code != 230 && code != 331) {
		f.fermer()
		return nil, fmt.Errorf("connexion refusée (USER %d)", code)
	}
	if code, _, err := f.cmd("PASS anonymous@"); err != nil || (code != 230 && code != 202) {
		// certains serveurs n'ont pas besoin de PASS après un 230
		if code != 503 {
			f.fermer()
			return nil, fmt.Errorf("connexion refusée (PASS %d)", code)
		}
	}
	if code, _, err := f.cmd("TYPE I"); err != nil || code != 200 {
		f.fermer()
		return nil, fmt.Errorf("mode binaire refusé (%d)", code)
	}
	return f, nil
}

func (f *ftpConn) fermer() {
	f.c.SetDeadline(time.Now().Add(2 * time.Second))
	fmt.Fprintf(f.c, "QUIT\r\n")
	f.c.Close()
}

// lire : une réponse complète (gère les réponses sur plusieurs lignes « 123- … 123 »).
func (f *ftpConn) lire() (int, string, error) {
	f.c.SetReadDeadline(time.Now().Add(30 * time.Second))
	l, err := f.rd.ReadString('\n')
	if err != nil {
		return 0, "", err
	}
	l = strings.TrimRight(l, "\r\n")
	if len(l) < 3 {
		return 0, l, fmt.Errorf("réponse FTP illisible")
	}
	code, err := strconv.Atoi(l[:3])
	if err != nil {
		return 0, l, fmt.Errorf("réponse FTP illisible")
	}
	msg := l
	if len(l) > 3 && l[3] == '-' {
		fin := l[:3] + " "
		for {
			l2, err := f.rd.ReadString('\n')
			if err != nil {
				return 0, msg, err
			}
			l2 = strings.TrimRight(l2, "\r\n")
			msg += "\n" + l2
			if strings.HasPrefix(l2, fin) {
				break
			}
		}
	}
	return code, msg, nil
}

func (f *ftpConn) cmd(s string) (int, string, error) {
	f.c.SetWriteDeadline(time.Now().Add(15 * time.Second))
	if _, err := fmt.Fprintf(f.c, "%s\r\n", s); err != nil {
		return 0, "", err
	}
	return f.lire()
}

// pasv : ouvre la connexion de données (mode passif). L'hôte annoncé est ignoré au
// profit de celui de la connexion de contrôle (plus sûr derrière un routeur).
func (f *ftpConn) pasv(ctx context.Context) (net.Conn, error) {
	code, msg, err := f.cmd("PASV")
	if err != nil || code != 227 {
		return nil, fmt.Errorf("mode passif refusé (%d)", code)
	}
	a, b := strings.Index(msg, "("), strings.LastIndex(msg, ")")
	if a < 0 || b < a {
		return nil, fmt.Errorf("réponse PASV illisible")
	}
	p := strings.Split(msg[a+1:b], ",")
	if len(p) != 6 {
		return nil, fmt.Errorf("réponse PASV illisible")
	}
	p1, e1 := strconv.Atoi(strings.TrimSpace(p[4]))
	p2, e2 := strconv.Atoi(strings.TrimSpace(p[5]))
	if e1 != nil || e2 != nil {
		return nil, fmt.Errorf("réponse PASV illisible")
	}
	hote, _, _ := net.SplitHostPort(f.c.RemoteAddr().String())
	d := net.Dialer{Timeout: 6 * time.Second}
	return d.DialContext(ctx, "tcp", net.JoinHostPort(hote, strconv.Itoa(p1*256+p2)))
}

func (f *ftpConn) lister(ctx context.Context, dossier string) ([]string, error) {
	dc, err := f.pasv(ctx)
	if err != nil {
		return nil, err
	}
	defer dc.Close()
	if code, _, err := f.cmd("NLST " + dossier); err != nil || (code != 150 && code != 125) {
		return nil, fmt.Errorf("lecture du dossier refusée (%d)", code)
	}
	dc.SetReadDeadline(time.Now().Add(15 * time.Second))
	b, _ := io.ReadAll(dc)
	dc.Close()
	f.lire() // 226
	var noms []string
	for _, l := range strings.Split(string(b), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			noms = append(noms, l)
		}
	}
	return noms, nil
}

func (f *ftpConn) taille(chemin string) (int64, error) {
	code, msg, err := f.cmd("SIZE " + chemin)
	if err != nil || code != 213 {
		return -1, fmt.Errorf("taille illisible (%d)", code)
	}
	return strconv.ParseInt(strings.TrimSpace(msg[4:]), 10, 64)
}

// compteurEcriture : compte les octets envoyés et s'arrête si le contexte est annulé.
type compteurEcriture struct {
	w   io.Writer
	ctx context.Context
	n   *int64
	mu  *sync.Mutex
}

func (c compteurEcriture) Write(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	n, err := c.w.Write(p)
	c.mu.Lock()
	*c.n += int64(n)
	c.mu.Unlock()
	return n, err
}

// nomPS4Sur : le nom tel qu'il sera écrit sur la PS4 (pas de / ni de caractères de contrôle).
func nomPS4Sur(nom string) string {
	nom = filepath.Base(strings.ReplaceAll(nom, "\\", "/"))
	var b strings.Builder
	for _, r := range nom {
		if r < 32 || r == '/' || r == '\\' || r == 127 {
			b.WriteRune('_')
		} else {
			b.WriteRune(r)
		}
	}
	s := b.String()
	if s == "" || s == "." || s == ".." {
		s = "jeu.pkg"
	}
	return s
}

// envoyerFTP : envoie le fichier local dans dossierPS4 et vérifie la taille reçue.
func envoyerFTP(ctx context.Context, adr, local string, envoye *int64, mu *sync.Mutex) error {
	src, err := os.Open(local)
	if err != nil {
		return fmt.Errorf("impossible de lire le fichier : %v", err)
	}
	defer src.Close()
	st, err := src.Stat()
	if err != nil {
		return err
	}
	f, err := ftpOuvrir(ctx, adr)
	if err != nil {
		return err
	}
	defer f.fermer()
	f.cmd("MKD " + dossierPS4) // « existe déjà » : sans importance
	dest := dossierPS4 + "/" + nomPS4Sur(st.Name())
	dc, err := f.pasv(ctx)
	if err != nil {
		return err
	}
	if code, msg, err := f.cmd("STOR " + dest); err != nil || (code != 150 && code != 125) {
		dc.Close()
		return fmt.Errorf("la PS4 refuse le fichier (%d %s)", code, strings.TrimSpace(msg))
	}
	// la connexion de données suit le contexte (annulation = coupure immédiate)
	stop := context.AfterFunc(ctx, func() { dc.Close() })
	_, errCopie := io.CopyBuffer(compteurEcriture{dc, ctx, envoye, mu}, src, make([]byte, 1<<20))
	stop()
	dc.Close()
	if errCopie != nil {
		if ctx.Err() != nil {
			return errEnvoiAnnule
		}
		return fmt.Errorf("envoi coupé : %v", errCopie)
	}
	if code, msg, err := f.lire(); err != nil || (code != 226 && code != 250) {
		return fmt.Errorf("la PS4 n'a pas confirmé la réception (%d %s)", code, strings.TrimSpace(msg))
	}
	recu, err := f.taille(dest)
	if err == nil && recu != st.Size() {
		return fmt.Errorf("fichier incomplet sur la PS4 (%d octets sur %d)", recu, st.Size())
	}
	return nil
}

var errEnvoiAnnule = errors.New("envoi annulé")

// ---------- état de l'envoi ----------

type EnvoiPS4 struct {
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
	muEnvoi sync.Mutex
	envoi   EnvoiPS4
)

func adressePS4() (string, error) {
	muConfig.Lock()
	ip, port := strings.TrimSpace(config.PS4IP), config.PS4Port
	muConfig.Unlock()
	if port <= 0 {
		port = 2121
	}
	if net.ParseIP(ip) == nil {
		return "", fmt.Errorf("indique d'abord l'adresse IP de la PS4 (Réglages → Réseau → Afficher l'état de la connexion)")
	}
	return net.JoinHostPort(ip, strconv.Itoa(port)), nil
}

func erreurReseauFr(err error) string {
	s := err.Error()
	switch {
	case strings.Contains(s, "refused") || strings.Contains(s, "actively refused"):
		return "La PS4 répond mais le FTP est fermé. Dans GoldHEN → Server Settings, active le serveur FTP."
	case strings.Contains(s, "timeout") || strings.Contains(s, "i/o timeout") || strings.Contains(s, "no route"):
		return "PS4 introuvable sur le réseau. Vérifie qu'elle est allumée, débloquée (GoldHEN chargé) et que l'adresse IP est la bonne."
	}
	return s
}

func estPkgPS4(chemin string) bool {
	if info := analyserEtGarder(chemin); info != nil && info.Type == TypePS4 && !info.EstDossier {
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
	return b == [4]byte{0x7F, 'C', 'N', 'T'}
}

func routesPS4(mux *http.ServeMux) {
	mux.HandleFunc("/api/ps4/reglage", protege(func(w http.ResponseWriter, r *http.Request) {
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
				jsonErr(w, 400, "adresse IP invalide (exemple : 192.168.1.79)")
				return
			}
			if q.Port <= 0 || q.Port > 65535 {
				q.Port = 2121
			}
			muConfig.Lock()
			config.PS4IP, config.PS4Port = q.IP, q.Port
			muConfig.Unlock()
			sauverConfig()
		}
		muConfig.Lock()
		ip, port := config.PS4IP, config.PS4Port
		muConfig.Unlock()
		if port <= 0 {
			port = 2121
		}
		jsonOK(w, map[string]any{"ok": true, "ip": ip, "port": port})
	}))
	mux.HandleFunc("/api/ps4/tester", protege(func(w http.ResponseWriter, r *http.Request) {
		adr, err := adressePS4()
		if err != nil {
			jsonOK(w, map[string]any{"ok": false, "erreur": err.Error()})
			return
		}
		ctx, stop := context.WithTimeout(r.Context(), 20*time.Second)
		defer stop()
		f, err := ftpOuvrir(ctx, adr)
		if err != nil {
			jsonOK(w, map[string]any{"ok": false, "erreur": erreurReseauFr(err)})
			return
		}
		defer f.fermer()
		noms, err := f.lister(ctx, "/")
		if err != nil {
			jsonOK(w, map[string]any{"ok": false, "erreur": erreurReseauFr(err)})
			return
		}
		jsonOK(w, map[string]any{"ok": true, "elements": len(noms)})
	}))
	mux.HandleFunc("/api/ps4/envoyer", protege(func(w http.ResponseWriter, r *http.Request) {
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
		if !estPkgPS4(chemin) {
			jsonErr(w, 400, "Seuls les pkg PS4 s'envoient sur la PS4.")
			return
		}
		if t := travailCopie(); t != nil && t.Etat == "en_cours" {
			jsonErr(w, 409, "Une extraction est en cours : attends qu'elle finisse.")
			return
		}
		adr, err := adressePS4()
		if err != nil {
			jsonErr(w, 400, err.Error())
			return
		}
		muEnvoi.Lock()
		if envoi.EnCours {
			muEnvoi.Unlock()
			jsonErr(w, 409, "Un envoi est déjà en cours.")
			return
		}
		ctx, annuler := context.WithCancel(context.Background())
		envoi = EnvoiPS4{EnCours: true, Fichier: st.Name(), Total: st.Size(), debut: time.Now(), annuler: annuler}
		muEnvoi.Unlock()
		go func() {
			err := envoyerFTP(ctx, adr, chemin, &envoi.Envoye, &muEnvoi)
			muEnvoi.Lock()
			envoi.EnCours = false
			if err != nil {
				if errors.Is(err, errEnvoiAnnule) || ctx.Err() != nil {
					envoi.Erreur = "Envoi annulé."
				} else {
					envoi.Erreur = erreurReseauFr(err)
				}
			} else {
				envoi.Fini = true
			}
			muEnvoi.Unlock()
			annuler()
		}()
		jsonOK(w, map[string]any{"ok": true})
	}))
	mux.HandleFunc("/api/ps4/etat", protege(func(w http.ResponseWriter, r *http.Request) {
		muEnvoi.Lock()
		e := envoi
		if d := time.Since(e.debut).Seconds(); e.EnCours && d > 0.5 {
			e.Vitesse = float64(e.Envoye) / d
		} else if !e.debut.IsZero() && e.Fini {
			e.Vitesse = 0
		}
		muEnvoi.Unlock()
		b, _ := json.Marshal(e)
		var m map[string]any
		json.Unmarshal(b, &m)
		m["ok"] = true
		jsonOK(w, m)
	}))
	mux.HandleFunc("/api/ps4/annuler", protege(func(w http.ResponseWriter, r *http.Request) {
		muEnvoi.Lock()
		if envoi.EnCours && envoi.annuler != nil {
			envoi.annuler()
		}
		muEnvoi.Unlock()
		jsonOK(w, map[string]any{"ok": true})
	}))
}
