package main

// Images disque PS3 (.iso, 1.2.1). RPCS3 0.0.43 lance un .iso directement (rpcs3/Loader/ISO.cpp :
// ISO déchiffré, 3k3y, ou Redump chiffré + sa clé .dkey/.key posée à côté par l'utilisateur).
// BillyPKG lit seulement la structure ISO9660 en clair (ECMA-119) pour trouver PARAM.SFO, ICON0.PNG et
// EBOOT.BIN, et regarde si leur contenu est lisible. Il ne déchiffre JAMAIS rien et ne fournit aucune clé :
// un ISO chiffré sans sa clé reçoit un message clair.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

const secteurISO = 2048

var (
	filigrane3k3yChiffre  = []byte("Encrypted 3K BLD")
	filigrane3k3yDechiffre = []byte("Dncrypted 3K BLD") // tel quel dans RPCS3 (« Dncrypted »)
)

// entreeISO : un fichier ou dossier d'un répertoire ISO9660.
type entreeISO struct {
	nom    string
	lba    uint32
	taille uint32
	dossier bool
}

// lireRepISO : les entrées d'un répertoire (enregistrements de longueur variable, jamais à cheval sur 2 secteurs).
func lireRepISO(f io.ReaderAt, lba, taille uint32) ([]entreeISO, error) {
	if taille > 4<<20 {
		taille = 4 << 20
	}
	b := make([]byte, taille)
	if _, err := f.ReadAt(b, int64(lba)*secteurISO); err != nil && err != io.EOF {
		return nil, err
	}
	var out []entreeISO
	for o := 0; o < len(b); {
		l := int(b[o])
		if l == 0 { // fin du secteur : on passe au suivant
			o = (o/secteurISO + 1) * secteurISO
			continue
		}
		if o+l > len(b) || l < 34 {
			break
		}
		r := b[o : o+l]
		nl := int(r[32])
		if 33+nl <= l {
			nom := string(r[33 : 33+nl])
			if i := strings.IndexByte(nom, ';'); i >= 0 {
				nom = nom[:i]
			}
			nom = strings.TrimSuffix(nom, ".")
			if nom != "\x00" && nom != "\x01" {
				out = append(out, entreeISO{nom, binary.LittleEndian.Uint32(r[2:]), binary.LittleEndian.Uint32(r[10:]), r[25]&2 != 0})
			}
		}
		o += l
	}
	return out, nil
}

// trouverISO : l'entrée au chemin donné (casse ignorée).
func trouverISO(f io.ReaderAt, racine entreeISO, chemin ...string) (entreeISO, bool) {
	cur := racine
	for _, p := range chemin {
		ents, err := lireRepISO(f, cur.lba, cur.taille)
		if err != nil {
			return entreeISO{}, false
		}
		trouve := false
		for _, e := range ents {
			if strings.EqualFold(e.nom, p) {
				cur, trouve = e, true
				break
			}
		}
		if !trouve {
			return entreeISO{}, false
		}
	}
	return cur, true
}

func lireFichierISO(f io.ReaderAt, e entreeISO, max uint32) []byte {
	n := e.taille
	if n > max {
		n = max
	}
	b := make([]byte, n)
	k, _ := f.ReadAt(b, int64(e.lba)*secteurISO)
	return b[:k]
}

var (
	errPasISO = errors.New("pas une image disque ISO9660")
	reIDSFB   = regexp.MustCompile(`[A-Z]{4}-?\d{5}`)
)

// isoJouable : image PS3 que RPCS3 peut lancer.
func isoJouable(p string) bool {
	if !estFichierISO(p) {
		return false
	}
	i := &Info{}
	analyserISO(p, i)
	return i.EbootDir != ""
}

// racineISO : enregistrement du répertoire racine dans le descripteur de volume primaire (secteur 16, « CD001 »).
func racineISO(f io.ReaderAt) (entreeISO, error) {
	pvd := make([]byte, secteurISO)
	if _, err := f.ReadAt(pvd, 16*secteurISO); err != nil {
		return entreeISO{}, errPasISO
	}
	if pvd[0] != 1 || string(pvd[1:6]) != "CD001" {
		return entreeISO{}, errPasISO
	}
	r := pvd[156 : 156+34]
	return entreeISO{nom: "/", lba: binary.LittleEndian.Uint32(r[2:]), taille: binary.LittleEndian.Uint32(r[10:]), dossier: true}, nil
}

// cleDisqueACote : la clé que l'utilisateur a posée à côté de son image (RPCS3 la cherche là).
func cleDisqueACote(iso string) bool {
	base := strings.TrimSuffix(iso, filepath.Ext(iso))
	return existe(base+".dkey") || existe(base+".key")
}

func estFichierISO(p string) bool {
	if !strings.EqualFold(filepath.Ext(p), ".iso") {
		return false
	}
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// analyserISO : image disque PS3 → fiche du jeu, lisible ou non.
func analyserISO(chemin string, info *Info) {
	info.ISO = true
	f, err := os.Open(chemin)
	if err != nil {
		info.Probleme = "Impossible d'ouvrir cette image disque. Elle est peut-être utilisée par un autre programme."
		return
	}
	defer f.Close()
	racine, err := racineISO(f)
	if err != nil {
		info.Probleme = "Ce fichier .iso n'est pas une image disque lisible (structure ISO9660 absente) : fichier abîmé ou pas une image de disque."
		return
	}
	sfb, okSFB := trouverISO(f, racine, "PS3_DISC.SFB")
	_, okJeu := trouverISO(f, racine, "PS3_GAME")
	if !okSFB && !okJeu {
		info.Probleme = "Cette image disque n'est pas un jeu PS3 (pas de PS3_DISC.SFB ni de dossier PS3_GAME). BillyPKG ne prend en charge que les images de disques PS3."
		return
	}
	info.Type, info.Emulateur = TypePS3, "rpcs3"
	info.Categorie = "Jeu (disque)"
	if okSFB { // PS3_DISC.SFB : « .SFB » puis des champs dont TITLE_ID = « BLES-01234 »
		b := lireFichierISO(f, sfb, 4096)
		if m := reIDSFB.Find(b); m != nil {
			info.TitleID = strings.ReplaceAll(string(m), "-", "")
		}
	}
	lisible := false
	if sfoE, ok := trouverISO(f, racine, "PS3_GAME", "PARAM.SFO"); ok {
		b := lireFichierISO(f, sfoE, 64<<10)
		if bytes.HasPrefix(b, []byte{0, 'P', 'S', 'F'}) {
			sfo := lireSFO(b)
			info.Titre = strings.TrimSpace(sfo["TITLE"])
			if sfo["TITLE_ID"] != "" {
				info.TitleID = sfo["TITLE_ID"]
			}
			info.Version = sfo["APP_VER"]
			if info.Version == "" {
				info.Version = sfo["VERSION"]
			}
			lisible = true
		}
	}
	ebootOK := false
	if e, ok := trouverISO(f, racine, "PS3_GAME", "USRDIR", "EBOOT.BIN"); ok {
		ebootOK = bytes.HasPrefix(lireFichierISO(f, e, 4), []byte("SCE\x00"))
	}
	if ic, ok := trouverISO(f, racine, "PS3_GAME", "ICON0.PNG"); ok && lisible {
		if b := lireFichierISO(f, ic, 8<<20); bytes.HasPrefix(b, []byte("\x89PNG")) {
			info.icone, info.Icone = b, true
		}
	}
	// filigrane 3k3y (offset 0xF70), comme RPCS3
	w := make([]byte, 16)
	f.ReadAt(w, 0xF70)
	chiffre3k3y := bytes.Equal(w, filigrane3k3yChiffre)
	st, _ := f.Stat()
	info.Taille, info.TailleJeu = st.Size(), st.Size()
	switch {
	case lisible && ebootOK:
		info.EbootDir = chemin
	case chiffre3k3y || cleDisqueACote(chemin):
		// RPCS3 lit lui-même ces images avec la clé qui les accompagne : BillyPKG n'y touche pas
		info.EbootDir = chemin
		info.Chiffre = true
		info.Detail = "Image chiffrée, lue par RPCS3 avec sa clé (" + map[bool]string{true: "format 3k3y", false: "fichier .dkey/.key à côté"}[chiffre3k3y] + ")."
	default:
		info.Chiffre = true
		info.Probleme = "Cette image disque est chiffrée : BillyPKG ne déchiffre pas les disques. Copie ton disque avec le guide officiel de RPCS3 (rpcs3.net → Quickstart), qui donne une image ou un dossier lisible."
		info.Detail = "Contenu illisible : PARAM.SFO ou EBOOT.BIN n'ont pas leur en-tête normal (disque Redump encore chiffré, sans clé)."
	}
	if info.Titre == "" {
		info.Titre = strings.TrimSuffix(filepath.Base(chemin), filepath.Ext(chemin))
	}
}
