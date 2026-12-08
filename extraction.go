package main

// Une extraction à la fois : lance l'outil (PS5 : pkg-to-anyps5, PS4 : pkg_extractor), suit sa progression,
// traduit ses erreurs en français et garde une trace dans l'historique.

import (
	"bufio"
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Travail struct {
	stop       chan struct{} // 1.6 : arret de l'extraction native PS4
	ID         string        `json:"id"`
	Type       string        `json:"type"`
	Titre      string        `json:"titre"`
	TitleID    string        `json:"titleId"`
	Source     string        `json:"source"`
	Sortie     string        `json:"sortie"`
	Rapide     bool          `json:"rapide"`
	Etat       string        `json:"etat"` // en_cours, fini, erreur, annule
	Phase      string        `json:"phase"`
	Pct        float64       `json:"pct"`  // 0..100, toute l'extraction
	Fait       int64         `json:"fait"` // octets écrits (estimation)
	Total      int64         `json:"total"`
	Vitesse    float64       `json:"vitesse"` // octets/s
	Reste      int           `json:"reste"`   // secondes, -1 inconnu
	Fichiers   string        `json:"fichiers"`
	Message    string        `json:"message"`
	Detail     string        `json:"detail"`
	DossierJeu string        `json:"dossierJeu"`
	Emulateur  string        `json:"emulateur"`
	Debut      int64         `json:"debut"`
	Fin        int64         `json:"fin"`
	CreeParMoi bool          `json:"creeParMoi"`

	cmd        *exec.Cmd
	journal    bytes.Buffer
	annule     bool
	phaseIdx   int
	phases     int
	phaseFrac  float64
	phaseTotal int64
	dernierVu  time.Time
}

var (
	muTravail sync.Mutex
	travail   *Travail
)

func travailCopie() *Travail {
	muTravail.Lock()
	defer muTravail.Unlock()
	if travail == nil {
		return nil
	}
	c := *travail
	c.cmd = nil
	c.journal = bytes.Buffer{}
	return &c
}

func enCours() bool {
	muTravail.Lock()
	defer muTravail.Unlock()
	return travail != nil && travail.Etat == "en_cours"
}

// dossierSortieParDefaut : « <nom> (extrait) » à côté du paquet, sans écraser un dossier existant.
func dossierSortieParDefaut(source string) string {
	base := strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))
	dir := filepath.Dir(source)
	if st, err := os.Stat(source); err == nil && st.IsDir() {
		base = filepath.Base(source)
	}
	p := filepath.Join(dir, base+" (extrait)")
	for i := 2; existe(p); i++ {
		p = filepath.Join(dir, fmt.Sprintf("%s (extrait %d)", base, i))
	}
	return p
}

// placeNecessaire : taille à prévoir sur le disque de sortie (+5 %).
func placeNecessaire(info *Info, rapide bool) int64 {
	n := info.TailleJeu
	if n <= 0 {
		n = info.Taille
	}
	if rapide {
		n = n / 20
		if n < 2<<30 {
			n = 2 << 30
		}
	}
	return n + n/20
}

func demarrerExtraction(info *Info, sortie string, rapide bool) error {
	muTravail.Lock()
	if travail != nil && travail.Etat == "en_cours" {
		muTravail.Unlock()
		return fmt.Errorf("une extraction est déjà en cours")
	}
	muTravail.Unlock()

	if !info.Extractible {
		if info.Probleme != "" {
			return fmt.Errorf("%s", info.Probleme)
		}
		return fmt.Errorf("ce fichier ne peut pas être extrait")
	}
	if info.Type == TypePS4 && info.EstDossier {
		return fmt.Errorf("ce dossier est déjà extrait : ouvre-le directement dans shadPS4")
	}
	sortie = filepath.Clean(sortie)
	if strings.HasPrefix(sortie+string(os.PathSeparator), filepath.Clean(info.Chemin)+string(os.PathSeparator)) {
		return fmt.Errorf("le dossier de sortie ne peut pas être à l'intérieur du dossier source")
	}
	if existe(sortie) {
		if ents, _ := os.ReadDir(sortie); len(ents) > 0 {
			return fmt.Errorf("le dossier de sortie existe déjà et n'est pas vide : choisis-en un autre")
		}
	}
	// place libre
	besoin := placeNecessaire(info, rapide)
	if libre, err := placeLibre(parentExistant(sortie)); err == nil && libre < besoin {
		return fmt.Errorf("pas assez de place : il faut environ %s, il reste %s sur ce disque. Libère de la place ou choisis un autre disque",
			tailleLisible(besoin), tailleLisible(libre))
	}
	// 1.6 : les paquets PS4 sont extraits par notre propre code (pfs.go), qui sait
	// dechiffrer l'image. L'ancien outil externe s'arretait aux metadonnees.
	natif := info.Type == TypePS4
	var exe string
	if !natif {
		if info.Type != TypePS5 {
			return fmt.Errorf("type de paquet inconnu")
		}
		var err error
		exe, err = outilPret("ps5")
		if err != nil {
			return err
		}
	}
	cree := !existe(sortie)
	if err := os.MkdirAll(sortie, 0o755); err != nil {
		return fmt.Errorf("impossible de créer le dossier de sortie : %v", err)
	}
	var cmd *exec.Cmd
	t := &Travail{
		ID: strconv.FormatInt(time.Now().UnixNano(), 36), Type: info.Type, Titre: info.Titre, TitleID: info.TitleID,
		Source: info.Chemin, Sortie: sortie, Rapide: rapide, Etat: "en_cours", Phase: "Préparation", Reste: -1,
		Debut: time.Now().Unix(), CreeParMoi: cree, Emulateur: info.Emulateur, Total: info.TailleJeu,
	}
	if t.Total <= 0 && info.Type != TypePS4 {
		t.Total = info.Taille // PS5 : la liste --list donne la vraie taille ; PS4 : le pkg peut être compressé, total inconnu
	}
	if info.Type == TypePS5 {
		args := []string{info.Chemin, sortie, "-v"}
		if rapide {
			args = append(args, "--executables-only")
			t.phases = 2
		} else {
			t.phases = 3
		}
		// pkg-to-anyps5 refuse un dossier de sortie déjà créé ? Il crée lui-même source/ et app0/.
		cmd = cache(exec.Command(exe, args...))
	} else {
		t.phases = 1
		cmd = cache(exec.Command(exe, info.Chemin, sortie))
	}
	pr, pw := io.Pipe()
	if !natif {
		cmd.Dir = filepath.Dir(exe)
		cmd.Env = append(os.Environ(), "NO_COLOR=1")
		cmd.Stdout, cmd.Stderr = pw, pw
		if err := cmd.Start(); err != nil {
			if cree {
				os.Remove(sortie)
			}
			return fmt.Errorf("l'outil n'a pas démarré : %v", err)
		}
		t.cmd = cmd
	} else {
		t.stop = make(chan struct{})
	}
	muTravail.Lock()
	travail = t
	muTravail.Unlock()
	logf("extraction %s → %s (%s%s)", info.Chemin, sortie, info.Type,
		map[bool]string{true: ", native", false: ""}[natif])

	go lireSortie(t, pr)
	go mesurer(t)
	go func() {
		var err error
		if natif {
			err = extrairePS4Natif(info.Chemin, sortie, pw, t.stop)
		} else {
			err = cmd.Wait()
		}
		pw.Close()
		time.Sleep(300 * time.Millisecond) // laisse lireSortie finir
		terminer(t, err)
	}()
	return nil
}

func parentExistant(p string) string {
	for p != "" {
		if existe(p) {
			return p
		}
		n := filepath.Dir(p)
		if n == p {
			break
		}
		p = n
	}
	return p
}

// ---------- lecture de la sortie de l'outil ----------

var (
	reEtape = regexp.MustCompile(`^»\s*\[(\d+)/(\d+)\]\s*(.+)$`)
	reProgr = regexp.MustCompile(`^\s*(reading package|unwrapping executables|copying app0|relinking)\s+([\d.]+)%\s+([\d.]+)/([\d.]+)\s+(B|KiB|MiB|GiB|TiB)\s+([\d.]+)\s+(B|KiB|MiB|GiB|TiB)/s\s+ETA\s+(\S+)(?:\s+([\d,]+)/([\d,]+)\s+files)?`)
	rePS4   = regexp.MustCompile(`Extracting file (\d+) of (\d+)`)
)

var phasesFR = map[string]string{
	"reading package":        "Lecture du paquet",
	"unwrapping executables": "Préparation des programmes",
	"copying app0":           "Copie du jeu",
	"relinking":              "Conversion",
}

func unite(u string) float64 {
	switch u {
	case "KiB":
		return 1 << 10
	case "MiB":
		return 1 << 20
	case "GiB":
		return 1 << 30
	case "TiB":
		return 1 << 40
	}
	return 1
}

func horloge(s string) int {
	parts := strings.Split(s, ":")
	n := 0
	for _, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil {
			return -1
		}
		n = n*60 + v
	}
	return n
}

// poidsPhase : part de chaque étape dans la barre globale.
func poidsPhase(phases, idx int) (debut, part float64) {
	var w []float64
	switch phases {
	case 3:
		w = []float64{0.04, 0.10, 0.86}
	case 2:
		w = []float64{0.15, 0.85}
	default:
		w = []float64{1}
	}
	if idx < 1 || idx > len(w) {
		return 0, 0
	}
	for i := 0; i < idx-1; i++ {
		debut += w[i]
	}
	return debut, w[idx-1]
}

// splitLignes : coupe sur \n ET \r (l'extracteur PS4 réécrit sa ligne avec \r).
func splitLignes(data []byte, atEOF bool) (int, []byte, error) {
	for i, b := range data {
		if b == '\n' || b == '\r' {
			return i + 1, data[:i], nil
		}
	}
	if atEOF && len(data) > 0 {
		return len(data), data, nil
	}
	return 0, nil, nil
}

func lireSortie(t *Travail, r io.Reader) {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	sc.Split(splitLignes)
	for sc.Scan() {
		ligne := strings.TrimRight(sc.Text(), " ")
		if strings.TrimSpace(ligne) == "" {
			continue
		}
		muTravail.Lock()
		if !reProgr.MatchString(ligne) && !rePS4.MatchString(ligne) {
			t.journal.WriteString(ligne + "\n")
			if t.journal.Len() > 64<<10 {
				b := t.journal.Bytes()
				t.journal = *bytes.NewBuffer(append([]byte(nil), b[len(b)-32<<10:]...))
			}
		}
		appliquerLigne(t, ligne)
		muTravail.Unlock()
	}
}

// appliquerLigne : met à jour l'état d'après une ligne de l'outil (appelée verrou tenu).
func appliquerLigne(t *Travail, ligne string) {
	if m := reEtape.FindStringSubmatch(ligne); m != nil {
		t.phaseIdx, _ = strconv.Atoi(m[1])
		if n, _ := strconv.Atoi(m[2]); n > 0 {
			t.phases = n
		}
		if fr, ok := phasesFR[strings.TrimSpace(m[3])]; ok {
			t.Phase = fr
		}
		t.phaseFrac, t.phaseTotal = 0, 0
		d, _ := poidsPhase(t.phases, t.phaseIdx)
		if p := d * 100; p > t.Pct {
			t.Pct = p
		}
		return
	}
	if m := reProgr.FindStringSubmatch(ligne); m != nil {
		t.Phase = phasesFR[m[1]]
		frac, _ := strconv.ParseFloat(m[2], 64)
		fait, _ := strconv.ParseFloat(m[3], 64)
		tot, _ := strconv.ParseFloat(m[4], 64)
		u := unite(m[5])
		t.phaseFrac = frac / 100
		t.phaseTotal = int64(tot * u)
		t.Fait, t.Total = int64(fait*u), int64(tot*u)
		v, _ := strconv.ParseFloat(m[6], 64)
		t.Vitesse = v * unite(m[7])
		t.Reste = horloge(m[8])
		if m[9] != "" {
			t.Fichiers = strings.ReplaceAll(m[9], ",", " ") + " / " + strings.ReplaceAll(m[10], ",", " ") + " fichiers"
		}
		d, part := poidsPhase(t.phases, t.phaseIdx)
		if p := (d + part*t.phaseFrac) * 100; p > t.Pct {
			t.Pct = p
		}
		t.dernierVu = time.Now()
		return
	}
	if m := rePS4.FindStringSubmatch(ligne); m != nil {
		i, _ := strconv.Atoi(m[1])
		n, _ := strconv.Atoi(m[2])
		t.Phase = "Extraction des fichiers"
		t.Fichiers = fmt.Sprintf("%d / %d fichiers", i, n)
		if n > 0 {
			if p := float64(i) / float64(n) * 100; p > t.Pct {
				t.Pct = p
			}
		}
		return
	}
	switch {
	case strings.Contains(ligne, "is a valid PKG"), strings.Contains(ligne, "Extracting pkg to"):
		t.Phase = "Lecture du paquet"
	case strings.HasPrefix(ligne, "pkg is a game update"):
		t.Phase = "Lecture du paquet (mise à jour)"
	case strings.HasPrefix(ligne, "pkg is a dlc"):
		t.Phase = "Lecture du paquet (contenu additionnel)"
	}
}

// mesurer : pendant la copie, mesure ce qui est déjà écrit pour une barre fluide, la vitesse et le temps restant.
// La vitesse est une moyenne glissante sur ~5 s ; tant qu'elle n'est pas fiable, ni vitesse ni temps restant.
func mesurer(t *Travail) {
	var fen []echantillon
	for {
		time.Sleep(time.Second)
		muTravail.Lock()
		fini := t.Etat != "en_cours"
		typ, phase := t.Type, t.Phase
		muTravail.Unlock()
		if fini {
			return
		}
		var cible string
		switch {
		case typ == TypePS4:
			cible = t.Sortie
		case phase == "Copie du jeu":
			cible = filepath.Join(t.Sortie, "app0")
		default:
			fen = nil
			continue
		}
		ecrit := tailleDossier(cible)
		now := time.Now()
		fen = append(fen, echantillon{now, ecrit})
		if len(fen) > 6 {
			fen = fen[len(fen)-6:]
		}
		vit, fiable := vitesseGlissante(fen)
		muTravail.Lock()
		if typ == TypePS4 {
			t.Fait = ecrit
			if t.Total > 0 && ecrit > t.Total {
				t.Total = 0 // l'estimation était fausse : on n'affiche plus « sur X »
			}
			if t.Total > 0 {
				if p := float64(ecrit) / float64(t.Total) * 100; p > t.Pct && p < 99.5 {
					t.Pct = p
				}
			}
			t.Vitesse, t.Reste = 0, -1
			if fiable {
				t.Vitesse = vit
				if t.Total > 0 {
					t.Reste = resteRaisonnable(t.Total-ecrit, vit)
				}
			}
		} else if typ == TypePS5 && t.phaseTotal > 0 && time.Since(t.dernierVu) > 900*time.Millisecond {
			frac := float64(ecrit) / float64(t.phaseTotal)
			if frac > 0.995 {
				frac = 0.995
			}
			d, part := poidsPhase(t.phases, t.phaseIdx)
			if p := (d + part*frac) * 100; p > t.Pct {
				t.Pct = p
				t.Fait = ecrit
			}
			if fiable && vit > 0 {
				t.Vitesse = vit
			}
			t.Reste = -1
			if t.Vitesse > 0 {
				t.Reste = resteRaisonnable(t.phaseTotal-ecrit, t.Vitesse)
			}
		}
		muTravail.Unlock()
	}
}

type echantillon struct {
	t time.Time
	n int64
}

// vitesseGlissante : octets/s sur la fenêtre ; fiable seulement avec ≥ 3 s de recul, un débit > 256 Ko/s
// et des octets réellement écrits pendant la dernière seconde ou les deux dernières.
func vitesseGlissante(f []echantillon) (float64, bool) {
	if len(f) < 4 {
		return 0, false
	}
	a, b := f[0], f[len(f)-1]
	dt := b.t.Sub(a.t).Seconds()
	if dt < 3 || b.n <= a.n {
		return 0, false
	}
	v := float64(b.n-a.n) / dt
	if v < 256<<10 {
		return 0, false
	}
	recent := f[len(f)-3]
	if b.n <= recent.n { // plus rien d'écrit depuis 2 s : on ne prédit rien
		return 0, false
	}
	return v, true
}

// resteRaisonnable : secondes restantes, ou -1 si incalculable ou absurde (plus de 24 h).
func resteRaisonnable(restant int64, vitesse float64) int {
	if vitesse <= 0 {
		return -1
	}
	if restant < 0 {
		restant = 0
	}
	r := float64(restant) / vitesse
	if r > 24*3600 {
		return -1
	}
	return int(r)
}

func tailleDossier(d string) int64 {
	var n int64
	filepath.WalkDir(d, func(p string, e fs.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			// os.Stat interroge le fichier lui-même : la taille donnée par l'énumération du dossier
			// peut rester bloquée tant que l'extracteur garde le fichier ouvert.
			if i, err := os.Stat(p); err == nil {
				n += i.Size()
			} else if i, err := e.Info(); err == nil {
				n += i.Size()
			}
		}
		return nil
	})
	return n
}

func terminer(t *Travail, errProc error) {
	muTravail.Lock()
	journal := t.journal.String()
	t.Fin = time.Now().Unix()
	switch {
	case t.annule:
		t.Etat = "annule"
		t.Message = "Extraction annulée."
	default:
		echec := errProc != nil
		low := strings.ToLower(journal)
		if t.Type == TypePS4 && (strings.Contains(journal, "Cannot open PKG") || strings.Contains(journal, "Cannot extract PKG") ||
			strings.Contains(journal, "doesn't appear to be a valid PKG") || strings.Contains(journal, "Could not read SFO")) {
			echec = true
		}
		if t.Type == TypePS5 && (strings.Contains(journal, "✗ stopped") || strings.Contains(low, "\nerror:") || strings.HasPrefix(low, "error:")) {
			echec = true
		}
		jeu := ""
		if t.Type == TypePS5 && !t.Rapide {
			if existe(filepath.Join(t.Sortie, "app0", "eboot.bin")) {
				jeu = filepath.Join(t.Sortie, "app0")
			}
		} else if t.Type == TypePS4 {
			jeu = trouverJeu(t.Sortie)
		}
		videPS4 := false
		if !echec && t.Type == TypePS4 && jeu == "" {
			echec, videPS4 = true, true
		}
		if echec {
			t.Etat = "erreur"
			t.Message = traduireErreur(journal, errProc)
			if t.Type == TypePS4 && t.Message == "L'extraction n'a pas abouti." {
				if videPS4 {
					t.Message = "Le paquet PS4 a été lu, mais aucun jeu n'en est sorti : paquet abîmé, pkg officiel chiffré ou contenu non pris en charge."
				} else if !strings.Contains(journal, "THE END") {
					t.Message = "L'outil PS4 s'est arrêté avant la fin : paquet abîmé ou format non pris en charge."
				}
			}
		} else {
			t.Etat, t.Pct, t.Reste, t.Phase = "fini", 100, 0, "Terminé"
			t.DossierJeu = jeu
			t.Message = "Extraction terminée."
			if t.Type == TypePS5 {
				t.Fait = tailleDossier(t.Sortie)
			} else {
				t.Fait = tailleDossier(t.Sortie)
			}
		}
	}
	t.Detail = strings.TrimSpace(journal)
	if errProc != nil && !t.annule {
		t.Detail += "\n(" + errProc.Error() + ")"
	}
	c := *t
	muTravail.Unlock()
	logf("extraction %s : %s %s", c.Source, c.Etat, c.Message)
	ajouterHistorique(c)
}

func annulerExtraction() error {
	muTravail.Lock()
	defer muTravail.Unlock()
	if travail == nil || travail.Etat != "en_cours" {
		return fmt.Errorf("aucune extraction en cours")
	}
	travail.annule = true
	if travail.stop != nil { // extraction native
		select {
		case <-travail.stop:
		default:
			close(travail.stop)
		}
		return nil
	}
	if travail.cmd == nil || travail.cmd.Process == nil {
		return fmt.Errorf("aucune extraction en cours")
	}
	return tuerArbre(travail.cmd.Process.Pid)
}

// supprimerPartiel : efface le dossier d'une extraction annulée ou ratée, seulement s'il a été créé par BillyPKG.
func supprimerPartiel() error {
	muTravail.Lock()
	t := travail
	muTravail.Unlock()
	if t == nil || t.Etat == "en_cours" || t.Etat == "fini" {
		return fmt.Errorf("rien à supprimer")
	}
	if !t.CreeParMoi {
		return fmt.Errorf("ce dossier existait avant : je n'y touche pas")
	}
	return os.RemoveAll(t.Sortie)
}

// traduireErreur : une phrase claire à partir de la sortie de l'outil.
func traduireErreur(journal string, errProc error) string {
	j := strings.ToLower(journal)
	if errProc != nil {
		j += " " + strings.ToLower(errProc.Error())
	}
	switch {
	case strings.Contains(j, "os error 112"), strings.Contains(j, "not enough space"), strings.Contains(j, "no space left"), strings.Contains(j, "espace insuffisant"):
		return "Le disque est plein. Libère de la place ou choisis un autre dossier de sortie."
	case strings.Contains(j, "os error 32"):
		return "Le fichier est utilisé par un autre programme (un téléchargement en cours ?). Ferme-le et réessaie."
	case strings.Contains(j, "os error 5"), strings.Contains(j, "access is denied"), strings.Contains(j, "accès refusé"):
		return "Windows refuse l'accès à ce dossier. Choisis un autre dossier de sortie (par exemple dans Documents)."
	case strings.Contains(j, "retail package"):
		return "C'est un pkg officiel (chiffré par Sony) : impossible à extraire sur PC."
	case strings.Contains(j, "does not fit"), strings.Contains(j, "past the end"), strings.Contains(j, "unexpected end"), strings.Contains(j, "failed to fill whole buffer"):
		return "Le paquet est incomplet ou abîmé (téléchargement pas fini ?)."
	case strings.Contains(j, "not a ps5 package"):
		return "Ce fichier n'est pas un paquet PS5."
	case strings.Contains(j, "superblock"), strings.Contains(j, "invalid package"), strings.Contains(j, "naps"), strings.Contains(j, "pfs"):
		return "Le contenu du paquet est illisible : paquet abîmé ou format non pris en charge."
	case strings.Contains(j, "no eboot.bin"):
		return "Ce dossier ne contient pas de jeu (pas de eboot.bin)."
	case strings.Contains(j, "os error 3"), strings.Contains(j, "os error 2"):
		return "Fichier ou dossier introuvable. Vérifie qu'il n'a pas été déplacé."
	case strings.Contains(j, "kraken"), strings.Contains(j, "decompress"), strings.Contains(j, "checksum"), strings.Contains(j, "digest"):
		return "Des données du paquet sont abîmées. Retélécharge-le ou vérifie le fichier."
	case strings.Contains(j, "cannot open pkg"), strings.Contains(j, "doesn't appear to be a valid pkg"), strings.Contains(j, "could not read sfo"):
		return "Ce paquet PS4 ne s'ouvre pas : pkg officiel chiffré ou fichier abîmé."
	case strings.Contains(j, "cannot extract pkg"):
		return "L'extraction du paquet PS4 a échoué : fichier abîmé ou pkg officiel chiffré."
	}
	return "L'extraction n'a pas abouti."
}
