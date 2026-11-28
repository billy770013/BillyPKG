package main

// Journal en direct d'une partie (1.1) :
//   - la sortie de l'émulateur (stdout + stderr) est découpée en lignes numérotées, gardées en mémoire
//     (les 20 000 dernières) et lues par l'écran toutes les 500 ms via /api/partie/direct?depuis=N ;
//   - shadPS4 écrit surtout dans son propre fichier (shad_log.txt) : il est suivi pendant la partie
//     et ses lignes arrivent dans le même journal, préfixées « [shad_log] » ;
//   - chaque partie est gardée dans %LOCALAPPDATA%\BillyPKG\journaux\<ID du jeu>_<date>_<id>.log,
//     les 5 dernières par jeu.

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	maxLignesDirect  = 20000
	journauxParJeu   = 5
	tailleMaxLecture = 4 << 20 // relecture d'un vieux journal : les 4 derniers Mo
)

type LigneJournal struct {
	N      int    `json:"n"`
	Texte  string `json:"t"`
	Niveau string `json:"niv,omitempty"` // ko · warn · ""
}

type direct struct {
	mu     sync.Mutex
	lignes []LigneJournal
	suiv   int
	reste  []byte // morceau de ligne pas encore terminé
	f      io.Writer
}

var (
	reNivKo   = regexp.MustCompile(`(?i)\b(error|erreur|fatal|critical|crit|exception|assert(ion)?\s*fail|unhandled|panic|segfault|access violation|failed|échec)\b|\[(E|C|F)\]|<(Error|Critical)>`)
	reNivWarn = regexp.MustCompile(`(?i)\b(warn(ing)?|avertissement|unimplemented|not implemented|stub(bed)?|missing|deprecated)\b|\[W\]|<Warning>`)
)

func niveauLigne(s string) string {
	// Eden : « [  12.345678] Classe <Niveau> fichier:ligne:fonction: message »
	switch {
	case strings.Contains(s, "> ") && (strings.Contains(s, " <Error> ") || strings.Contains(s, " <Critical> ")):
		return "ko"
	case strings.Contains(s, " <Warning> "):
		return "warn"
	case strings.Contains(s, " <Info> ") || strings.Contains(s, " <Debug> ") || strings.Contains(s, " <Trace> "):
		return ""
	}
	// RPCS3 : « ·F » fatal, « ·E » erreur, « ·U » non implémenté, « ·W » avertissement (après un préfixe éventuel)
	if i := strings.Index(s, "·"); i >= 0 && i < 20 && len(s) > i+3 {
		switch s[i+len("·")] {
		case 'F', 'E':
			return "ko"
		case 'W', 'U':
			return "warn"
		case '!', 'S', 'N', 'T':
			return ""
		}
	}
	if reNivKo.MatchString(s) {
		return "ko"
	}
	if reNivWarn.MatchString(s) {
		return "warn"
	}
	return ""
}

func nouveauDirect(f io.Writer) *direct { return &direct{f: f, suiv: 1} }

// Write : sortie de l'émulateur (peut arriver par morceaux, depuis deux tubes à la fois).
func (d *direct) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.f != nil {
		d.f.Write(p)
	}
	d.reste = append(d.reste, p...)
	for {
		i := bytes.IndexByte(d.reste, '\n')
		if i < 0 {
			break
		}
		d.ajouterLocked(string(d.reste[:i]))
		d.reste = d.reste[i+1:]
	}
	if len(d.reste) > 64<<10 { // ligne énorme sans retour : on la coupe
		d.ajouterLocked(string(d.reste))
		d.reste = nil
	}
	return len(p), nil
}

// Ligne : ajoute une ligne venue d'ailleurs (fichier de log, message de BillyPKG).
func (d *direct) Ligne(s string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.f != nil {
		io.WriteString(d.f, s+"\n")
	}
	d.ajouterLocked(s)
}

func (d *direct) ajouterLocked(s string) {
	s = strings.TrimRight(string(bytes.ToValidUTF8([]byte(s), []byte("?"))), "\r")
	s = strings.ReplaceAll(s, "\x1b", "") // codes couleur de console
	d.lignes = append(d.lignes, LigneJournal{N: d.suiv, Texte: s, Niveau: niveauLigne(s)})
	d.suiv++
	if len(d.lignes) > maxLignesDirect {
		d.lignes = append([]LigneJournal(nil), d.lignes[len(d.lignes)-maxLignesDirect:]...)
	}
}

// finir : vide le dernier morceau de ligne.
func (d *direct) finir() {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.reste) > 0 {
		d.ajouterLocked(string(d.reste))
		d.reste = nil
	}
}

// depuis : lignes de numéro >= n (au plus max), et le prochain numéro à demander.
func (d *direct) depuis(n, max int) ([]LigneJournal, int, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	coupe := false
	i := sort.Search(len(d.lignes), func(k int) bool { return d.lignes[k].N >= n })
	if i == 0 && len(d.lignes) > 0 && d.lignes[0].N > n && n > 1 {
		coupe = true // des lignes ont été oubliées entre-temps (plus de 20 000)
	}
	out := d.lignes[i:]
	if len(out) > max {
		out = out[:max]
	}
	return append([]LigneJournal(nil), out...), func() int {
		if len(out) > 0 {
			return out[len(out)-1].N + 1
		}
		return d.suiv
	}(), coupe
}

func (d *direct) texte() string {
	d.mu.Lock()
	defer d.mu.Unlock()
	var b strings.Builder
	for _, l := range d.lignes {
		b.WriteString(l.Texte)
		b.WriteByte('\n')
	}
	b.Write(d.reste)
	return b.String()
}

// ---------- suivi du fichier de log de shadPS4 ----------

// fichiersLogShad : où shadPS4 peut écrire (mode portable « user » à côté de l'exe, ou %APPDATA%).
func fichiersLogShad(dossierEmu string) []string {
	return []string{
		filepath.Join(dossierEmu, "user", "log", "shad_log.txt"),
		filepath.Join(os.Getenv("APPDATA"), "shadPS4", "log", "shad_log.txt"),
	}
}

// suivreFichier : envoie dans d les lignes ajoutées au fichier après « debut », jusqu'à stop.
// Le fichier est réécrit par l'émulateur au démarrage : on attend qu'il soit plus récent que le lancement.
func suivreFichier(chemins []string, debut time.Time, d *direct, prefixe string, stop <-chan struct{}) {
	var choisi string
	var off int64
	var reste []byte
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	lire := func() {
		if choisi == "" {
			for _, c := range chemins {
				if st, err := os.Stat(c); err == nil && !st.ModTime().Before(debut.Add(-2*time.Second)) {
					choisi = c
					d.Ligne("== BillyPKG suit aussi " + c)
					break
				}
			}
			if choisi == "" {
				return
			}
		}
		f, err := os.Open(choisi)
		if err != nil {
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			return
		}
		if st.Size() < off { // fichier recréé
			off, reste = 0, nil
		}
		if st.Size() == off {
			return
		}
		f.Seek(off, io.SeekStart)
		r := bufio.NewReader(io.LimitReader(f, st.Size()-off))
		b, _ := io.ReadAll(r)
		off += int64(len(b))
		reste = append(reste, b...)
		for {
			i := bytes.IndexByte(reste, '\n')
			if i < 0 {
				break
			}
			d.Ligne(prefixe + strings.TrimRight(string(reste[:i]), "\r"))
			reste = reste[i+1:]
		}
	}
	for {
		select {
		case <-stop:
			lire()
			if len(reste) > 0 {
				d.Ligne(prefixe + string(reste))
			}
			return
		case <-tick.C:
			lire()
		}
	}
}

// ---------- fichiers de journaux gardés ----------

func dossierJournaux() string { return filepath.Join(dossierLocal(), "journaux") }

var reNomSur = regexp.MustCompile(`[^A-Za-z0-9_-]+`)

func cheminJournal(titleID, id string, t time.Time) string {
	cle := reNomSur.ReplaceAllString(strings.ToUpper(titleID), "")
	if cle == "" {
		cle = "SANS-ID"
	}
	return filepath.Join(dossierJournaux(), cle+"_"+t.Format("2006-01-02_15-04-05")+"_"+id+".log")
}

type JournalGarde struct {
	Fichier string `json:"fichier"` // nom seul, dans dossierJournaux()
	TitleID string `json:"titleId"`
	Date    int64  `json:"date"`
	Taille  int64  `json:"taille"`
}

// journauxDe : journaux gardés pour un jeu (le plus récent d'abord) ; titleID "" = tous.
func journauxDe(titleID string) []JournalGarde {
	cle := reNomSur.ReplaceAllString(strings.ToUpper(titleID), "")
	ents, _ := os.ReadDir(dossierJournaux())
	var out []JournalGarde
	for _, e := range ents {
		n := e.Name()
		if e.IsDir() || !strings.HasSuffix(n, ".log") {
			continue
		}
		id := n
		if i := strings.IndexByte(n, '_'); i > 0 {
			id = n[:i]
		}
		if cle != "" && id != cle {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		out = append(out, JournalGarde{Fichier: n, TitleID: id, Date: info.ModTime().Unix(), Taille: info.Size()})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Fichier > out[j].Fichier })
	return out
}

// nettoyerJournaux : garde les 5 derniers journaux de ce jeu.
func nettoyerJournaux(titleID string) {
	j := journauxDe(titleID)
	if titleID == "" {
		j = journauxDe("SANS-ID")
	}
	for k := journauxParJeu; k < len(j); k++ {
		os.Remove(filepath.Join(dossierJournaux(), j[k].Fichier))
	}
}

// lireJournalGarde : contenu d'un journal gardé (nom de fichier seul, jamais de chemin).
func lireJournalGarde(nom string) (string, bool) {
	if nom == "" || nom != filepath.Base(nom) || strings.Contains(nom, "..") || !strings.HasSuffix(nom, ".log") {
		return "", false
	}
	b := finFichier(filepath.Join(dossierJournaux(), nom), tailleMaxLecture)
	if b == nil {
		return "", false
	}
	return string(b), true
}

// lignesDeTexte : découpe un journal relu en lignes colorées.
func lignesDeTexte(s string) []LigneJournal {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return nil
	}
	parts := strings.Split(s, "\n")
	out := make([]LigneJournal, len(parts))
	for i, p := range parts {
		p = strings.TrimRight(p, "\r")
		out[i] = LigneJournal{N: i + 1, Texte: p, Niveau: niveauLigne(p)}
	}
	return out
}
