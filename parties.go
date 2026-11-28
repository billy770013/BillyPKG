package main

// Lancer un jeu dans son émulateur, garder sa sortie, et expliquer ce qui s'est passé à la fin.
//   PS5 → kyty_emulator.exe --game <dossier> + options du profil
//   PS4 → profil écrit dans custom_configs\<ID>.json, puis shadPS4.exe --add-game-folder <parent> et -g <eboot.bin>

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Partie struct {
	ID         string      `json:"id"`
	Emulateur  string      `json:"emulateur"`
	Type       string      `json:"type"`
	Titre      string      `json:"titre"`
	TitleID    string      `json:"titleId"`
	Dossier    string      `json:"dossier"`
	Debut      int64       `json:"debut"`
	Fin        int64       `json:"fin"`
	Etat       string      `json:"etat"` // en_cours, ferme, plante, arrete
	Code       int         `json:"code"`
	Commande   string      `json:"commande"`
	VersionEmu string      `json:"versionEmu"`
	Journal    string      `json:"journal"` // fichier où est gardée la sortie complète
	Diagnostic *Diagnostic `json:"diagnostic"`
	Profil     string      `json:"profil"` // « jeu » ou « commun »

	cmd    *exec.Cmd
	arrete bool
	direct *direct
}

var (
	muPartie sync.Mutex
	partie   *Partie
)

func partieEnCours() bool {
	muPartie.Lock()
	defer muPartie.Unlock()
	return partie != nil && partie.Etat == "en_cours"
}

func partieCopie() *Partie {
	muPartie.Lock()
	defer muPartie.Unlock()
	if partie == nil {
		return nil
	}
	c := *partie
	c.cmd = nil
	return &c
}

// tampon limité : garde les derniers octets de la sortie pour le diagnostic.
type queue struct {
	mu  sync.Mutex
	buf []byte
	max int
}

func (q *queue) Write(p []byte) (int, error) {
	q.mu.Lock()
	q.buf = append(q.buf, p...)
	if len(q.buf) > q.max {
		q.buf = append([]byte(nil), q.buf[len(q.buf)-q.max:]...)
	}
	q.mu.Unlock()
	return len(p), nil
}

func (q *queue) String() string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return string(q.buf)
}

func idCourt() string {
	b := make([]byte, 5)
	rand.Read(b)
	return hex.EncodeToString(b)
}

// lancerPartie : démarre le jeu (une partie suivie à la fois).
func lancerPartie(emuID, dossierJeu string) (*Partie, error) {
	if partieEnCours() {
		return nil, errors.New("une partie est déjà en cours : ferme le jeu d'abord")
	}
	muEmu.Lock()
	enMaj := majEmuEnCours
	muEmu.Unlock()
	if enMaj {
		return nil, errors.New("l'émulateur est en train de se mettre à jour, patiente un instant")
	}
	e := emulateurParID(emuID)
	if e == nil || !e.Installe {
		return nil, errors.New("émulateur non installé : installe-le dans Outils")
	}
	jeu := trouverJeu(dossierJeu)
	if jeu == "" {
		if estFichierSwitch(dossierJeu) {
			return nil, errors.New(raisonPasJeu(dossierJeu))
		}
		return nil, fmt.Errorf("pas de jeu (eboot.bin) dans %s", dossierJeu)
	}
	if emuID == "rpcs3" && e.EnMarche {
		return nil, errors.New("RPCS3 est déjà ouvert : ferme-le d'abord (BillyPKG lance le jeu dans sa propre fenêtre)")
	}
	if emuID == "eden" && e.EnMarche {
		return nil, errors.New("Eden est déjà ouvert : ferme-le d'abord (BillyPKG lance le jeu dans sa propre fenêtre)")
	}
	info := analyserDossier(jeu)
	prof, propre := profilPour(info.TitleID)
	p := &Partie{ID: idCourt(), Emulateur: emuID, Type: info.Type, Titre: info.Titre, TitleID: info.TitleID, Dossier: jeu,
		Debut: time.Now().Unix(), Etat: "en_cours", VersionEmu: e.Version, Profil: "commun"}
	if propre {
		p.Profil = "jeu"
	}
	if p.Titre == "" {
		p.Titre = filepath.Base(filepath.Dir(jeu))
	}
	var args []string
	switch emuID {
	case "kyty":
		args = argsKyty(jeu, prof)
	case "eden":
		if !estFichierSwitch(jeu) {
			return nil, fmt.Errorf("pas de jeu Switch dans %s", jeu)
		}
		args = argsEden(jeu, prof)
	case "rpcs3":
		j := jeuPS3(jeu)
		if estFichierISO(jeu) { // RPCS3 lance l'image disque telle quelle
			j = &JeuPS3{Racine: jeu, Eboot: jeu, Disque: true}
		}
		if j == nil {
			return nil, fmt.Errorf("pas de jeu PS3 (EBOOT.BIN) dans %s", jeu)
		}
		if err := appliquerProfilRPCS3(info.TitleID, prof); err != nil {
			logf("profil RPCS3 %s : %v", info.TitleID, err)
		}
		args = argsRPCS3(j, prof)
	case "shadps4":
		if err := appliquerProfilShad(info.TitleID, prof); err != nil {
			logf("profil shadPS4 %s : %v", info.TitleID, err)
		}
		ctx, fin := context.WithTimeout(context.Background(), 15*time.Second)
		aj := cache(exec.CommandContext(ctx, e.Chemin, "--add-game-folder", filepath.Dir(jeu)))
		aj.Dir = e.Dossier
		aj.Run()
		fin()
		args = []string{"-g", filepath.Join(jeu, "eboot.bin")}
		if prof.PleinEcran {
			args = append(args, "--fullscreen", "true")
		}
		if prof.AfficherFPS {
			args = append(args, "--show-fps")
		}
	default:
		return nil, errors.New("émulateur inconnu")
	}
	c := cache(exec.Command(e.Chemin, args...))
	c.Dir = e.Dossier
	os.MkdirAll(dossierJournaux(), 0o755)
	debut := time.Now()
	p.Journal = cheminJournal(info.TitleID, p.ID, debut)
	f, err := os.Create(p.Journal)
	if err != nil {
		return nil, err
	}
	d := nouveauDirect(f)
	c.Stdout, c.Stderr = d, d
	p.Commande = filepath.Base(e.Chemin) + " " + strings.Join(citer(args), " ")
	d.Ligne(fmt.Sprintf("== BillyPKG %s · %s · %s (%s)", version, debut.Format("02/01/2006 15:04:05"), p.Titre, p.TitleID))
	d.Ligne("== " + p.Commande)
	d.Ligne("")
	if err := c.Start(); err != nil {
		f.Close()
		return nil, fmt.Errorf("lancement impossible : %v", err)
	}
	p.cmd, p.direct = c, d
	stop := make(chan struct{})
	if emuID == "shadps4" { // shadPS4 écrit l'essentiel dans son fichier : on le suit en direct
		go suivreFichier(fichiersLogShad(e.Dossier), debut, d, "[shad_log] ", stop)
	}
	if emuID == "rpcs3" { // RPCS3 écrit tout dans log/RPCS3.log
		go suivreFichier(journalRPCS3(e.Dossier), debut, d, "[RPCS3] ", stop)
	}
	if emuID == "eden" { // Eden écrit tout dans <user>\log\eden_log.txt (recréé à chaque lancement)
		go suivreFichier(journalEden(e.Dossier), debut, d, "[Eden] ", stop)
		if !clesEden(e.Dossier) {
			d.Ligne("== BillyPKG : Eden n'a pas de clés (prod.keys introuvable dans " + dossierClesEden(e.Dossier) + ") : le jeu ne pourra pas se lancer.")
		}
	}
	muPartie.Lock()
	partie = p
	muPartie.Unlock()
	logf("partie %s : %s", p.ID, p.Commande)
	go attendrePartie(p, f, d, stop)
	return partieCopie(), nil
}

func citer(args []string) []string {
	out := make([]string, len(args))
	for i, a := range args {
		if strings.ContainsAny(a, " \t") {
			a = `"` + a + `"`
		}
		out[i] = a
	}
	return out
}

func attendrePartie(p *Partie, f *os.File, d *direct, stop chan struct{}) {
	err := p.cmd.Wait()
	code := 0
	if err != nil {
		var ee *exec.ExitError
		if errors.As(err, &ee) {
			code = ee.ExitCode()
		} else {
			code = -1
		}
	}
	time.Sleep(300 * time.Millisecond) // dernières lignes encore dans les tubes / le fichier
	close(stop)
	time.Sleep(500 * time.Millisecond)
	d.finir()
	journal := d.texte()
	if len(journal) > 1<<20 {
		journal = journal[len(journal)-1<<20:]
	}
	diag := diagnostiquer(p.Emulateur, journal, code, time.Now().Unix()-p.Debut)
	muPartie.Lock()
	p.Fin, p.Code = time.Now().Unix(), code
	if diag.Version != "" && p.VersionEmu == "" {
		p.VersionEmu = diag.Version
	}
	p.Diagnostic = diag
	switch {
	case p.arrete:
		p.Etat = "arrete"
		p.Diagnostic = &Diagnostic{Titre: "Partie arrêtée", Explication: "Tu as arrêté le jeu depuis BillyPKG.", Code: codeLisible(code)}
	case diag.Grave:
		p.Etat = "plante"
	default:
		p.Etat = "ferme"
	}
	muPartie.Unlock()
	d.Ligne("")
	d.Ligne(fmt.Sprintf("== fin : %s · code %s", p.Etat, codeLisible(code)))
	d.mu.Lock()
	d.f = nil
	d.mu.Unlock()
	f.Close()
	nettoyerJournaux(p.TitleID)
	muPartie.Lock()
	copie := *p
	copie.cmd = nil
	muPartie.Unlock()
	ajouterPartieHisto(copie)
	logf("partie %s terminée : %s (%s)", p.ID, p.Etat, codeLisible(code))
}

func finFichier(chemin string, max int64) []byte {
	f, err := os.Open(chemin)
	if err != nil {
		return nil
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil
	}
	off := st.Size() - max
	if off < 0 {
		off = 0
	}
	f.Seek(off, io.SeekStart)
	b, _ := io.ReadAll(io.LimitReader(f, max))
	return bytes.ToValidUTF8(b, []byte("?"))
}

func arreterPartie() error {
	muPartie.Lock()
	defer muPartie.Unlock()
	if partie == nil || partie.Etat != "en_cours" || partie.cmd == nil || partie.cmd.Process == nil {
		return errors.New("aucune partie en cours")
	}
	partie.arrete = true
	return tuerArbre(partie.cmd.Process.Pid)
}

func ajouterPartieHisto(p Partie) {
	muConfig.Lock()
	config.Parties = append([]Partie{p}, config.Parties...)
	if len(config.Parties) > 25 {
		config.Parties = config.Parties[:25]
	}
	muConfig.Unlock()
	sauverConfig()
}

func partieParID(id string) *Partie {
	if c := partieCopie(); c != nil && c.ID == id {
		return c
	}
	muConfig.Lock()
	defer muConfig.Unlock()
	for _, p := range config.Parties {
		if p.ID == id {
			p := p
			return &p
		}
	}
	return nil
}
