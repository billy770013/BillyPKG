package main

// Lecture des en-têtes de paquets PS4 et PS5, sans outil externe.
//
//   PS5 : « \x7FFIH » (champs petit-boutistes) puis un conteneur CNT plus loin (gros-boutiste).
//   PS4 : le conteneur CNT est directement au début du fichier (gros-boutiste).
// Le CNT contient sce_sys/param.json (PS5) ou param.sfo (PS4) et l'icône, en clair.

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	TypePS4     = "PS4"
	TypePS5     = "PS5"
	TypeInconnu = "Inconnu"
)

var (
	magicFIH = []byte{0x7F, 'F', 'I', 'H'}
	magicCNT = []byte{0x7F, 'C', 'N', 'T'}
)

// Info : tout ce que l'écran montre d'un paquet ou d'un dossier.
type Info struct {
	Chemin        string `json:"chemin"`
	Nom           string `json:"nom"` // nom du fichier ou du dossier
	EstDossier    bool   `json:"estDossier"`
	Type          string `json:"type"`    // PS4 / PS5 / Inconnu
	Titre         string `json:"titre"`   // nom du jeu
	TitleID       string `json:"titleId"` // CUSA12345 / PPSA01234
	ContentID     string `json:"contentId"`
	Version       string `json:"version"`
	Categorie     string `json:"categorie"` // jeu, mise à jour, contenu additionnel…
	Taille        int64  `json:"taille"`    // taille du fichier (ou du dossier)
	TailleJeu     int64  `json:"tailleJeu"` // taille une fois extrait (si connue)
	NbFichiers    int    `json:"nbFichiers"`
	Officiel      bool   `json:"officiel"`      // pkg du commerce, chiffré : pas extractible
	Incomplet     bool   `json:"incomplet"`     // fichier plus court que ce qu'annonce l'en-tête
	EnUtilisation bool   `json:"enUtilisation"` // un autre programme écrit dedans (téléchargement en cours)
	Icone         bool   `json:"icone"`
	Extractible   bool   `json:"extractible"`
	Probleme      string `json:"probleme"`  // phrase claire, vide si tout va bien
	Detail        string `json:"detail"`    // détail technique (replié dans l'interface)
	Emulateur     string `json:"emulateur"` // kyty / shadps4 / ""
	EbootDir      string `json:"ebootDir"`  // dossier qui contient eboot.bin (dossiers déjà extraits)
	Installable   bool   `json:"installable"`  // pkg PS3 : s'installe dans RPCS3
	Licence       bool   `json:"licence"`      // pkg PS3 : demande une licence (.rap) pour être lancé
	DejaInstalle  bool   `json:"dejaInstalle"` // pkg PS3 : ce titre est déjà dans RPCS3
	ISO           bool   `json:"iso"`          // image disque PS3 (.iso), lancée telle quelle par RPCS3
	Chiffre       bool   `json:"chiffre"`      // image disque chiffrée
	Switch        bool   `json:"switch"`       // fichier de jeu Switch (.nsp, .xci…), lancé tel quel par Eden
	PS3           *InfoPS3 `json:"ps3,omitempty"`

	icone []byte
}

type cntEntree struct {
	id, nomOff, flags1, offset, taille uint32
}

type cnt struct {
	contentID string
	entrees   []cntEntree
	tailleCNT uint64
	base      int64
}

func (e cntEntree) chiffree() bool { return e.flags1&0x80000000 != 0 }

func lireAt(f io.ReaderAt, n int, off int64) ([]byte, error) {
	b := make([]byte, n)
	if _, err := f.ReadAt(b, off); err != nil {
		return nil, err
	}
	return b, nil
}

func cstr(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return strings.TrimSpace(string(b))
}

func lireCNT(f io.ReaderAt, base int64) (*cnt, error) {
	h, err := lireAt(f, 0x80, base)
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(h[:4], magicCNT) {
		return nil, fmt.Errorf("pas de conteneur CNT à %#x", base)
	}
	n := binary.BigEndian.Uint32(h[16:])
	table := binary.BigEndian.Uint32(h[24:])
	bodyOff := binary.BigEndian.Uint64(h[0x20:])
	bodySize := binary.BigEndian.Uint64(h[0x28:])
	if n == 0 || n > 4096 {
		return nil, fmt.Errorf("nombre d'entrées CNT invraisemblable (%d)", n)
	}
	t, err := lireAt(f, int(n)*0x20, base+int64(table))
	if err != nil {
		return nil, err
	}
	c := &cnt{contentID: cstr(h[0x40:0x64]), tailleCNT: bodyOff + bodySize, base: base}
	for i := 0; i < int(n); i++ {
		r := t[i*0x20:]
		c.entrees = append(c.entrees, cntEntree{
			id: binary.BigEndian.Uint32(r), nomOff: binary.BigEndian.Uint32(r[4:]),
			flags1: binary.BigEndian.Uint32(r[8:]), offset: binary.BigEndian.Uint32(r[16:]),
			taille: binary.BigEndian.Uint32(r[20:]),
		})
	}
	return c, nil
}

// lire : contenu d'une entrée en clair (nil si absente, chiffrée ou trop grosse).
func (c *cnt) lire(f io.ReaderAt, id uint32, max uint32) []byte {
	for _, e := range c.entrees {
		if e.id == id && e.taille > 0 && !e.chiffree() && e.taille <= max {
			b, err := lireAt(f, int(e.taille), c.base+int64(e.offset))
			if err == nil {
				return b
			}
		}
	}
	return nil
}

// ---------- param.json (PS5) ----------

func lireParamJSON(b []byte, info *Info) {
	var p map[string]any
	if json.Unmarshal(b, &p) != nil {
		return
	}
	s := func(k string) string {
		if v, ok := p[k].(string); ok {
			return v
		}
		return ""
	}
	if v := s("titleId"); v != "" {
		info.TitleID = v
	}
	if v := s("contentId"); v != "" && info.ContentID == "" {
		info.ContentID = v
	}
	if v := s("contentVersion"); v != "" {
		info.Version = v
	}
	if lp, ok := p["localizedParameters"].(map[string]any); ok {
		langs := []string{"fr-FR", "fr-CA"}
		if d, ok := lp["defaultLanguage"].(string); ok {
			langs = append(langs, d)
		}
		langs = append(langs, "en-US", "en-GB")
		for _, l := range langs {
			if m, ok := lp[l].(map[string]any); ok {
				if t, ok := m["titleName"].(string); ok && t != "" {
					info.Titre = t
					return
				}
			}
		}
		for _, v := range lp { // n'importe quelle langue
			if m, ok := v.(map[string]any); ok {
				if t, ok := m["titleName"].(string); ok && t != "" {
					info.Titre = t
					return
				}
			}
		}
	}
}

// ---------- param.sfo (PS4) ----------

func lireSFO(b []byte) map[string]string {
	out := map[string]string{}
	if len(b) < 20 || !bytes.Equal(b[:4], []byte{0, 'P', 'S', 'F'}) {
		return out
	}
	cles := binary.LittleEndian.Uint32(b[8:])
	donnees := binary.LittleEndian.Uint32(b[12:])
	n := binary.LittleEndian.Uint32(b[16:])
	for i := uint32(0); i < n && i < 256; i++ {
		o := 20 + i*16
		if int(o+16) > len(b) {
			break
		}
		ko := uint32(binary.LittleEndian.Uint16(b[o:]))
		fmtv := binary.LittleEndian.Uint16(b[o+2:])
		l := binary.LittleEndian.Uint32(b[o+4:])
		do := binary.LittleEndian.Uint32(b[o+12:])
		ks, ds := int(cles+ko), int(donnees+do)
		if ks >= len(b) || ds+int(l) > len(b) {
			continue
		}
		k := cstr(b[ks:])
		switch fmtv {
		case 0x0404:
			if l >= 4 {
				out[k] = fmt.Sprint(binary.LittleEndian.Uint32(b[ds:]))
			}
		default:
			out[k] = cstr(b[ds : ds+int(l)])
		}
	}
	return out
}

func categoriePS4(c string) string {
	switch {
	case c == "gd":
		return "Jeu"
	case c == "gp":
		return "Mise à jour"
	case c == "ac":
		return "Contenu additionnel"
	case strings.HasPrefix(c, "g"):
		return "Jeu"
	}
	return ""
}

// ---------- analyse d'un fichier ----------

func analyserFichier(chemin string) *Info {
	info := &Info{Chemin: chemin, Nom: filepath.Base(chemin), Type: TypeInconnu}
	st, err := os.Stat(chemin)
	if err != nil {
		info.Probleme = "Fichier introuvable. Il a peut-être été déplacé ou supprimé."
		info.Detail = err.Error()
		return info
	}
	if st.IsDir() {
		return analyserDossier(chemin)
	}
	if estFichierISO(chemin) {
		analyserISO(chemin, info)
		return info
	}
	if estFichierSwitch(chemin) {
		analyserSwitch(chemin, info)
		return info
	}
	info.Taille = st.Size()
	info.EnUtilisation = ecritureEnCours(chemin)
	low := strings.ToLower(chemin)
	for _, ext := range []string{".part", ".!qb", ".crdownload", ".download", ".partial", ".!ut", ".tmp"} {
		if strings.HasSuffix(low, ext) {
			info.EnUtilisation = true
		}
	}
	f, err := os.Open(chemin)
	if err != nil {
		info.Probleme = "Impossible d'ouvrir ce fichier. Il est peut-être utilisé par un autre programme."
		info.Detail = err.Error()
		return info
	}
	defer f.Close()
	h, err := lireAt(f, 0x100, 0)
	if err != nil {
		info.Probleme = "Ce fichier est trop petit pour être un paquet PlayStation."
		info.Detail = err.Error()
		return info
	}
	switch {
	case bytes.Equal(h[:4], magicFIH):
		info.Type, info.Emulateur = TypePS5, "kyty"
		analyserPS5(f, h, info)
	case bytes.Equal(h[:4], magicCNT):
		info.Type, info.Emulateur = TypePS4, "shadps4"
		analyserPS4(f, info)
	case bytes.Equal(h[:4], magicPKG3):
		analyserPS3(f, info)
	default:
		info.Probleme = "Ce fichier n'est pas un paquet PS3, PS4 ni PS5, ni un jeu Switch (.nsp, .xci, .nca, .nro, .nso)."
		info.Detail = fmt.Sprintf("En-tête lu : % X (attendu 7F 50 4B 47 pour PS3, 7F 43 4E 54 pour PS4 ou 7F 46 49 48 pour PS5).", h[:4])
		return info
	}
	if info.EnUtilisation && info.Probleme == "" {
		info.Probleme = "Ce fichier est encore en cours d'écriture, sans doute un téléchargement pas fini. Attends qu'il soit terminé."
		info.Extractible, info.Installable = false, false
	}
	return info
}

func analyserPS5(f *os.File, h []byte, info *Info) {
	pfsOff := binary.LittleEndian.Uint64(h[0x10:])
	pfsSize := binary.LittleEndian.Uint64(h[0x18:])
	cntOff := binary.LittleEndian.Uint64(h[0x58:])
	info.Officiel = h[5] != 0
	if cntOff > 0 && int64(cntOff) < info.Taille {
		if c, err := lireCNT(f, int64(cntOff)); err == nil {
			info.ContentID = c.contentID
			if b := c.lire(f, 0x2000, 4<<20); b != nil {
				lireParamJSON(b, info)
			}
			if b := c.lire(f, 0x1200, 8<<20); len(b) > 8 && bytes.HasPrefix(b, []byte("\x89PNG")) {
				info.icone, info.Icone = b, true
			}
		} else {
			info.Detail = err.Error()
		}
	}
	if info.TitleID == "" {
		info.TitleID = titleIDDepuis(info.ContentID)
	}
	if info.Categorie == "" {
		info.Categorie = "Jeu"
	}
	fin := pfsOff + pfsSize
	switch {
	case info.Officiel:
		info.Probleme = "C'est un pkg officiel (chiffré par Sony). Aucun outil PC ne peut l'extraire : il ne s'ouvre que sur une PS5."
		info.Detail = fmt.Sprintf("Octet de signature : %#02x (0x00 = paquet de développement ou fpkg, lisible).", h[5])
	case pfsOff == 0 || fin < pfsOff:
		info.Probleme = "L'en-tête de ce paquet est abîmé."
		info.Detail = fmt.Sprintf("PFS %#x+%#x", pfsOff, pfsSize)
	case int64(fin) > info.Taille:
		info.Incomplet = true
		info.Probleme = fmt.Sprintf("Ce fichier est incomplet : il manque %s. Le téléchargement n'est sans doute pas terminé.", tailleLisible(int64(fin)-info.Taille))
		info.Detail = fmt.Sprintf("Le paquet annonce au moins %d octets, le fichier en fait %d.", fin, info.Taille)
	default:
		info.Extractible = true
	}
}

func analyserPS4(f *os.File, info *Info) {
	c, err := lireCNT(f, 0)
	if err != nil {
		info.Probleme = "L'en-tête de ce paquet PS4 est illisible."
		info.Detail = err.Error()
		return
	}
	info.ContentID = c.contentID
	if b, err := lireAt(f, 0x440, 0); err == nil {
		attendu := int64(binary.BigEndian.Uint64(b[0x430:]))
		info.NbFichiers = int(binary.BigEndian.Uint32(b[0x0C:]))
		if attendu > 0 && attendu > info.Taille {
			info.Incomplet = true
			info.Probleme = fmt.Sprintf("Ce fichier est incomplet : il manque %s. Le téléchargement n'est sans doute pas terminé.", tailleLisible(attendu-info.Taille))
			info.Detail = fmt.Sprintf("L'en-tête annonce %d octets, le fichier en fait %d.", attendu, info.Taille)
		}
		// 0x7C : type de pkg ; une valeur non nulle à 0x77 (pkg_flags) fréquente sur les officiels
	}
	if b := c.lire(f, 0x1000, 1<<20); b != nil {
		sfo := lireSFO(b)
		info.Titre = sfo["TITLE"]
		info.TitleID = sfo["TITLE_ID"]
		info.Version = sfo["APP_VER"]
		info.Categorie = categoriePS4(sfo["CATEGORY"])
	}
	if b := c.lire(f, 0x1200, 8<<20); len(b) > 8 && bytes.HasPrefix(b, []byte("\x89PNG")) {
		info.icone, info.Icone = b, true
	}
	if info.TitleID == "" {
		info.TitleID = titleIDDepuis(info.ContentID)
	}
	if info.Categorie == "" {
		info.Categorie = "Jeu"
	}
	if !info.Incomplet {
		info.Extractible = true
	}
}

// titleIDDepuis : « UP1004-CUSA00419_00-… » → « CUSA00419 ».
func titleIDDepuis(cid string) string {
	parts := strings.Split(cid, "-")
	if len(parts) >= 2 {
		t := strings.SplitN(parts[1], "_", 2)[0]
		if len(t) == 9 {
			return t
		}
	}
	return ""
}

// ---------- dossiers déjà extraits ----------

// trouverJeu : cherche un dossier de jeu (eboot.bin + sce_sys) dans dir ou un niveau en dessous.
// trouverJeu : le dossier du jeu (eboot.bin + sce_sys/param.*) : dir lui-même, son seul sous-dossier
// de jeu (app0, CUSA…, PPSA…) ou, un niveau plus bas, son seul jeu.
func trouverJeu(dir string) string {
	if estFichierISO(dir) {
		if isoJouable(dir) {
			return dir
		}
		return ""
	}
	if estFichierSwitch(dir) {
		if switchJouable(dir) {
			return dir
		}
		return ""
	}
	if estJeu(dir) {
		return dir
	}
	// Un dossier qui contient plusieurs jeux est une collection, pas un jeu : on ne choisit pas au hasard.
	sous := sousDossiers(dir)
	var n1 []string
	for _, s := range sous {
		if estJeu(s) {
			n1 = append(n1, s)
		}
	}
	if len(n1) > 0 {
		if len(n1) == 1 {
			return n1[0]
		}
		return ""
	}
	var n2 []string
	for _, s := range sous {
		for _, s2 := range sousDossiers(s) {
			if estJeu(s2) {
				n2 = append(n2, s2)
			}
		}
		if len(n2) > 1 {
			return ""
		}
	}
	if len(n2) == 1 {
		return n2[0]
	}
	return ""
}

var reIDJeu = regexp.MustCompile(`^[A-Z]{4}\d{5}`)

func analyserDossier(dir string) *Info {
	if estFichierISO(dir) { // un jeu de la bibliothèque peut être une image disque
		info := &Info{Chemin: dir, Nom: filepath.Base(dir), Type: TypeInconnu}
		analyserISO(dir, info)
		return info
	}
	if estFichierSwitch(dir) { // un jeu Switch de la bibliothèque est un fichier
		info := &Info{Chemin: dir, Nom: filepath.Base(dir), Type: TypeInconnu}
		analyserSwitch(dir, info)
		return info
	}
	info := &Info{Chemin: dir, Nom: filepath.Base(dir), EstDossier: true, Type: TypeInconnu}
	jeu := trouverJeu(dir)
	if jeu == "" {
		info.Probleme = raisonPasJeu(dir)
		return info
	}
	if j := jeuPS3(jeu); j != nil {
		analyserDossierPS3(j, info)
	} else if b, err := os.ReadFile(filepath.Join(jeu, "sce_sys", "param.json")); err == nil {
		info.EbootDir = jeu
		info.Type, info.Emulateur = TypePS5, "kyty"
		lireParamJSON(b, info)
		info.Extractible = true // pkg-to-anyps5 accepte un dossier (prépare source/ pour AnyPS5)
	} else if b, err := os.ReadFile(filepath.Join(jeu, "sce_sys", "param.sfo")); err == nil {
		info.EbootDir = jeu
		info.Type, info.Emulateur = TypePS4, "shadps4"
		sfo := lireSFO(b)
		info.Titre, info.TitleID, info.Version = sfo["TITLE"], sfo["TITLE_ID"], sfo["APP_VER"]
		info.Categorie = categoriePS4(sfo["CATEGORY"])
	}
	if b, err := os.ReadFile(filepath.Join(jeu, "sce_sys", "icon0.png")); err == nil && len(b) < 8<<20 && info.Type != TypePS3 {
		info.icone, info.Icone = b, true
	}
	var total int64
	n := 0
	filepath.WalkDir(jeu, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			if i, e := d.Info(); e == nil {
				total += i.Size()
				n++
			}
		}
		return nil
	})
	info.Taille, info.TailleJeu, info.NbFichiers = total, total, n
	return info
}

func existe(p string) bool { _, err := os.Stat(p); return err == nil }

// ---------- liste des fichiers d'un paquet PS5 (sortie de « pkg-to-anyps5 --list ») ----------

type FichierListe struct {
	Taille int64  `json:"taille"` // -1 = entrée chiffrée, non extractible
	Chemin string `json:"chemin"`
}

type Liste struct {
	ContentID string         `json:"contentId"`
	Fichiers  []FichierListe `json:"fichiers"`
	Total     int64          `json:"total"`
}

// lireListe : « content ID  X » puis des lignes « <taille alignée>  <chemin> ».
func lireListe(sortie string) Liste {
	var l Liste
	for _, ligne := range strings.Split(strings.ReplaceAll(sortie, "\r", ""), "\n") {
		if strings.HasPrefix(ligne, "content ID") {
			l.ContentID = strings.TrimSpace(strings.TrimPrefix(ligne, "content ID"))
			continue
		}
		t := strings.TrimLeft(ligne, " ")
		i := strings.Index(t, "  ")
		if i <= 0 {
			continue
		}
		taille, chemin := t[:i], strings.TrimSpace(t[i:])
		if chemin == "" {
			continue
		}
		if taille == "-" {
			l.Fichiers = append(l.Fichiers, FichierListe{-1, strings.TrimSuffix(chemin, " (encrypted CNT entry, not extractable)")})
			continue
		}
		var n int64
		if _, err := fmt.Sscan(taille, &n); err != nil {
			continue
		}
		l.Fichiers = append(l.Fichiers, FichierListe{n, chemin})
		l.Total += n
	}
	sort.SliceStable(l.Fichiers, func(a, b int) bool { return l.Fichiers[a].Chemin < l.Fichiers[b].Chemin })
	return l
}

// listeDossier : la même liste pour un dossier déjà extrait (ou un résultat d'extraction).
func listeDossier(dir string, max int) Liste {
	var l Liste
	filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return nil
		}
		i, e := d.Info()
		if e != nil {
			return nil
		}
		l.Total += i.Size()
		if len(l.Fichiers) < max {
			rel, _ := filepath.Rel(dir, p)
			l.Fichiers = append(l.Fichiers, FichierListe{i.Size(), filepath.ToSlash(rel)})
		}
		return nil
	})
	return l
}

func tailleLisible(n int64) string {
	if n < 0 {
		return "—"
	}
	u := []string{"o", "Ko", "Mo", "Go", "To"}
	f := float64(n)
	i := 0
	for f >= 1024 && i < len(u)-1 {
		f /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d o", n)
	}
	if f < 10 {
		return strings.Replace(fmt.Sprintf("%.2f %s", f, u[i]), ".", ",", 1)
	}
	return strings.Replace(fmt.Sprintf("%.1f %s", f, u[i]), ".", ",", 1)
}

var errAnnule = errors.New("annulé")
