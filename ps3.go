package main

// PS3 (1.2) : RPCS3 comme 3e émulateur.
//   - pkg PS3 (en-tête 7F 50 4B 47) : analysé depuis ses parties NON chiffrées (en-tête + métadonnées, format
//     de rpcs3/Crypto/unpkg.h), puis « Installer dans RPCS3 » avec l'option officielle
//     « rpcs3 --headless --installpkg <pkg> » (installe puis quitte, sans fenêtre). BillyPKG ne déchiffre
//     rien lui-même et ne fournit jamais de licence (.rap) ni de clé.
//   - jeux : dossier de disque (PS3_GAME/PARAM.SFO + PS3_GAME/USRDIR/EBOOT.BIN), jeu PSN ou installé
//     (PARAM.SFO + USRDIR/EBOOT.BIN, ex. dev_hdd0/game/<ID>), jeux installés dans RPCS3 et ceux de son games.yml.
//   - Jouer : « rpcs3 --no-gui <EBOOT.BIN> », réglages par jeu dans le fichier officiel de RPCS3
//     config/custom_configs/config_<ID>.yml (Video → Performance Overlay → Enabled pour les FPS).
//   - Firmware : PS3UPDAT.PUP pris UNIQUEMENT sur le serveur officiel de Sony (liste ps3-updatelist.txt),
//     installé avec « rpcs3 --headless --installfw ».

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const TypePS3 = "PS3"

var magicPKG3 = []byte{0x7F, 'P', 'K', 'G'}

// ---------- fichiers sans tenir compte des majuscules (les jeux PS3 mélangent PARAM.SFO / param.sfo) ----------

// fichierCI : le chemin réel de dir/parts… en ignorant la casse ("" s'il n'existe pas).
func fichierCI(dir string, parts ...string) string {
	if p := filepath.Join(append([]string{dir}, parts...)...); existe(p) {
		return p
	}
	cur := dir
	for _, part := range parts {
		ents, err := os.ReadDir(cur)
		if err != nil {
			return ""
		}
		trouve := ""
		for _, e := range ents {
			if strings.EqualFold(e.Name(), part) {
				trouve = e.Name()
				break
			}
		}
		if trouve == "" {
			return ""
		}
		cur = filepath.Join(cur, trouve)
	}
	return cur
}

// JeuPS3 : où sont la fiche et le programme d'un jeu PS3.
type JeuPS3 struct {
	Racine, SFO, Eboot, Icone string
	Disque                    bool
}

// jeuPS3 : dir est-il un jeu PS3 ? Disque (PS3_GAME/…) ou jeu installé/PSN (PARAM.SFO + USRDIR/EBOOT.BIN).
// Une mise à jour seule (catégorie GD) n'est pas un jeu : elle s'applique au jeu qui a le même identifiant.
func jeuPS3(dir string) *JeuPS3 {
	if sfo := fichierCI(dir, "PS3_GAME", "PARAM.SFO"); sfo != "" {
		if eb := fichierCI(dir, "PS3_GAME", "USRDIR", "EBOOT.BIN"); eb != "" {
			return &JeuPS3{Racine: dir, SFO: sfo, Eboot: eb, Icone: fichierCI(dir, "PS3_GAME", "ICON0.PNG"), Disque: true}
		}
		return nil
	}
	sfo := fichierCI(dir, "PARAM.SFO")
	if sfo == "" {
		return nil
	}
	eb := fichierCI(dir, "USRDIR", "EBOOT.BIN")
	if eb == "" {
		return nil
	}
	if b, err := os.ReadFile(sfo); err == nil {
		if c := strings.ToUpper(lireSFO(b)["CATEGORY"]); c == "GD" {
			return nil
		}
	}
	return &JeuPS3{Racine: dir, SFO: sfo, Eboot: eb, Icone: fichierCI(dir, "ICON0.PNG")}
}

func estJeuPS3(dir string) bool { return jeuPS3(dir) != nil }

func categoriePS3(c string) string {
	switch strings.ToUpper(c) {
	case "DG":
		return "Jeu (disque)"
	case "HG":
		return "Jeu"
	case "GD":
		return "Mise à jour"
	case "2P":
		return "PS2 Classic"
	case "1P":
		return "PS1 Classic"
	case "MN":
		return "Minis"
	}
	return "Jeu"
}

// analyserDossierPS3 : remplit info pour un jeu PS3 reconnu.
func analyserDossierPS3(j *JeuPS3, info *Info) {
	info.Type, info.Emulateur, info.EbootDir = TypePS3, "rpcs3", j.Racine
	if b, err := os.ReadFile(j.SFO); err == nil {
		sfo := lireSFO(b)
		info.Titre, info.TitleID = strings.TrimSpace(sfo["TITLE"]), sfo["TITLE_ID"]
		info.Version = sfo["APP_VER"]
		if info.Version == "" {
			info.Version = sfo["VERSION"]
		}
		info.Categorie = categoriePS3(sfo["CATEGORY"])
	}
	if j.Icone != "" {
		if b, err := os.ReadFile(j.Icone); err == nil && len(b) < 8<<20 {
			info.icone, info.Icone = b, true
		}
	}
}

// ---------- pkg PS3 ----------

// InfoPS3 : ce qu'on lit dans les parties non chiffrées d'un pkg PS3.
type InfoPS3 struct {
	Retail      bool   `json:"retail"`
	DRM         int    `json:"drm"`         // 1 réseau, 2 local (licence .rap nécessaire), 3 libre
	TypeContenu int    `json:"typeContenu"` // 4 données, 5 jeu, 6 PS1, 0x12 PS2…
	Drapeaux    uint32 `json:"drapeaux"`
	Firmware    string `json:"firmware"` // firmware demandé (« 4.21 »)
	DataSize    int64  `json:"dataSize"`
}

// analyserPS3 : en-tête PKGHeader (rpcs3/Crypto/unpkg.h) : magic, type, plateforme, métadonnées,
// taille du paquet (0x18), données (0x28), identifiant de contenu (0x30).
func analyserPS3(f *os.File, info *Info) {
	info.Type, info.Emulateur = TypePS3, "rpcs3"
	h, err := lireAt(f, 0xC0, 0)
	if err != nil {
		info.Probleme = "Ce paquet PS3 est trop court : fichier abîmé ou téléchargement pas fini."
		return
	}
	plateforme := binary.BigEndian.Uint16(h[6:])
	if plateforme == 2 {
		info.Type = TypeInconnu
		info.Probleme = "C'est un paquet PSP ou PS Vita, pas PS3 : RPCS3 ne le fait pas tourner."
		return
	}
	p3 := &InfoPS3{Retail: binary.BigEndian.Uint16(h[4:]) == 0x8000}
	metaOff := binary.BigEndian.Uint32(h[8:])
	metaN := binary.BigEndian.Uint32(h[12:])
	pkgSize := int64(binary.BigEndian.Uint64(h[0x18:]))
	p3.DataSize = int64(binary.BigEndian.Uint64(h[0x28:]))
	info.ContentID = cstr(h[0x30:0x60])
	info.TitleID = titleIDDepuis(info.ContentID)
	if pkgSize > 0 && info.Taille < pkgSize {
		info.Incomplet = true
		info.Probleme = fmt.Sprintf("Ce paquet est incomplet : %s sur %s attendus. Le téléchargement n'est sans doute pas fini.",
			tailleLisible(info.Taille), tailleLisible(pkgSize))
		info.Detail = fmt.Sprintf("Taille annoncée dans l'en-tête : %d octets, taille réelle : %d octets.", pkgSize, info.Taille)
	}
	// métadonnées : paquets {id u32, taille u32, données}
	if metaOff >= 0xC0 && metaN > 0 && metaN < 64 {
		if b, err := lireAt(f, 4096, int64(metaOff)); err == nil || len(b) > 0 {
			o := 0
			for i := uint32(0); i < metaN && o+8 <= len(b); i++ {
				id := binary.BigEndian.Uint32(b[o:])
				n := int(binary.BigEndian.Uint32(b[o+4:]))
				o += 8
				if n < 0 || o+n > len(b) {
					break
				}
				d := b[o : o+n]
				switch {
				case id == 1 && n == 4:
					p3.DRM = int(binary.BigEndian.Uint32(d))
				case id == 2 && n == 4:
					p3.TypeContenu = int(binary.BigEndian.Uint32(d))
				case id == 3 && n == 4:
					p3.Drapeaux = binary.BigEndian.Uint32(d)
				case id == 8 && n >= 8: // unk[1] firmware[3] version[2] app_version[2], en hexadécimal
					info.Version = hexPoint(d[6:8], 2)
					p3.Firmware = versionCourte(hexPoint(d[1:4], 2))
				}
				o += n
			}
		}
	}
	info.Categorie = categoriePkgPS3(p3)
	info.TailleJeu = p3.DataSize
	info.PS3 = p3
	info.Extractible = false // un pkg PS3 s'installe dans RPCS3 (c'est lui qui le décode)
	info.Installable = info.Probleme == ""
	if p3.DRM == 1 || p3.DRM == 2 || p3.Drapeaux&0x04 != 0 {
		info.Licence = true
	}
	if info.Version == "00.00" {
		info.Version = ""
	}
	// déjà installé ? on reprend le nom et la jaquette de la version installée
	if info.TitleID != "" {
		if d := dossierJeuRPCS3(info.TitleID); d != "" {
			info.DejaInstalle = true
			if j := jeuPS3(d); j != nil {
				x := &Info{}
				analyserDossierPS3(j, x)
				info.Titre, info.icone, info.Icone = x.Titre, x.icone, x.Icone
			} else if sfo := fichierCI(d, "PARAM.SFO"); sfo != "" {
				if b, err := os.ReadFile(sfo); err == nil {
					info.Titre = strings.TrimSpace(lireSFO(b)["TITLE"])
				}
			}
		}
	}
	info.Detail = fmt.Sprintf("Paquet PS3 %s · contenu %s · DRM %d · drapeaux 0x%X · firmware demandé %s · données %s",
		map[bool]string{true: "commerce (retail)", false: "debug"}[p3.Retail], info.ContentID, p3.DRM, p3.Drapeaux, p3.Firmware, tailleLisible(p3.DataSize))
}

// versionCourte : « 04.2100 » → « 4.21 ».
func versionCourte(v string) string {
	if f, err := strconv.ParseFloat(v, 64); err == nil && f > 0 {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return ""
}

func hexPoint(b []byte, point int) string {
	s := fmt.Sprintf("%x", b)
	if len(s) > point {
		s = s[:point] + "." + s[point:]
	}
	return s
}

func categoriePkgPS3(p *InfoPS3) string {
	if p.Drapeaux&0x10 != 0 {
		return "Mise à jour"
	}
	switch p.TypeContenu {
	case 4:
		return "Données de jeu / DLC"
	case 5:
		return "Jeu"
	case 6:
		return "PS1 Classic"
	case 7:
		return "PSP / PC Engine"
	case 9:
		return "Thème"
	case 0x0B:
		return "Licence"
	case 0x0D:
		return "Avatar PSN"
	case 0x0F:
		return "Minis"
	case 0x10:
		return "NEOGEO"
	case 0x12:
		return "PS2 Classic"
	case 0x14:
		return "PSP Remastered"
	}
	return "Contenu PS3"
}

// ---------- RPCS3 : dossiers, jeux installés ----------

func dossierRPCS3() string { return dossierEmulateur("rpcs3") }

// dossierJeuRPCS3 : dev_hdd0/game/<ID> s'il existe.
func dossierJeuRPCS3(titleID string) string {
	if titleID == "" {
		return ""
	}
	d := filepath.Join(dossierRPCS3(), "dev_hdd0", "game", strings.ToUpper(titleID))
	if existe(d) {
		return d
	}
	return ""
}

// jeuxRPCS3 : jeux installés dans RPCS3 (dev_hdd0/game) + jeux de disque ajoutés dans sa liste (games.yml).
func jeuxRPCS3() []string {
	d := dossierRPCS3()
	if !existe(filepath.Join(d, "rpcs3.exe")) && !existe(filepath.Join(d, "dev_hdd0")) {
		return nil
	}
	var out []string
	if ents, err := os.ReadDir(filepath.Join(d, "dev_hdd0", "game")); err == nil {
		for _, e := range ents {
			p := filepath.Join(d, "dev_hdd0", "game", e.Name())
			if e.IsDir() && estJeuPS3(p) {
				out = append(out, p)
			}
		}
	}
	out = append(out, cheminsGamesYML(filepath.Join(d, "config", "games.yml"))...)
	return out
}

// cheminsGamesYML : lignes « BLES01234: C:/Jeux/Mon jeu/ » du fichier games.yml de RPCS3.
func cheminsGamesYML(f string) []string {
	b, err := os.ReadFile(f)
	if err != nil {
		return nil
	}
	var out []string
	sc := bufio.NewScanner(bytes.NewReader(b))
	for sc.Scan() {
		l := strings.TrimSpace(sc.Text())
		i := strings.Index(l, ":")
		if i <= 0 || !reIDJeu.MatchString(strings.ToUpper(l[:i])) {
			continue
		}
		p := strings.Trim(strings.TrimSpace(l[i+1:]), `"'`)
		if p == "" {
			continue
		}
		p = filepath.Clean(filepath.FromSlash(p))
		if existe(p) && (estJeuPS3(p) || isoJouable(p)) {
			out = append(out, p)
		}
	}
	return out
}

// ---------- lancement ----------

// argsRPCS3 : « --no-gui [--fullscreen] <EBOOT.BIN> » (options vérifiées dans « rpcs3 --help », 0.0.43).
func argsRPCS3(j *JeuPS3, p Profil) []string {
	a := []string{"--no-gui"}
	if p.PleinEcran {
		a = append(a, "--fullscreen")
	}
	return append(a, j.Eboot)
}

// journalRPCS3 : RPCS3 réécrit log/RPCS3.log à chaque démarrage (fs::get_log_dir() = <dossier>/log/).
func journalRPCS3(dossier string) []string {
	return []string{filepath.Join(dossier, "log", "RPCS3.log"), filepath.Join(dossier, "RPCS3.log")}
}

// ---------- réglages par jeu (config/custom_configs/config_<ID>.yml) ----------

var reIDSur = regexp.MustCompile(`^[A-Z0-9_-]{4,16}$`)

func cheminConfigRPCS3(titleID string) string {
	return filepath.Join(dossierRPCS3(), "config", "custom_configs", "config_"+titleID+".yml")
}

// appliquerProfilRPCS3 : écrit ou modifie (ligne par ligne, sans toucher au reste) le fichier par jeu.
// Clé vérifiée dans rpcs3/Emu/system_config.h (0.0.43) : Video → Performance Overlay → Enabled.
func appliquerProfilRPCS3(titleID string, p Profil) error {
	titleID = strings.ToUpper(strings.TrimSpace(titleID))
	if !reIDSur.MatchString(titleID) {
		return nil
	}
	f := cheminConfigRPCS3(titleID)
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		return err
	}
	texte := ""
	if b, err := os.ReadFile(f); err == nil {
		texte = string(b)
		muConfig.Lock()
		dejaNous := config.RPCS3Fichiers[titleID] != ""
		muConfig.Unlock()
		if !dejaNous && !existe(f+".billypkg-original") {
			os.WriteFile(f+".billypkg-original", b, 0o644)
			marquerRPCS3(titleID, "fusionne")
		}
	} else {
		marquerRPCS3(titleID, "cree")
	}
	nouveau := ecrireYAML(texte, []string{"Video", "Performance Overlay", "Enabled"}, strconv.FormatBool(p.AfficherFPS))
	if nouveau == texte {
		return nil
	}
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, []byte(nouveau), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, f)
}

func marquerRPCS3(titleID, quoi string) {
	muConfig.Lock()
	if config.RPCS3Fichiers == nil {
		config.RPCS3Fichiers = map[string]string{}
	}
	if config.RPCS3Fichiers[titleID] == "" {
		config.RPCS3Fichiers[titleID] = quoi
	}
	muConfig.Unlock()
	sauverConfig()
}

func retirerProfilRPCS3(titleID string) {
	titleID = strings.ToUpper(titleID)
	if !reIDSur.MatchString(titleID) {
		return
	}
	muConfig.Lock()
	quoi := config.RPCS3Fichiers[titleID]
	delete(config.RPCS3Fichiers, titleID)
	muConfig.Unlock()
	f := cheminConfigRPCS3(titleID)
	switch quoi {
	case "cree":
		os.Remove(f)
	case "fusionne":
		if b, err := os.ReadFile(f + ".billypkg-original"); err == nil {
			os.WriteFile(f, b, 0o644)
			os.Remove(f + ".billypkg-original")
		}
	}
	sauverConfig()
}

// ecrireYAML : met « valeur » au chemin de clés (2 espaces par niveau, format de RPCS3), en créant ce qui
// manque, sans réécrire le reste du fichier.
func ecrireYAML(texte string, cles []string, valeur string) string {
	nl := "\n"
	if strings.Contains(texte, "\r\n") {
		nl = "\r\n"
	}
	lignes := strings.Split(strings.ReplaceAll(texte, "\r\n", "\n"), "\n")
	if len(lignes) > 0 && lignes[len(lignes)-1] == "" {
		lignes = lignes[:len(lignes)-1]
	}
	debut, fin := 0, len(lignes) // bloc courant
	for niveau, cle := range cles {
		ind := strings.Repeat("  ", niveau)
		trouve := -1
		for i := debut; i < fin; i++ {
			l := lignes[i]
			if strings.HasPrefix(l, ind+cle+":") && !strings.HasPrefix(l, ind+" ") {
				trouve = i
				break
			}
		}
		dernier := niveau == len(cles)-1
		if trouve < 0 {
			// on ajoute le reste du chemin à la fin du bloc
			var ajout []string
			for k := niveau; k < len(cles); k++ {
				pre := strings.Repeat("  ", k) + cles[k] + ":"
				if k == len(cles)-1 {
					pre += " " + valeur
				}
				ajout = append(ajout, pre)
			}
			lignes = append(lignes[:fin], append(ajout, lignes[fin:]...)...)
			return strings.Join(lignes, nl) + nl
		}
		if dernier {
			lignes[trouve] = ind + cle + ": " + valeur
			return strings.Join(lignes, nl) + nl
		}
		// fin du sous-bloc : première ligne non vide moins indentée que le niveau suivant
		sousInd := strings.Repeat("  ", niveau+1)
		j := trouve + 1
		for j < fin && (strings.TrimSpace(lignes[j]) == "" || strings.HasPrefix(lignes[j], sousInd)) {
			j++
		}
		debut, fin = trouve+1, j
	}
	return texte
}

// ---------- installation d'un pkg PS3 dans RPCS3 ----------

func installPS3EnCours() bool {
	muTravail.Lock()
	defer muTravail.Unlock()
	return travail != nil && travail.Etat == "en_cours" && travail.Type == TypePS3
}

var errRPCS3Absent = errors.New("RPCS3 n'est pas installé : installe-le dans Émulateurs")

func demarrerInstallPS3(info *Info) error {
	muTravail.Lock()
	if travail != nil && travail.Etat == "en_cours" {
		muTravail.Unlock()
		return fmt.Errorf("une extraction ou une installation est déjà en cours")
	}
	muTravail.Unlock()
	if info.Type != TypePS3 || info.EstDossier {
		return fmt.Errorf("ce n'est pas un paquet PS3")
	}
	if !info.Installable {
		if info.Probleme != "" {
			return fmt.Errorf("%s", info.Probleme)
		}
		return fmt.Errorf("ce paquet ne peut pas être installé")
	}
	e := emulateurParID("rpcs3")
	if e == nil || !e.Installe {
		return errRPCS3Absent
	}
	if r := raisonBlocageEmu("rpcs3"); r != "" {
		return fmt.Errorf("pas maintenant : %s", r)
	}
	besoin := info.TailleJeu + info.TailleJeu/20
	if besoin <= 0 {
		besoin = info.Taille
	}
	if libre, err := placeLibre(e.Dossier); err == nil && libre < besoin {
		return fmt.Errorf("pas assez de place sur le disque de RPCS3 : il faut environ %s, il reste %s", tailleLisible(besoin), tailleLisible(libre))
	}
	cible := filepath.Join(e.Dossier, "dev_hdd0", "game", strings.ToUpper(info.TitleID))
	if info.TitleID == "" {
		cible = filepath.Join(e.Dossier, "dev_hdd0", "game")
	}
	t := &Travail{
		ID: strconv.FormatInt(time.Now().UnixNano(), 36), Type: TypePS3, Titre: info.Titre, TitleID: info.TitleID,
		Source: info.Chemin, Sortie: cible, Etat: "en_cours", Phase: "Installation dans RPCS3", Reste: -1,
		Debut: time.Now().Unix(), CreeParMoi: info.TitleID != "" && !existe(cible), Emulateur: "rpcs3", Total: info.TailleJeu,
	}
	if t.Titre == "" {
		t.Titre = strings.TrimSuffix(filepath.Base(info.Chemin), filepath.Ext(info.Chemin))
	}
	avant := tailleDossier(cible)
	cmd := cache(exec.Command(e.Chemin, "--headless", "--installpkg", info.Chemin))
	cmd.Dir = e.Dossier
	var sortie bytes.Buffer
	cmd.Stdout, cmd.Stderr = &sortie, &sortie
	debut := time.Now()
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("RPCS3 n'a pas démarré : %v", err)
	}
	t.cmd = cmd
	muTravail.Lock()
	travail = t
	muTravail.Unlock()
	logf("installation PS3 %s → RPCS3 (%s)", info.Chemin, info.TitleID)
	go mesurerPS3(t, avant)
	go func() {
		err := cmd.Wait()
		time.Sleep(500 * time.Millisecond)
		terminerPS3(t, info, err, sortie.String(), debut)
	}()
	return nil
}

func mesurerPS3(t *Travail, avant int64) {
	var fen []echantillon
	for {
		time.Sleep(time.Second)
		muTravail.Lock()
		fini := t.Etat != "en_cours"
		muTravail.Unlock()
		if fini {
			return
		}
		ecrit := tailleDossier(t.Sortie) - avant
		if ecrit < 0 {
			ecrit = 0
		}
		fen = append(fen, echantillon{time.Now(), ecrit})
		if len(fen) > 6 {
			fen = fen[len(fen)-6:]
		}
		vit, fiable := vitesseGlissante(fen)
		muTravail.Lock()
		t.Fait = ecrit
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
		muTravail.Unlock()
	}
}

// journalRecent : le journal de RPCS3 s'il a été écrit depuis « depuis ».
func journalRecent(dossier string, depuis time.Time) string {
	for _, c := range journalRPCS3(dossier) {
		if st, err := os.Stat(c); err == nil && !st.ModTime().Before(depuis.Add(-2*time.Second)) {
			return string(finFichier(c, 2<<20))
		}
	}
	return ""
}

var reInstallOK = regexp.MustCompile(`Successfully installed (.+?) \(title_id=([^,]*), title=(.*?), version=([^)]*)\)`)

func terminerPS3(t *Travail, info *Info, errProc error, sortie string, debut time.Time) {
	rp := dossierRPCS3()
	journal := journalRecent(rp, debut)
	tout := sortie + "\n" + journal
	muTravail.Lock()
	t.Fin = time.Now().Unix()
	ok := reInstallOK.FindStringSubmatch(tout)
	switch {
	case t.annule:
		t.Etat, t.Message = "annule", "Installation annulée."
	case ok != nil && !strings.Contains(tout, "Failed to install") && !strings.Contains(tout, "Partially installed"):
		t.Etat, t.Pct, t.Reste, t.Phase = "fini", 100, 0, "Terminé"
		if ok[3] != "" {
			t.Titre = ok[3]
		}
		if id := strings.TrimSpace(ok[2]); reIDSur.MatchString(strings.ToUpper(id)) {
			t.TitleID = strings.ToUpper(id)
			t.Sortie = filepath.Join(rp, "dev_hdd0", "game", t.TitleID)
		}
		t.Fait = tailleDossier(t.Sortie)
		if estJeuPS3(t.Sortie) {
			t.DossierJeu = t.Sortie
			t.Message = "Installé dans RPCS3."
		} else {
			t.Message = "Installé dans RPCS3 (" + strings.ToLower(info.Categorie) + ") : il s'appliquera au jeu " + t.TitleID + "."
		}
		if info.Licence && !licencePresente(info.ContentID) {
			t.Message += " Ce contenu demande une licence (.rap) liée à un compte PSN : sans elle, RPCS3 ne pourra pas le lancer. BillyPKG ne fournit pas de licence."
		}
	default:
		t.Etat = "erreur"
		t.Message = traduireErreurPS3(tout, errProc)
	}
	t.Detail = strings.TrimSpace(extraireLignesInstall(tout))
	if errProc != nil && !t.annule {
		t.Detail += "\n(" + errProc.Error() + ")"
	}
	c := *t
	c.cmd = nil
	muTravail.Unlock()
	logf("installation PS3 %s : %s %s", c.Source, c.Etat, c.Message)
	ajouterHistorique(c)
}

// licencePresente : RPCS3 cherche les licences dans dev_hdd0/home/<utilisateur>/exdata/<ContentID>.rap.
func licencePresente(contentID string) bool {
	if contentID == "" {
		return false
	}
	home := filepath.Join(dossierRPCS3(), "dev_hdd0", "home")
	ents, _ := os.ReadDir(home)
	for _, e := range ents {
		if existe(filepath.Join(home, e.Name(), "exdata", contentID+".rap")) {
			return true
		}
	}
	return false
}

func extraireLignesInstall(s string) string {
	var garde []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		ll := strings.ToLower(l)
		if strings.Contains(ll, "pkg") || strings.Contains(ll, "install") || strings.Contains(ll, "error") || strings.Contains(ll, "fail") || strings.HasPrefix(l, "·F") || strings.HasPrefix(l, "·E") {
			garde = append(garde, strings.TrimRight(l, " \t"))
		}
	}
	if len(garde) > 40 {
		garde = garde[len(garde)-40:]
	}
	return strings.Join(garde, "\n")
}

func traduireErreurPS3(j string, errProc error) string {
	l := strings.ToLower(j)
	switch {
	case strings.Contains(l, "not enough space"), strings.Contains(l, "out of disk space"), strings.Contains(l, "no space"):
		return "Le disque de RPCS3 est plein. Libère de la place et réessaie."
	case strings.Contains(l, "partially installed"):
		return "L'installation s'est arrêtée en cours de route : une partie seulement a été copiée. Réessaie ; si ça recommence, le paquet est abîmé."
	case strings.Contains(l, "cannot install invalid package"), strings.Contains(l, "unknown pkg platform"), strings.Contains(l, "bad magic"), strings.Contains(l, "is not a pkg"):
		return "RPCS3 refuse ce paquet : son en-tête n'est pas valide (fichier abîmé ou pas un vrai pkg PS3)."
	case strings.Contains(l, "file is corrupted"), strings.Contains(l, "corrupt"), strings.Contains(l, "hash mismatch"), strings.Contains(l, "sha1"), strings.Contains(l, "data size"):
		return "Le paquet est abîmé ou incomplet. Retélécharge-le."
	case strings.Contains(l, "psp") && strings.Contains(l, "not supported"):
		return "Ce paquet est pour PSP/PS Vita : RPCS3 ne l'installe pas."
	case strings.Contains(l, "failed to install"):
		return "RPCS3 a refusé d'installer ce paquet (le détail technique est en dessous)."
	case errProc != nil:
		return "RPCS3 s'est arrêté pendant l'installation (" + errProc.Error() + ")."
	}
	return "RPCS3 n'a pas confirmé l'installation. Regarde le détail ci-dessous."
}

// ---------- firmware officiel ----------

var (
	listeFirmwarePS3 = "http://fus01.ps3.update.playstation.net/update/ps3/list/eu/ps3-updatelist.txt" // serveur de Sony
	reCDNFirmware    = regexp.MustCompile(`CDN=(http[^;\s]+/PS3UPDAT\.PUP)`)
	reVersFirmware   = regexp.MustCompile(`SystemSoftwareVersion=([\d.]+)`)
)

// urlFirmwareOfficiel : l'adresse du PS3UPDAT.PUP donnée par la liste officielle de Sony.
func urlFirmwareOfficiel() (string, string, error) {
	c := &http.Client{Timeout: 25 * time.Second}
	r, err := c.Get(listeFirmwarePS3)
	if err != nil {
		return "", "", fmt.Errorf("pas de connexion au serveur de Sony")
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
	m := reCDNFirmware.FindSubmatch(b)
	if m == nil {
		return "", "", fmt.Errorf("liste de Sony illisible")
	}
	u, err := url.Parse(string(m[1]))
	if err != nil || !strings.HasSuffix(u.Hostname(), ".ps3.update.playstation.net") {
		return "", "", fmt.Errorf("adresse de firmware inattendue : refusée")
	}
	v := ""
	if mv := reVersFirmware.FindSubmatch(b); mv != nil {
		v = strings.TrimRight(strings.TrimRight(string(mv[1]), "0"), ".")
	}
	return u.String(), v, nil
}

var etatFirmware struct {
	Etat    string  `json:"etat"` // "", téléchargement, installation, fini, erreur : …
	Progres float64 `json:"progres"`
}

func installerFirmwarePS3() (err error) {
	e := emulateurParID("rpcs3")
	if e == nil || !e.Installe {
		return errRPCS3Absent
	}
	if r := raisonBlocageEmu("rpcs3"); r != "" {
		return fmt.Errorf("pas maintenant : %s", r)
	}
	maj := func(s string, p float64) { muEmu.Lock(); etatFirmware.Etat, etatFirmware.Progres = s, p; muEmu.Unlock() }
	defer func() {
		if err != nil {
			maj("erreur : "+err.Error(), 0)
		}
	}()
	maj("téléchargement", 0)
	u, _, err := urlFirmwareOfficiel()
	if err != nil {
		return err
	}
	dl := filepath.Join(dossierLocal(), "telechargements")
	os.MkdirAll(dl, 0o755)
	pup := filepath.Join(dl, "PS3UPDAT.PUP")
	defer os.Remove(pup)
	c := &http.Client{Timeout: 30 * time.Minute}
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("User-Agent", "BillyPKG")
	r, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("téléchargement impossible")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("le serveur de Sony répond %s", r.Status)
	}
	f, err := os.Create(pup)
	if err != nil {
		return err
	}
	var lu int64
	buf := make([]byte, 256<<10)
	for {
		n, er := r.Body.Read(buf)
		if n > 0 {
			f.Write(buf[:n])
			lu += int64(n)
			if r.ContentLength > 0 {
				maj("téléchargement", float64(lu)/float64(r.ContentLength))
			}
			if lu > 1<<30 {
				f.Close()
				return fmt.Errorf("fichier anormalement gros : refusé")
			}
		}
		if er == io.EOF {
			break
		}
		if er != nil {
			f.Close()
			return fmt.Errorf("téléchargement interrompu")
		}
	}
	f.Close()
	if h, _ := os.ReadFile(pup); len(h) < 5 || string(h[:5]) != "SCEUF" {
		return fmt.Errorf("le fichier reçu n'est pas un firmware PS3 : refusé")
	}
	maj("installation", 1)
	ctx, fin := context.WithTimeout(context.Background(), 15*time.Minute)
	defer fin()
	cmd := cache(exec.CommandContext(ctx, e.Chemin, "--headless", "--installfw", pup))
	cmd.Dir = e.Dossier
	out, _ := cmd.CombinedOutput()
	if firmwarePS3(e.Dossier) == "" {
		logf("firmware PS3 : %s", out)
		return fmt.Errorf("RPCS3 n'a pas installé le firmware")
	}
	maj("fini", 1)
	logf("firmware PS3 installé : %s", firmwarePS3(e.Dossier))
	return nil
}
