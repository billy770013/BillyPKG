package main

// Extraction NATIVE des paquets PS4 (fpkg), sans outil externe.
//
// Le contenu d'un paquet PS4 est chiffré. La chaîne complète est :
//
//   1. l'identifiant du contenu + un code (32 zéros pour les paquets homebrew)
//      donnent la clé maîtresse EKPFS ;
//   2. EKPFS + une graine lue dans le paquet donnent deux clés AES ;
//   3. l'image est chiffrée en AES-128-XTS par secteurs de 4 Ko ;
//   4. une fois déchiffrée, elle contient une couche « PFSC » dont les blocs
//      sont compressés en zlib ;
//   5. dedans se trouve le vrai système de fichiers : un superbloc, une table
//      d'inodes, et des répertoires.
//
// Tout est lu à la demande : on ne charge jamais le jeu entier en mémoire.

import (
	"bytes"
	"compress/zlib"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	pfsMagiePKG    = 0x7F434E54
	pfsSecteur     = 0x1000
	pfsMagieSuper  = 20130315
	pfsTailleInode = 0xA8
	pfsTypeFichier = 2
	pfsTypeDossier = 3
)

// ---------- 1. les clés ----------

// pfsDeriverCle : SHA256( SHA256(BE32(index)) ‖ SHA256(contentID sur 48 octets) ‖ code )
func pfsDeriverCle(contentID string, code []byte, index uint32) []byte {
	var be [4]byte
	binary.BigEndian.PutUint32(be[:], index)
	di := sha256.Sum256(be[:])
	cid := make([]byte, 48)
	copy(cid, contentID)
	dc := sha256.Sum256(cid)
	h := sha256.New()
	h.Write(di[:])
	h.Write(dc[:])
	h.Write(code)
	return h.Sum(nil)
}

// pfsClesXTS : HMAC-SHA256(EKPFS, LE32(1) ‖ graine) → clé de tweak + clé de données
func pfsClesXTS(ekpfs, graine []byte) (tweak, data []byte) {
	m := make([]byte, 4+len(graine))
	binary.LittleEndian.PutUint32(m[:4], 1)
	copy(m[4:], graine)
	h := hmac.New(sha256.New, ekpfs)
	h.Write(m)
	s := h.Sum(nil)
	return s[0:16], s[16:32]
}

// ---------- 2. l'image chiffrée, lue à la demande ----------

type imagePFS struct {
	f          *os.File
	base       int64 // début de l'image dans le paquet
	taille     int64
	bTweak     cipher.Block
	bData      cipher.Block
	clairsDeb  int64 // nombre de secteurs en clair au début (le superbloc)
	tailleBloc int64
}

func (im *imagePFS) dechiffrerSecteur(buf []byte, num int64) {
	var tw [16]byte
	binary.LittleEndian.PutUint64(tw[:8], uint64(num))
	im.bTweak.Encrypt(tw[:], tw[:])
	var bloc [16]byte
	for o := 0; o+16 <= len(buf); o += 16 {
		for i := 0; i < 16; i++ {
			bloc[i] = buf[o+i] ^ tw[i]
		}
		im.bData.Decrypt(bloc[:], bloc[:])
		for i := 0; i < 16; i++ {
			buf[o+i] = bloc[i] ^ tw[i]
		}
		report := byte(0)
		for i := 0; i < 16; i++ {
			n := tw[i]<<1 | report
			report = tw[i] >> 7
			tw[i] = n
		}
		if report != 0 {
			tw[0] ^= 0x87
		}
	}
}

// lire : n octets en clair à partir de off (relatif au début de l'image).
func (im *imagePFS) lire(off, n int64) ([]byte, error) {
	if off < 0 || n < 0 || off+n > im.taille {
		return nil, fmt.Errorf("lecture hors de l'image (%d+%d > %d)", off, n, im.taille)
	}
	sDeb := off / pfsSecteur
	sFin := (off + n + pfsSecteur - 1) / pfsSecteur
	brut := make([]byte, (sFin-sDeb)*pfsSecteur)
	if _, err := im.f.ReadAt(brut, im.base+sDeb*pfsSecteur); err != nil && err != io.EOF {
		return nil, err
	}
	for s := sDeb; s < sFin; s++ {
		if s >= im.clairsDeb {
			im.dechiffrerSecteur(brut[(s-sDeb)*pfsSecteur:(s-sDeb+1)*pfsSecteur], s)
		}
	}
	d := off - sDeb*pfsSecteur
	return brut[d : d+n], nil
}

// ---------- 3. la couche PFSC (blocs compressés) ----------

type couchePFSC struct {
	im         *imagePFS
	base       int64 // offset du PFSC dans l'image
	tailleBloc int64
	carte      []uint64
}

func (c *couchePFSC) nbBlocs() int { return len(c.carte) - 1 }

func (c *couchePFSC) bloc(i int) ([]byte, error) {
	if i < 0 || i >= c.nbBlocs() {
		return nil, fmt.Errorf("bloc %d hors limites", i)
	}
	d, f := int64(c.carte[i]), int64(c.carte[i+1])
	if d == 0 && f == 0 {
		return make([]byte, c.tailleBloc), nil
	}
	if f <= d {
		return nil, fmt.Errorf("bloc %d : bornes incohérentes", i)
	}
	brut, err := c.im.lire(c.base+d, f-d)
	if err != nil {
		return nil, err
	}
	if int64(len(brut)) >= c.tailleBloc {
		return brut[:c.tailleBloc], nil
	}
	r, err := zlib.NewReader(bytes.NewReader(brut))
	if err != nil {
		return nil, fmt.Errorf("bloc %d : %v", i, err)
	}
	defer r.Close()
	var out bytes.Buffer
	out.Grow(int(c.tailleBloc))
	if _, err := io.Copy(&out, r); err != nil {
		return nil, fmt.Errorf("bloc %d, décompression : %v", i, err)
	}
	return out.Bytes(), nil
}

// ---------- 4. le système de fichiers interne ----------

type inodePFS struct {
	mode   uint16
	taille int64
	blocs  uint32
	loc    uint32
}

type entreePFS struct {
	ino uint32
	typ uint32
	nom string
}

type fichierPFS struct {
	chemin string
	ino    uint32
	taille int64
}

func lireEntreesPFS(bloc []byte) []entreePFS {
	var out []entreePFS
	for p := 0; p+16 <= len(bloc); {
		ino := binary.LittleEndian.Uint32(bloc[p : p+4])
		typ := binary.LittleEndian.Uint32(bloc[p+4 : p+8])
		lnom := int(binary.LittleEndian.Uint32(bloc[p+8 : p+12]))
		lent := int(binary.LittleEndian.Uint32(bloc[p+12 : p+16]))
		if lent < 16 || lent > 280 || p+lent > len(bloc) || lnom < 0 || p+16+lnom > len(bloc) {
			break
		}
		if typ == pfsTypeFichier || typ == pfsTypeDossier {
			out = append(out, entreePFS{ino: ino, typ: typ, nom: string(bloc[p+16 : p+16+lnom])})
		}
		p += lent
	}
	return out
}

// nomSur : refuse les noms qui sortiraient du dossier de destination.
func nomSur(n string) bool {
	if n == "" || n == "." || n == ".." || strings.ContainsAny(n, `/\`) {
		return false
	}
	return !strings.Contains(n, "..")
}

// ---------- 5. ouverture complète d'un paquet ----------

type paquetPS4 struct {
	f         *os.File
	contentID string
	pfsc      *couchePFSC
	interne   []byte // superbloc + table d'inodes (le reste est lu à la demande)
	tbInterne int
	inodes    []inodePFS
	fichiers  []fichierPFS
}

func (p *paquetPS4) Close() {
	if p.f != nil {
		p.f.Close()
	}
}

// blocInterne : rend le bloc logique n du système de fichiers interne.
func (p *paquetPS4) blocInterne(n int) ([]byte, error) { return p.pfsc.bloc(n) }

func ouvrirPaquetPS4(chemin string) (*paquetPS4, error) {
	f, err := os.Open(chemin)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			f.Close()
		}
	}()

	tete := make([]byte, 0x500)
	if _, err := f.ReadAt(tete, 0); err != nil {
		return nil, fmt.Errorf("paquet trop court ou illisible")
	}
	if binary.BigEndian.Uint32(tete[0:4]) != pfsMagiePKG {
		return nil, fmt.Errorf("ce fichier n'est pas un paquet PS4")
	}
	contentID := string(bytes.TrimRight(tete[0x40:0x40+36], "\x00"))
	base := int64(binary.BigEndian.Uint64(tete[0x410:0x418]))
	taille := int64(binary.BigEndian.Uint64(tete[0x418:0x420]))
	if base <= 0 || taille <= 0 {
		return nil, fmt.Errorf("ce paquet ne contient pas d'image de jeu")
	}

	// graine : 16 octets en clair au début de l'image
	graine := make([]byte, 16)
	if _, err := f.ReadAt(graine, base+0x370); err != nil {
		return nil, fmt.Errorf("graine illisible : %v", err)
	}

	code := bytes.Repeat([]byte("0"), 32) // code des paquets homebrew
	ekpfs := pfsDeriverCle(contentID, code, 1)
	ct, cd := pfsClesXTS(ekpfs, graine)
	bt, err := aes.NewCipher(ct)
	if err != nil {
		return nil, err
	}
	bd, err := aes.NewCipher(cd)
	if err != nil {
		return nil, err
	}
	im := &imagePFS{f: f, base: base, taille: taille, bTweak: bt, bData: bd, clairsDeb: 1 << 30}

	// Le superbloc est en clair. On y lit la taille de bloc, qui dit combien de
	// secteurs restent en clair au début.
	sb, err := im.lire(0, pfsSecteur)
	if err != nil {
		return nil, err
	}
	if binary.LittleEndian.Uint64(sb[8:16]) != pfsMagieSuper {
		return nil, fmt.Errorf("superbloc introuvable : paquet chiffré d'une autre façon (jeu du commerce ?)")
	}
	tbImage := int64(binary.LittleEndian.Uint32(sb[0x20:0x24]))
	if tbImage < pfsSecteur || tbImage > 0x200000 {
		return nil, fmt.Errorf("taille de bloc invalide (0x%x)", tbImage)
	}
	im.tailleBloc = tbImage
	if binary.LittleEndian.Uint16(sb[0x1C:0x1E])&0x4 != 0 {
		im.clairsDeb = tbImage / pfsSecteur // chiffré : seul le premier bloc reste clair
	}

	// On cherche la couche PFSC, alignée sur la taille de bloc.
	var pfscOff int64 = -1
	for o := tbImage; o < taille && o < 64<<20; o += tbImage {
		m, err := im.lire(o, 4)
		if err != nil {
			break
		}
		if string(m) == "PFSC" {
			pfscOff = o
			break
		}
	}
	if pfscOff < 0 {
		return nil, fmt.Errorf("couche PFSC introuvable : format de paquet non géré")
	}
	ent, err := im.lire(pfscOff, 0x30)
	if err != nil {
		return nil, err
	}
	le64 := func(b []byte, o int) int64 { return int64(binary.LittleEndian.Uint64(b[o : o+8])) }
	tbPFSC := le64(ent, 0x10)
	offCarte := le64(ent, 0x18)
	longueur := le64(ent, 0x28)
	if tbPFSC <= 0 || longueur <= 0 {
		return nil, fmt.Errorf("en-tête PFSC incohérent")
	}
	nb := int(longueur / tbPFSC)
	brutCarte, err := im.lire(pfscOff+offCarte, int64(nb+1)*8)
	if err != nil {
		return nil, fmt.Errorf("carte des blocs illisible : %v", err)
	}
	carte := make([]uint64, nb+1)
	for i := range carte {
		carte[i] = binary.LittleEndian.Uint64(brutCarte[i*8 : i*8+8])
	}
	p := &paquetPS4{f: f, contentID: contentID,
		pfsc: &couchePFSC{im: im, base: pfscOff, tailleBloc: tbPFSC, carte: carte}}

	// superbloc interne
	b0, err := p.blocInterne(0)
	if err != nil {
		return nil, fmt.Errorf("premier bloc illisible : %v", err)
	}
	if binary.LittleEndian.Uint64(b0[8:16]) != pfsMagieSuper {
		return nil, fmt.Errorf("système de fichiers interne non reconnu")
	}
	p.tbInterne = int(binary.LittleEndian.Uint32(b0[0x20:0x24]))
	nbInodes := int(binary.LittleEndian.Uint64(b0[0x30:0x38]))
	if p.tbInterne <= 0 || nbInodes <= 0 || nbInodes > 2_000_000 {
		return nil, fmt.Errorf("superbloc interne incohérent (%d inodes)", nbInodes)
	}

	// table d'inodes : elle suit le superbloc, un inode ne chevauche jamais deux blocs
	parBloc := p.tbInterne / pfsTailleInode
	nbBlocsInodes := (nbInodes + parBloc - 1) / parBloc
	p.inodes = make([]inodePFS, 0, nbInodes)
	for b := 1; b <= nbBlocsInodes && len(p.inodes) < nbInodes; b++ {
		blk, err := p.blocInterne(b)
		if err != nil {
			return nil, fmt.Errorf("table d'inodes : %v", err)
		}
		for o := 0; o+pfsTailleInode <= len(blk) && len(p.inodes) < nbInodes; o += pfsTailleInode {
			p.inodes = append(p.inodes, inodePFS{
				mode:   binary.LittleEndian.Uint16(blk[o : o+2]),
				taille: int64(binary.LittleEndian.Uint64(blk[o+8 : o+16])),
				blocs:  binary.LittleEndian.Uint32(blk[o+96 : o+100]),
				loc:    binary.LittleEndian.Uint32(blk[o+100 : o+104]),
			})
		}
	}
	if err := p.construireListe(); err != nil {
		return nil, err
	}
	ok = true
	return p, nil
}

// construireListe : descend l'arborescence depuis la racine.
func (p *paquetPS4) construireListe() error {
	vus := map[uint32]bool{}
	var descendre func(ino uint32, prefixe string, prof int) error
	descendre = func(ino uint32, prefixe string, prof int) error {
		if prof > 32 || vus[ino] || int(ino) >= len(p.inodes) {
			return nil
		}
		vus[ino] = true
		nd := p.inodes[ino]
		for b := uint32(0); b < nd.blocs; b++ {
			blk, err := p.blocInterne(int(nd.loc) + int(b))
			if err != nil {
				return err
			}
			for _, e := range lireEntreesPFS(blk) {
				if !nomSur(e.nom) {
					continue
				}
				chemin := e.nom
				if prefixe != "" {
					chemin = prefixe + "/" + e.nom
				}
				if e.typ == pfsTypeDossier {
					suite := chemin
					if e.nom == "uroot" { // racine technique : n'apparaît pas dans les chemins
						suite = prefixe
					}
					if err := descendre(e.ino, suite, prof+1); err != nil {
						return err
					}
				} else if int(e.ino) < len(p.inodes) {
					p.fichiers = append(p.fichiers, fichierPFS{chemin: chemin, ino: e.ino, taille: p.inodes[e.ino].taille})
				}
			}
		}
		return nil
	}
	if err := descendre(0, "", 0); err != nil {
		return err
	}
	if len(p.fichiers) == 0 {
		return fmt.Errorf("aucun fichier trouvé dans le paquet")
	}
	return nil
}

// ecrireFichier : sort un fichier sur le disque.
func (p *paquetPS4) ecrireFichier(fi fichierPFS, dest string) error {
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dest)
	if err != nil {
		return err
	}
	defer out.Close()
	nd := p.inodes[fi.ino]
	reste := nd.taille
	for b := uint32(0); b < nd.blocs && reste > 0; b++ {
		blk, err := p.blocInterne(int(nd.loc) + int(b))
		if err != nil {
			return err
		}
		m := blk
		if int64(len(m)) > reste {
			m = m[:reste]
		}
		if _, err := out.Write(m); err != nil {
			return err
		}
		reste -= int64(len(m))
	}
	return nil
}

// ---------- 6. ce que le reste de BillyPKG appelle ----------

// extrairePS4Natif sort tout le contenu d'un paquet PS4 dans un dossier.
// Elle écrit son avancement dans journal, au même format que l'ancien outil
// externe, pour que l'affichage de la fenêtre n'ait pas à changer.
func extrairePS4Natif(source, sortie string, journal io.Writer, stop <-chan struct{}) error {
	p, err := ouvrirPaquetPS4(source)
	if err != nil {
		return err
	}
	defer p.Close()

	racine := filepath.Join(sortie, titreIDDepuisContentID(p.contentID))
	n := len(p.fichiers)
	fmt.Fprintf(journal, "Package %s, %d files\n", p.contentID, n)
	for i, fi := range p.fichiers {
		select {
		case <-stop:
			return fmt.Errorf("extraction annulée")
		default:
		}
		dest := filepath.Join(racine, filepath.FromSlash(fi.chemin))
		// garde-fou : jamais hors du dossier de destination
		if !strings.HasPrefix(filepath.Clean(dest)+string(os.PathSeparator),
			filepath.Clean(racine)+string(os.PathSeparator)) {
			return fmt.Errorf("chemin refusé dans le paquet : %s", fi.chemin)
		}
		if err := p.ecrireFichier(fi, dest); err != nil {
			return fmt.Errorf("%s : %v", fi.chemin, err)
		}
		fmt.Fprintf(journal, "Extracting file %d of %d: %s\n", i+1, n, fi.chemin)
	}
	fmt.Fprintf(journal, "Done\n")
	return nil
}

// listerPS4Natif rend la liste des fichiers sans rien écrire sur le disque.
func listerPS4Natif(source string) ([]fichierPFS, string, error) {
	p, err := ouvrirPaquetPS4(source)
	if err != nil {
		return nil, "", err
	}
	defer p.Close()
	return p.fichiers, p.contentID, nil
}

// titreIDDepuisContentID : « IV0000-CUSA90064_00-GTAVIDEMOSLICE01 » → « CUSA90064 »
func titreIDDepuisContentID(cid string) string {
	if i := strings.Index(cid, "-"); i >= 0 && len(cid) > i+10 {
		s := cid[i+1:]
		if j := strings.Index(s, "_"); j > 0 {
			return s[:j]
		}
	}
	return "jeu"
}
