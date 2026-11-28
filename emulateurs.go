package main

// Émulateurs pilotés de l'extérieur (on ne touche pas à leur code) :
//   - shadPS4 (PS4)  = le moteur shadps4-emu/shadPS4 + l'interface shadps4-emu/shadps4-qtlauncher ;
//   - KytyPS5 (PS5)  = KytyPS5/KytyPS5 ;
//   - RPCS3 (PS3)    = RPCS3/rpcs3-binaries-win (archive .7z, 1.2).
// Installation et mises à jour depuis les releases officielles GitHub, empreinte SHA-256 donnée par l'API
// (champ « digest ») vérifiée avant d'écrire quoi que ce soit. Mise à jour SUR PLACE : seuls les fichiers
// du paquet officiel sont remplacés ; réglages, caches, sauvegardes et fichiers de l'utilisateur ne sont
// jamais écrasés. Jamais pendant qu'un émulateur tourne, une partie ou une extraction.

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/bodgit/sevenzip"
)

type Asset struct {
	Nom    string `json:"name"`
	URL    string `json:"browser_download_url"`
	Taille int64  `json:"size"`
	Digest string `json:"digest"`
}

type Release struct {
	Tag    string    `json:"tag_name"`
	Publie time.Time `json:"published_at"`
	Pre    bool      `json:"prerelease"`
	Draft  bool      `json:"draft"`
	Assets []Asset   `json:"assets"`
}

// Composant : une pièce installable (moteur shadPS4, interface shadPS4, KytyPS5).
type Composant struct {
	ID        string `json:"id"`
	Nom       string `json:"nom"`
	Role      string `json:"role"`
	Emulateur string `json:"emulateur"` // shadps4 / kyty / rpcs3
	Depot     string `json:"depot"`
	motif     *regexp.Regexp
	preOK     bool   // accepte les pré-versions (l'interface shadPS4 n'existe qu'en pré-version)
	latest    bool   // RPCS3 : des milliers de versions, et l'API ne les trie pas par date → /releases/latest
	exe       string // fichier qui prouve l'installation

	Installe     bool    `json:"installe"`
	Version      string  `json:"version"`      // version installée (tag) ; "" si inconnue
	Derniere     string  `json:"derniere"`     // dernière version publiée
	DerniereDate int64   `json:"derniereDate"` // date de publication (s)
	AJour        bool    `json:"aJour"`
	Etat         string  `json:"etat"` // "", vérification, téléchargement, installation, attente : …, erreur : …
	Progres      float64 `json:"progres"`
	Verifie      int64   `json:"verifie"` // dernière vérification réussie (s)
	Canal        string  `json:"canal"`   // shadPS4 : canal choisi (stable · nightly · perso)
	asset        *Asset
	release      *Release
	versionNom   string // RPCS3 : nom de l'archive installée (contient la version lisible)
	derniereNom  string // RPCS3 : version lisible de la dernière publiée
}

// Emulateur : ce que voient l'écran et le lanceur de jeux.
type Emulateur struct {
	ID       string  `json:"id"`
	Nom      string  `json:"nom"`
	Console  string  `json:"console"`
	Installe bool    `json:"installe"`
	Chemin   string  `json:"chemin"`  // exe qui lance un jeu
	Dossier  string  `json:"dossier"` // dossier d'installation
	Lanceur  string  `json:"lanceur"` // interface graphique de l'émulateur
	Version  string  `json:"version"`
	Derniere string  `json:"derniere"`
	AJour    bool    `json:"aJour"`
	Etat     string  `json:"etat"`
	EnMarche bool    `json:"enMarche"`
	Progres  float64 `json:"progres"`
	Firmware string  `json:"firmware"` // RPCS3 : version du firmware PS3 installé ("" = absent)
	// Eden (Switch) : installé à la main par l'utilisateur, pas de mise à jour automatique
	Manuel      bool   `json:"manuel"`      // mise à jour manuelle (pas de composant GitHub)
	Cles        bool   `json:"cles"`        // prod.keys présent
	FirmwareOK  bool   `json:"firmwareOk"`  // firmware Switch installé
	DossierCles string `json:"dossierCles"` // où copier prod.keys / title.keys
	DossierUser string `json:"dossierUser"` // dossier utilisateur d'Eden (user\ portable ou %APPDATA%\eden)
	Page        string `json:"page"`        // page officielle
	// shadPS4 (1.3) : canal choisi et canal de la version installée
	Canal         string `json:"canal"`
	CanalInstalle string `json:"canalInstalle"`
}

var (
	composants = []*Composant{
		{ID: "shadps4", Nom: "shadPS4", Role: "Moteur de l'émulateur PS4", Emulateur: "shadps4", Depot: "shadps4-emu/shadPS4",
			motif: regexp.MustCompile(`(?i)^shadps4-win64-sdl-.*\.zip$`), exe: "shadPS4.exe"},
		{ID: "shadps4qt", Nom: "Interface shadPS4", Role: "Lanceur graphique (liste des jeux, réglages)", Emulateur: "shadps4", Depot: "shadps4-emu/shadps4-qtlauncher",
			motif: regexp.MustCompile(`(?i)^shadps4qtlauncher-win64-qt-.*\.zip$`), preOK: true, exe: "shadPS4QtLauncher.exe"},
		{ID: "kyty", Nom: "KytyPS5", Role: "Émulateur PS5", Emulateur: "kyty", Depot: "KytyPS5/KytyPS5",
			motif: regexp.MustCompile(`(?i)^KytyPS5-.*-Windows-x64\.zip$`), preOK: true, exe: "kyty_emulator.exe"},
		{ID: "rpcs3", Nom: "RPCS3", Role: "Émulateur PS3", Emulateur: "rpcs3", Depot: "RPCS3/rpcs3-binaries-win",
			motif: regexp.MustCompile(`(?i)^rpcs3-v[\d.]+-\d+-[0-9a-f]+_win64_msvc\.7z$`), exe: "rpcs3.exe", latest: true},
	}
	muEmu         sync.Mutex
	majEmuEnCours bool
	apiGitHub     = "https://api.github.com" // remplacé dans les tests
)

// processus de chaque émulateur (pour ne jamais mettre à jour pendant qu'il tourne)
var processusEmu = map[string][]string{
	"shadps4": {"shadps4.exe", "shadps4qtlauncher.exe"},
	"kyty":    {"kyty_emulator.exe", "kyty_launcher.exe", "kyty_updater.exe"},
	"rpcs3":   {"rpcs3.exe"},
	"eden":    {"eden.exe", "eden-cli.exe"},
}

// nomsEmulateurs : ordre d'affichage.
var nomsEmulateurs = []string{"kyty", "shadps4", "rpcs3", "eden"}

func nomEmulateur(emu string) string {
	switch emu {
	case "kyty":
		return "KytyPS5"
	case "rpcs3":
		return "RPCS3"
	case "eden":
		return "Eden"
	}
	return "shadPS4"
}

func composantParID(id string) *Composant {
	for _, c := range composants {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// dossierEmulateur : là où l'émulateur est (ou sera) installé. On reprend l'installation existante.
func dossierEmulateur(emu string) string {
	u := os.Getenv("USERPROFILE")
	if u == "" {
		u, _ = os.UserHomeDir()
	}
	switch emu {
	case "eden":
		return dossierEden()
	case "kyty":
		for _, d := range []string{filepath.Join(u, "KytyPS5"), `C:\KytyPS5`} {
			if existe(filepath.Join(d, "kyty_emulator.exe")) {
				return d
			}
		}
		return filepath.Join(u, "KytyPS5")
	case "rpcs3":
		for _, d := range []string{filepath.Join(u, "RPCS3"), `C:\RPCS3`} {
			if existe(filepath.Join(d, "rpcs3.exe")) {
				return d
			}
		}
		return filepath.Join(u, "RPCS3")
	default:
		for _, d := range []string{filepath.Join(u, "shadPS4"), `C:\shadPS4`} {
			if existe(filepath.Join(d, "shadPS4.exe")) {
				return d
			}
		}
		return filepath.Join(u, "shadPS4")
	}
}

func emulateurs() []Emulateur {
	muEmu.Lock()
	defer muEmu.Unlock()
	marche := emulateursEnMarche()
	out := []Emulateur{}
	for _, id := range nomsEmulateurs {
		d := dossierEmulateur(id)
		e := Emulateur{ID: id, Dossier: d, EnMarche: marche[id]}
		if id == "eden" { // installé par l'utilisateur : rien à télécharger, on regarde seulement ce qui est là
			e.Nom, e.Console, e.Chemin, e.Lanceur, e.Manuel = "Eden", TypeSwitch, filepath.Join(d, "eden.exe"), filepath.Join(d, "eden.exe"), true
			e.Installe = existe(e.Chemin)
			if !e.Installe {
				e.Chemin = ""
			}
			e.Page = "https://git.eden-emu.dev/eden-emu/eden/releases"
			e.DossierUser, e.DossierCles = dossierUtilisateurEden(d), dossierClesEden(d)
			if e.Installe {
				e.Cles, e.FirmwareOK, e.Version = clesEden(d), firmwareEden(d), versionEden(d)
			}
			e.AJour = true
			out = append(out, e)
			continue
		}
		if id == "kyty" {
			e.Nom, e.Console, e.Chemin, e.Lanceur = "KytyPS5", TypePS5, filepath.Join(d, "kyty_emulator.exe"), filepath.Join(d, "kyty_launcher.exe")
		} else if id == "rpcs3" {
			e.Nom, e.Console, e.Chemin, e.Lanceur = "RPCS3", TypePS3, filepath.Join(d, "rpcs3.exe"), filepath.Join(d, "rpcs3.exe")
			e.Firmware = firmwarePS3(d)
		} else {
			e.Nom, e.Console, e.Chemin, e.Lanceur = "shadPS4", TypePS4, filepath.Join(d, "shadPS4.exe"), filepath.Join(d, "shadPS4QtLauncher.exe")
			if !existe(e.Lanceur) {
				e.Lanceur = e.Chemin
			}
		}
		e.Installe = existe(e.Chemin)
		if !e.Installe {
			e.Chemin = ""
		}
		c := composantParID(id)
		e.Version, e.Derniere, e.AJour, e.Etat, e.Progres = c.Version, c.Derniere, c.AJour, c.Etat, c.Progres
		if id == "rpcs3" { // tags « build-<sha> » illisibles : on montre « 0.0.43-20664 »
			e.Version, e.Derniere = versionRPCS3Lisible(c.Version, c.versionNom), c.derniereNom
			if e.Derniere == "" {
				e.Derniere = c.Derniere
			}
		}
		if id == "shadps4" { // l'interface fait partie de shadPS4 : son état compte aussi
			e.Canal, e.CanalInstalle = canalShad(), canalDeTag(c.Version)
			e.Version, e.Derniere = versionShadLisible(c.Version), versionShadLisible(c.Derniere)
			q := composantParID("shadps4qt")
			if q.Etat != "" && e.Etat == "" {
				e.Etat, e.Progres = q.Etat, q.Progres
			}
			e.AJour = e.AJour && (q.AJour || !q.Installe)
		}
		out = append(out, e)
	}
	return out
}

func emulateurParID(id string) *Emulateur {
	for _, e := range emulateurs() {
		if e.ID == id {
			e := e
			return &e
		}
	}
	return nil
}

// ---------- versions installées ----------

type marque struct {
	Tag    string `json:"tag"`
	Asset  string `json:"asset"`
	Sha256 string `json:"sha256"`
	Date   int64  `json:"date"`
}

func cheminMarque(c *Composant) string {
	return filepath.Join(dossierEmulateur(c.Emulateur), ".billypkg-"+c.ID+".json")
}

func lireMarque(c *Composant) *marque {
	b, err := os.ReadFile(cheminMarque(c))
	if err != nil {
		return nil
	}
	var m marque
	if json.Unmarshal(b, &m) != nil || m.Tag == "" {
		return nil
	}
	return &m
}

var (
	reGitKyty      = regexp.MustCompile(`git\s*=\s*([0-9a-f]{7,40})`)
	reVersionRPCS3 = regexp.MustCompile(`RPCS3 v?(\d+\.\d+\.\d+-\d+)-([0-9a-f]{7,40})`)
	reNomRPCS3     = regexp.MustCompile(`(?i)rpcs3-v(\d+\.\d+\.\d+-\d+)-`)
)

// versionRPCS3Lisible : « 0.0.43-20664 » à partir du nom de l'archive (ou le tag tel quel).
func versionRPCS3Lisible(tag, nomArchive string) string {
	if m := reNomRPCS3.FindStringSubmatch(nomArchive); m != nil {
		return m[1]
	}
	return tag
}

// firmwarePS3 : version du firmware installé dans RPCS3 (dev_flash/vsh/etc/version.txt, « release:04.9300: »),
// comme utils::get_firmware_version de RPCS3. "" = pas de firmware.
func firmwarePS3(dossier string) string {
	b, err := os.ReadFile(filepath.Join(dossier, "dev_flash", "vsh", "etc", "version.txt"))
	if err != nil {
		return ""
	}
	s := string(b)
	i := strings.Index(s, "release:")
	if i < 0 {
		return ""
	}
	v := strings.SplitN(s[i+8:], ":", 2)[0]
	if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	return strings.TrimSpace(v)
}

// versionInstallee : la marque laissée par BillyPKG, sinon une déduction (installations faites à la main).
func versionInstallee(c *Composant) string {
	if m := lireMarque(c); m != nil {
		if c.ID == "rpcs3" {
			muEmu.Lock()
			c.versionNom = m.Asset
			muEmu.Unlock()
		}
		return m.Tag
	}
	d := dossierEmulateur(c.Emulateur)
	exe := filepath.Join(d, c.exe)
	if !existe(exe) {
		return ""
	}
	switch c.ID {
	case "shadps4": // version dans les ressources de l'exe : « 0.21.0.0 » → tag « v.0.21.0 »
		if v := versionExe(exe); v != "" {
			return "v." + strings.TrimSuffix(v, ".0")
		}
	case "kyty": // « kyty_emulator --help » affiche « git = 61db2f8 »
		out, _ := cache(exec.Command(exe, "--help")).CombinedOutput()
		if m := reGitKyty.FindSubmatch(out); m != nil {
			return "git:" + string(m[1])
		}
	case "rpcs3": // « rpcs3 --version » → « RPCS3 0.0.43-20664-6ecaa560 Alpha ». Jamais pendant qu'il tourne :
		// une 2e instance rouvrirait son journal.
		if emulateursEnMarche()["rpcs3"] {
			return "?"
		}
		ctx, fin := context.WithTimeout(context.Background(), 20*time.Second)
		defer fin()
		out, _ := cache(exec.CommandContext(ctx, exe, "--version")).Output()
		if m := reVersionRPCS3.FindSubmatch(out); m != nil {
			muEmu.Lock()
			c.versionNom = "rpcs3-v" + string(m[1]) + "-" + string(m[2]) + "_win64_msvc.7z"
			muEmu.Unlock()
			return "git:" + string(m[2])
		}
	case "shadps4qt": // l'interface écrit son commit dans config.json (Debug.config_version)
		if b, err := os.ReadFile(filepath.Join(os.Getenv("APPDATA"), "shadPS4", "config.json")); err == nil {
			var cfg struct {
				Debug struct {
					V string `json:"config_version"`
				} `json:"Debug"`
			}
			if json.Unmarshal(b, &cfg) == nil && len(cfg.Debug.V) >= 7 {
				return "git:" + cfg.Debug.V
			}
		}
	}
	return "?"
}

// memeVersion : la version installée correspond-elle au tag publié ?
func memeVersion(installee, tag string) bool {
	if installee == "" || installee == "?" || tag == "" {
		return false
	}
	if installee == tag {
		return true
	}
	if strings.HasPrefix(installee, "git:") {
		g := strings.ToLower(strings.TrimPrefix(installee, "git:"))
		t := strings.ToLower(tag)
		return len(g) >= 7 && (strings.Contains(t, g[:7]) || strings.Contains(g, lastHash(t)))
	}
	return false
}

func lastHash(tag string) string {
	p := strings.Split(tag, "-")
	h := p[len(p)-1]
	if len(h) >= 7 {
		return h[:7]
	}
	return "\x00"
}

// versionExe : lit « ProductVersion » dans les ressources d'un exe Windows (UTF-16), sans dépendance.
func versionExe(chemin string) string {
	b, err := os.ReadFile(chemin)
	if err != nil {
		return ""
	}
	cle := utf16le("ProductVersion")
	i := bytes.LastIndex(b, cle)
	if i < 0 {
		return ""
	}
	j := i + len(cle)
	for j+1 < len(b) && b[j] == 0 && b[j+1] == 0 { // fin de la clé + alignement
		j += 2
	}
	var u []uint16
	for ; j+1 < len(b) && len(u) < 40; j += 2 {
		c := uint16(b[j]) | uint16(b[j+1])<<8
		if c == 0 {
			break
		}
		u = append(u, c)
	}
	v := string(utf16.Decode(u))
	if regexp.MustCompile(`^\d+(\.\d+)*$`).MatchString(v) {
		return v
	}
	return ""
}

func utf16le(s string) []byte {
	var out []byte
	for _, r := range utf16.Encode([]rune(s)) {
		out = append(out, byte(r), byte(r>>8))
	}
	return out
}

// ---------- releases GitHub ----------

func lireReleases(depot string, latest bool) ([]Release, error) {
	c := &http.Client{Timeout: 25 * time.Second}
	u := apiGitHub + "/repos/" + depot + "/releases?per_page=15"
	if latest {
		u = apiGitHub + "/repos/" + depot + "/releases/latest"
	}
	req, _ := http.NewRequest("GET", u, nil)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "BillyPKG")
	r, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("pas de connexion à GitHub")
	}
	defer r.Body.Close()
	if r.StatusCode == 403 || r.StatusCode == 429 {
		return nil, fmt.Errorf("GitHub limite les vérifications pour l'instant, réessaie dans une heure")
	}
	if r.StatusCode != 200 {
		return nil, fmt.Errorf("GitHub répond %s", r.Status)
	}
	var rels []Release
	if latest {
		var un Release
		if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&un); err != nil {
			return nil, fmt.Errorf("réponse de GitHub illisible")
		}
		return []Release{un}, nil
	}
	if err := json.NewDecoder(io.LimitReader(r.Body, 8<<20)).Decode(&rels); err != nil {
		return nil, fmt.Errorf("réponse de GitHub illisible")
	}
	return rels, nil
}

// choisirRelease : la plus RÉCENTE par date de publication (l'ordre de l'API n'est pas fiable),
// avec une archive Windows qui correspond et une empreinte SHA-256 publiée.
func choisirRelease(rels []Release, motif *regexp.Regexp, preOK bool) (*Release, *Asset) {
	var meilleure *Release
	var asset *Asset
	for i := range rels {
		r := &rels[i]
		if r.Draft || (r.Pre && !preOK) {
			continue
		}
		var a *Asset
		for j := range r.Assets {
			x := &r.Assets[j]
			if motif.MatchString(x.Nom) && strings.HasPrefix(strings.ToLower(x.Digest), "sha256:") {
				a = x
				break
			}
		}
		if a == nil {
			continue
		}
		if meilleure == nil || r.Publie.After(meilleure.Publie) {
			meilleure, asset = r, a
		}
	}
	return meilleure, asset
}

// verifierComposant : demande à GitHub la dernière version et la compare à l'installée.
func verifierComposant(c *Composant) error {
	if c.ID == "shadps4" { // stable / nightly / version personnalisée : voir shad_canal.go
		return verifierShad(c)
	}
	pre := c.preOK || (c.ID == "shadps4" && configShadTest())
	rels, err := lireReleases(c.Depot, c.latest)
	inst := versionInstallee(c)
	muEmu.Lock()
	defer muEmu.Unlock()
	c.Installe = existe(filepath.Join(dossierEmulateur(c.Emulateur), c.exe))
	c.Version = inst
	if err != nil {
		return err
	}
	r, a := choisirRelease(rels, c.motif, pre)
	if r == nil {
		return fmt.Errorf("aucune version Windows vérifiable publiée")
	}
	c.release, c.asset = r, a
	c.Derniere, c.DerniereDate = r.Tag, r.Publie.Unix()
	if c.ID == "rpcs3" {
		c.derniereNom = versionRPCS3Lisible(r.Tag, a.Nom)
	}
	c.AJour = c.Installe && memeVersion(inst, r.Tag)
	c.Verifie = time.Now().Unix()
	return nil
}

func configShadTest() bool {
	muConfig.Lock()
	defer muConfig.Unlock()
	return config.ShadTest
}

// emulateursEnMarche : quels émulateurs ont un processus ouvert (tasklist, liste unique).
func emulateursEnMarche() map[string]bool {
	noms := processusOuverts()
	out := map[string]bool{}
	for emu, liste := range processusEmu {
		for _, n := range liste {
			if noms[n] {
				out[emu] = true
			}
		}
	}
	return out
}

// ---------- installation / mise à jour sur place ----------

// fichierProtege : ce qu'une mise à jour ne doit jamais écraser ni toucher.
func fichierProtege(rel string, existeDeja bool) bool {
	r := strings.ToLower(filepath.ToSlash(rel))
	for _, d := range []string{"user/", "_downloaddata/", "_tempdata/", "cache/", "shader_cache/", "shadercache/", "saves/", "savedata/", "logs/", "log/", "portable/",
		// RPCS3 : disques virtuels de la console, jeux, sauvegardes d'état, caches compilés, patchs, captures
		"dev_hdd0/", "dev_hdd1/", "dev_flash/", "dev_flash2/", "dev_flash3/", "dev_usb000/", "dev_bdvd/", "games/",
		"savestates/", "captures/", "patches/", "ppu_progs/", "spu_progs/", "shaderlog/", "custom_configs/", "input_configs/"} {
		if strings.HasPrefix(r, d) || strings.Contains(r, "/"+d) {
			return true
		}
	}
	if strings.HasPrefix(filepath.Base(r), ".billypkg-") {
		return true
	}
	if existeDeja {
		switch strings.ToLower(filepath.Ext(r)) {
		case ".ini", ".json", ".toml", ".cfg", ".conf", ".sav", ".dat", ".db", ".xml", ".yml", ".yaml":
			return true
		}
	}
	return false
}

// entreeArchive : un fichier d'une archive .zip ou .7z (RPCS3 n'est publié qu'en .7z).
type entreeArchive struct {
	nom  string
	dir  bool
	open func() (io.ReadCloser, error)
}

var magic7z = []byte{'7', 'z', 0xBC, 0xAF, 0x27, 0x1C}

// ouvrirArchive : reconnaît le format par son en-tête (le fichier téléchargé finit en « .part »).
func ouvrirArchive(p string) ([]entreeArchive, io.Closer, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, nil, fmt.Errorf("archive illisible")
	}
	h := make([]byte, 6)
	io.ReadFull(f, h)
	f.Close()
	var out []entreeArchive
	if bytes.Equal(h, magic7z) {
		r, err := sevenzip.OpenReader(p)
		if err != nil {
			return nil, nil, fmt.Errorf("archive 7z illisible")
		}
		for _, x := range r.File {
			x := x
			out = append(out, entreeArchive{x.Name, x.FileInfo().IsDir(), func() (io.ReadCloser, error) { return x.Open() }})
		}
		return out, r, nil
	}
	r, err := zip.OpenReader(p)
	if err != nil {
		return nil, nil, fmt.Errorf("archive illisible")
	}
	for _, x := range r.File {
		x := x
		out = append(out, entreeArchive{x.Name, x.FileInfo().IsDir(), func() (io.ReadCloser, error) { return x.Open() }})
	}
	return out, r, nil
}

// prefixeCommun : si toutes les entrées sont dans un seul dossier racine, on le retire.
func prefixeCommun(ents []entreeArchive) string {
	pref := ""
	for i, f := range ents {
		n := strings.TrimPrefix(filepath.ToSlash(f.nom), "./")
		k := strings.Index(n, "/")
		if k < 0 {
			return ""
		}
		p := n[:k+1]
		if i == 0 {
			pref = p
		} else if p != pref {
			return ""
		}
	}
	return pref
}

func majEtatComposant(c *Composant, etat string, prog float64) {
	muEmu.Lock()
	c.Etat, c.Progres = etat, prog
	muEmu.Unlock()
}

// installerComposant : télécharge, vérifie et installe la dernière version (avec retour arrière si ça casse).
func installerComposant(c *Composant) (err error) {
	muEmu.Lock()
	if strings.HasPrefix(c.Etat, "téléchargement") || c.Etat == "installation" {
		muEmu.Unlock()
		return errors.New("déjà en cours")
	}
	muEmu.Unlock()
	defer func() {
		if err != nil {
			majEtatComposant(c, "erreur : "+err.Error(), 0)
			logf("mise à jour %s : %v", c.Nom, err)
		}
	}()
	if bloque := raisonBlocageEmu(c.Emulateur); bloque != "" {
		return errors.New(bloque)
	}
	if c.asset == nil {
		majEtatComposant(c, "vérification", 0)
		if err := verifierComposant(c); err != nil {
			return err
		}
	}
	muEmu.Lock()
	a, rel := c.asset, c.release
	muEmu.Unlock()
	attendu := strings.ToLower(strings.TrimPrefix(strings.ToLower(a.Digest), "sha256:"))

	majEtatComposant(c, "téléchargement", 0)
	dl := filepath.Join(dossierLocal(), "telechargements")
	os.MkdirAll(dl, 0o755)
	tmp := filepath.Join(dl, a.Nom+".part")
	defer os.Remove(tmp)
	if err := telechargerVerifie(a.URL, tmp, attendu, a.Taille, func(p float64) { majEtatComposant(c, "téléchargement", p) }); err != nil {
		return err
	}
	if bloque := raisonBlocageEmu(c.Emulateur); bloque != "" { // l'utilisateur a pu lancer l'émulateur entre-temps
		return errors.New(bloque)
	}
	majEtatComposant(c, "installation", 1)
	dest := dossierEmulateur(c.Emulateur)
	if err := installerSurPlace(tmp, dest); err != nil {
		return err
	}
	m, _ := json.MarshalIndent(marque{Tag: rel.Tag, Asset: a.Nom, Sha256: attendu, Date: time.Now().Unix()}, "", "  ")
	os.WriteFile(cheminMarque(c), m, 0o644)
	muEmu.Lock()
	c.Version, c.Installe, c.AJour, c.Etat, c.Progres = rel.Tag, true, true, "", 0
	muEmu.Unlock()
	logf("%s installé : %s", c.Nom, rel.Tag)
	return nil
}

func telechargerVerifie(url, dest, sha string, taille int64, prog func(float64)) error {
	c := &http.Client{Timeout: 30 * time.Minute}
	req, _ := http.NewRequest("GET", url, nil)
	req.Header.Set("User-Agent", "BillyPKG")
	r, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("téléchargement impossible (pas de connexion ?)")
	}
	defer r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("le serveur répond %s", r.Status)
	}
	f, err := os.Create(dest)
	if err != nil {
		return err
	}
	h := sha256.New()
	var lu int64
	buf := make([]byte, 256<<10)
	dernier := time.Now()
	for {
		n, e := r.Body.Read(buf)
		if n > 0 {
			f.Write(buf[:n])
			h.Write(buf[:n])
			lu += int64(n)
			if taille > 0 && time.Since(dernier) > 300*time.Millisecond {
				prog(float64(lu) / float64(taille))
				dernier = time.Now()
			}
			if lu > 2<<30 {
				f.Close()
				return fmt.Errorf("fichier anormalement gros : refusé")
			}
		}
		if e == io.EOF {
			break
		}
		if e != nil {
			f.Close()
			return fmt.Errorf("téléchargement interrompu")
		}
	}
	f.Close()
	if got := hex.EncodeToString(h.Sum(nil)); got != sha {
		return fmt.Errorf("le fichier téléchargé ne correspond pas à l'original (empreinte différente) : refusé")
	}
	return nil
}

// installerSurPlace : copie les fichiers de l'archive dans dest. Les fichiers remplacés sont gardés
// en « .billypkg-ancien » jusqu'à la fin ; si une copie échoue, tout est remis comme avant.
func installerSurPlace(zipPath, dest string) error {
	ents, fermer, err := ouvrirArchive(zipPath)
	if err != nil {
		return err
	}
	defer fermer.Close()
	pref := prefixeCommun(ents)
	os.MkdirAll(dest, 0o755)
	base := filepath.Clean(dest) + string(os.PathSeparator)
	type remplace struct{ cible, ancien string }
	var faits []remplace
	var crees []string
	annuler := func() {
		for i := len(faits) - 1; i >= 0; i-- {
			os.Remove(faits[i].cible)
			if faits[i].ancien != "" {
				os.Rename(faits[i].ancien, faits[i].cible)
			}
		}
		for _, c := range crees {
			os.Remove(c)
		}
	}
	for _, f := range ents {
		nom := strings.TrimPrefix(strings.TrimPrefix(filepath.ToSlash(f.nom), "./"), pref)
		if nom == "" || f.dir {
			continue
		}
		cible := filepath.Join(dest, filepath.FromSlash(nom))
		if !strings.HasPrefix(cible, base) {
			annuler()
			return fmt.Errorf("chemin dangereux dans l'archive : %s", f.nom)
		}
		deja := existe(cible)
		if fichierProtege(nom, deja) {
			continue
		}
		os.MkdirAll(filepath.Dir(cible), 0o755)
		neuf := cible + ".billypkg-neuf"
		rc, err := f.open()
		if err != nil {
			annuler()
			return err
		}
		w, err := os.Create(neuf)
		if err != nil {
			rc.Close()
			annuler()
			return fmt.Errorf("écriture impossible dans %s", filepath.Dir(cible))
		}
		_, err = io.Copy(w, rc)
		w.Close()
		rc.Close()
		if err != nil {
			os.Remove(neuf)
			annuler()
			return err
		}
		ancien := ""
		if deja {
			ancien = cible + ".billypkg-ancien"
			os.Remove(ancien)
			if err := os.Rename(cible, ancien); err != nil {
				os.Remove(neuf)
				annuler()
				return fmt.Errorf("%s est utilisé par un programme : ferme l'émulateur et réessaie", filepath.Base(cible))
			}
		}
		if err := os.Rename(neuf, cible); err != nil {
			if ancien != "" {
				os.Rename(ancien, cible)
			}
			os.Remove(neuf)
			annuler()
			return err
		}
		if ancien != "" {
			faits = append(faits, remplace{cible, ancien})
		} else {
			crees = append(crees, cible)
		}
	}
	for _, r := range faits { // tout est passé : on jette les anciennes versions
		if os.Remove(r.ancien) != nil {
			os.Rename(r.ancien, r.ancien+fmt.Sprintf(".%d", time.Now().Unix())) // encore ouvert : on le laisse de côté
		}
	}
	return nil
}

// raisonBlocageEmu : pourquoi on ne peut pas toucher à l'émulateur maintenant ("" = on peut).
func raisonBlocageEmu(emu string) string {
	if partieEnCours() {
		return "une partie est en cours"
	}
	if enCours() {
		return "une extraction est en cours"
	}
	if installPS3EnCours() && emu == "rpcs3" {
		return "un paquet PS3 est en cours d'installation"
	}
	if emulateursEnMarche()[emu] {
		return nomEmulateur(emu) + " est ouvert : ferme-le d'abord"
	}
	return ""
}

// majEmulateur : met à jour tous les composants d'un émulateur (shadPS4 = moteur + interface).
func majEmulateur(emu string) error {
	muEmu.Lock()
	if majEmuEnCours {
		muEmu.Unlock()
		return errors.New("une mise à jour est déjà en cours")
	}
	majEmuEnCours = true
	muEmu.Unlock()
	defer func() { muEmu.Lock(); majEmuEnCours = false; muEmu.Unlock() }()
	var premiere error
	for _, c := range composants {
		if c.Emulateur != emu {
			continue
		}
		if err := verifierComposant(c); err != nil {
			majEtatComposant(c, "erreur : "+err.Error(), 0)
			if premiere == nil {
				premiere = err
			}
			continue
		}
		muEmu.Lock()
		ok := c.AJour
		muEmu.Unlock()
		if ok {
			continue
		}
		if err := installerComposant(c); err != nil && premiere == nil {
			premiere = err
		}
	}
	return premiere
}

// boucleEmulateurs : vérifie au démarrage puis toutes les 6 h (horloge murale), installe tout seul
// si l'option est active et que rien ne tourne ; sinon réessaie au tour suivant (toutes les 5 min).
func boucleEmulateurs() {
	time.Sleep(15 * time.Second)
	var derniere time.Time
	attente := false
	for {
		maintenant := time.Now()
		if derniere.IsZero() || maintenant.Round(0).Sub(derniere.Round(0)) >= 6*time.Hour || maintenant.Before(derniere) || attente {
			derniere = maintenant
			attente = false
			for _, c := range composants {
				if err := verifierComposant(c); err != nil {
					logf("vérification %s : %v", c.Nom, err)
				}
			}
			if configMajAuto() {
				for _, emu := range nomsEmulateurs {
					if !aMettreAJour(emu) {
						continue
					}
					if r := raisonBlocageEmu(emu); r != "" {
						for _, c := range composants {
							if c.Emulateur == emu && !c.AJour && c.Installe {
								majEtatComposant(c, "attente : "+r, 0)
							}
						}
						attente = true
						continue
					}
					if err := majEmulateur(emu); err != nil {
						logf("mise à jour automatique %s : %v", emu, err)
					}
				}
			}
		}
		time.Sleep(5 * time.Minute)
	}
}

// aMettreAJour : un composant INSTALLÉ a une version plus récente (on n'installe pas tout seul ce
// que l'utilisateur n'a pas installé).
func aMettreAJour(emu string) bool {
	muEmu.Lock()
	defer muEmu.Unlock()
	for _, c := range composants {
		if c.Emulateur == emu && c.Installe && c.Derniere != "" && !c.AJour {
			return true
		}
	}
	return false
}

func configMajAuto() bool {
	muConfig.Lock()
	defer muConfig.Unlock()
	return !config.EmuMajManuelle
}

// copieComposants : pour l'écran Outils.
func copieComposants() []Composant {
	muEmu.Lock()
	defer muEmu.Unlock()
	out := []Composant{}
	for _, c := range composants {
		x := *c
		x.asset, x.release = nil, nil
		if c.ID == "shadps4" {
			x.Version, x.Derniere = versionShadLisible(c.Version), versionShadLisible(c.Derniere)
		}
		if c.ID == "rpcs3" { // « build-<sha> » → « 0.0.43-20664 »
			x.Version = versionRPCS3Lisible(c.Version, c.versionNom)
			if c.derniereNom != "" {
				x.Derniere = c.derniereNom
			}
		}
		out = append(out, x)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].Emulateur > out[b].Emulateur })
	return out
}

// ouvrirLanceur : ouvre l'interface de l'émulateur (après avoir ajouté le dossier du jeu pour shadPS4).
func ouvrirLanceur(emu, dossierJeu string) error {
	e := emulateurParID(emu)
	if e == nil || !e.Installe {
		return fmt.Errorf("émulateur non installé")
	}
	if emu == "shadps4" && dossierJeu != "" {
		if jeu := trouverJeu(dossierJeu); jeu != "" {
			aj := cache(exec.Command(e.Chemin, "--add-game-folder", filepath.Dir(jeu)))
			aj.Dir = e.Dossier
			aj.Run()
		}
	}
	l := e.Lanceur
	if !existe(l) {
		l = e.Chemin
	}
	c := exec.Command(l)
	c.Dir = e.Dossier
	return c.Start()
}
