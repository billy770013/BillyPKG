package main

// Réglages par jeu, appliqués au moment de lancer :
//   - KytyPS5 : tout passe en options de ligne de commande (« --screen-width », « --shader-cache »…),
//     rien n'est écrit chez lui ;
//   - shadPS4 : fichier officiel par jeu %APPDATA%\shadPS4\custom_configs\<ID>.json (surcharges partielles,
//     format vérifié dans ses tests). S'il existait déjà, on y FUSIONNE nos clés et l'original est gardé
//     (<ID>.json.billypkg-original) ; « Réinitialiser » remet l'original ou supprime le fichier qu'on a créé.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

type Profil struct {
	Resolution   string `json:"resolution"` // 1280x720 · 1920x1080 · 2560x1440 · 3840x2160
	PleinEcran   bool   `json:"pleinEcran"`
	CacheShaders bool   `json:"cacheShaders"`
	AfficherFPS  bool   `json:"afficherFps"`
	SansLogos    bool   `json:"sansLogos"`
	GPU          int    `json:"gpu"`          // -1 = automatique
	Presentation string `json:"presentation"` // Mailbox · Fifo · Immediate
	ModePro      bool   `json:"modePro"`      // PS4 Pro (neo_mode) / PS5 Pro (--trinity)
	Langue       int    `json:"langue"`       // langue de la console (KytyPS5) : 2 = français

	// KytyPS5 : options de compatibilité
	AMDCPU       bool `json:"amdCpu"`
	GuestTSC     bool `json:"guestTsc"`
	Redzone      bool `json:"redzone"`
	ReadbackLin  bool `json:"readbackLin"`
	ReadbackTuil bool `json:"readbackTuil"`
	ReadbackStoc bool `json:"readbackStoc"`
	FloatRapide  bool `json:"floatRapide"`
	EmulerPSN    bool `json:"emulerPsn"`
	PlayGo       bool `json:"playGo"`
	HDR          bool `json:"hdr"`
	Etirer       bool `json:"etirer"`
	CacherSouris bool `json:"cacherSouris"`

	// shadPS4 : options de compatibilité
	FSR          bool `json:"fsr"`
	Frequence    int  `json:"frequence"` // fréquence d'images (vblank) : 60 · 90 · 120 · 144
	CopieTampons bool `json:"copieTampons"`
	Relectures   bool `json:"relectures"`
}

// profilDefaut : ce qui marche le mieux sur le PC de l'utilisateur (RTX 5050, écran 1080p+).
func profilDefaut() Profil {
	return Profil{Resolution: "1920x1080", CacheShaders: true, AfficherFPS: true, SansLogos: true, GPU: -1, Presentation: "Mailbox", Langue: 2, CacherSouris: true, Frequence: 60}
}

// frequenceValide : 60 par défaut (et pour les profils de la 1.1, qui n'ont pas ce champ).
func frequenceValide(f int) int {
	switch f {
	case 60, 90, 120, 144:
		return f
	}
	return 60
}

// profilPour : le profil propre au jeu s'il existe, sinon le profil commun.
func profilPour(titleID string) (Profil, bool) {
	muConfig.Lock()
	defer muConfig.Unlock()
	if p, ok := config.Profils[strings.ToUpper(titleID)]; ok && titleID != "" {
		p.Frequence = frequenceValide(p.Frequence)
		return p, true
	}
	if config.ProfilCommun != nil {
		p := *config.ProfilCommun
		p.Frequence = frequenceValide(p.Frequence)
		return p, false
	}
	return profilDefaut(), false
}

func resolution(r string) (int, int) {
	parts := strings.SplitN(strings.ToLower(r), "x", 2)
	if len(parts) == 2 {
		w, e1 := strconv.Atoi(parts[0])
		h, e2 := strconv.Atoi(parts[1])
		if e1 == nil && e2 == nil && w >= 640 && h >= 360 && w <= 7680 && h <= 4320 {
			return w, h
		}
	}
	return 1920, 1080
}

func presentationValide(p string) string {
	switch p {
	case "Fifo", "Immediate", "Mailbox":
		return p
	}
	return "Mailbox"
}

// argsKyty : la ligne de commande complète de kyty_emulator pour ce jeu (options vérifiées dans son --help).
func argsKyty(dossier string, p Profil) []string {
	w, h := resolution(p.Resolution)
	a := []string{"--game", dossier, "--screen-width", strconv.Itoa(w), "--screen-height", strconv.Itoa(h),
		"--present-mode", presentationValide(p.Presentation)}
	if p.Langue >= 0 && p.Langue <= 30 {
		a = append(a, "--console-language", strconv.Itoa(p.Langue))
	}
	if p.GPU >= 0 {
		a = append(a, "--gpu", strconv.Itoa(p.GPU))
	}
	drap := []struct {
		on  bool
		opt string
	}{
		{p.PleinEcran, "--fullscreen"}, {p.CacheShaders, "--shader-cache"}, {p.AfficherFPS, "--perf-overlay"},
		{p.SansLogos, "--no-splash"}, {p.SansLogos, "--skip-notice-screen"}, {p.ModePro, "--trinity"},
		{p.AMDCPU, "--amd-cpu"}, {p.GuestTSC, "--guest-tsc"}, {p.Redzone, "--redzone"},
		{p.ReadbackLin, "--readback-linear-images"}, {p.ReadbackTuil, "--readback-tiled-images"},
		{p.ReadbackStoc, "--readback-storage-images"}, {p.FloatRapide, "--relaxed-shader-float"},
		{p.EmulerPSN, "--emulate-psn"}, {p.PlayGo, "--playgo-hack"}, {p.HDR, "--hdr"}, {p.Etirer, "--stretch"},
		{p.CacherSouris, "--hide-cursor"},
	}
	for _, d := range drap {
		if d.on {
			a = append(a, d.opt)
		}
	}
	return a
}

// surchargesShad : les clés shadPS4 (fichier custom_configs) qui traduisent le profil.
func surchargesShad(p Profil) map[string]map[string]any {
	w, h := resolution(p.Resolution)
	mode := "Windowed"
	if p.PleinEcran {
		mode = "Fullscreen (Borderless)"
	}
	relect := 0
	if p.Relectures {
		relect = 1
	}
	return map[string]map[string]any{
		"GPU": {"window_width": w, "window_height": h, "internal_screen_width": w, "internal_screen_height": h,
			"full_screen": p.PleinEcran, "full_screen_mode": mode, "present_mode": presentationValide(p.Presentation),
			"fsr_enabled": p.FSR, "copy_gpu_buffers": p.CopieTampons, "readbacks_mode": relect,
			// emulator_settings.h (v0.21.0) : override « vblank_frequency » du groupe GPU, minimum 30
			"vblank_frequency": frequenceValide(p.Frequence)},
		"General": {"show_fps_counter": p.AfficherFPS, "show_splash": !p.SansLogos, "neo_mode": p.ModePro},
		"Vulkan":  {"gpu_id": p.GPU, "pipeline_cache_enabled": p.CacheShaders},
	}
}

// dossierShadUtilisateur : même règle que shadPS4 (common/path_util.cpp, v0.21.0) : un dossier « user »
// dans le dossier de lancement (BillyPKG lance depuis le dossier de shadPS4) = mode portable,
// sinon %APPDATA%\shadPS4.
func dossierShadUtilisateur() string {
	if d := filepath.Join(dossierEmulateur("shadps4"), "user"); existe(d) {
		return d
	}
	return filepath.Join(os.Getenv("APPDATA"), "shadPS4")
}

// appliquerProfilShad : écrit (ou fusionne) custom_configs/<ID>.json avant de lancer le jeu.
func appliquerProfilShad(titleID string, p Profil) error {
	titleID = strings.ToUpper(strings.TrimSpace(titleID))
	if titleID == "" {
		return nil // sans identifiant, shadPS4 n'a pas de fichier par jeu : il garde ses réglages globaux
	}
	dir := filepath.Join(dossierShadUtilisateur(), "custom_configs")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f := filepath.Join(dir, titleID+".json")
	orig := f + ".billypkg-original"
	cfg := map[string]any{}
	if b, err := os.ReadFile(f); err == nil {
		json.Unmarshal(b, &cfg)
		muConfig.Lock()
		dejaNous := config.ShadFichiers[titleID] != ""
		muConfig.Unlock()
		if !dejaNous && !existe(orig) { // un fichier fait par l'utilisateur : on le garde de côté une fois
			os.WriteFile(orig, b, 0o644)
			marquerShad(titleID, "fusionne")
		}
	} else {
		marquerShad(titleID, "cree")
	}
	for groupe, cles := range surchargesShad(p) {
		g, _ := cfg[groupe].(map[string]any)
		if g == nil {
			g = map[string]any{}
		}
		for k, v := range cles {
			g[k] = v
		}
		cfg[groupe] = g
	}
	b, _ := json.MarshalIndent(cfg, "", "  ")
	tmp := f + ".tmp"
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, f)
}

func marquerShad(titleID, quoi string) {
	muConfig.Lock()
	if config.ShadFichiers == nil {
		config.ShadFichiers = map[string]string{}
	}
	if config.ShadFichiers[titleID] == "" {
		config.ShadFichiers[titleID] = quoi
	}
	muConfig.Unlock()
	sauverConfig()
}

// retirerProfilShad : « Réinitialiser » — remet l'original de l'utilisateur, ou supprime notre fichier.
func retirerProfilShad(titleID string) {
	titleID = strings.ToUpper(titleID)
	muConfig.Lock()
	quoi := config.ShadFichiers[titleID]
	delete(config.ShadFichiers, titleID)
	muConfig.Unlock()
	f := filepath.Join(dossierShadUtilisateur(), "custom_configs", titleID+".json")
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

// enregistrerProfil : profil propre au jeu (titleID) ou profil commun (titleID vide).
func enregistrerProfil(titleID string, p Profil) error {
	w, h := resolution(p.Resolution)
	p.Resolution = fmt.Sprintf("%dx%d", w, h)
	p.Presentation = presentationValide(p.Presentation)
	p.Frequence = frequenceValide(p.Frequence)
	if p.GPU < -1 || p.GPU > 16 {
		p.GPU = -1
	}
	muConfig.Lock()
	if titleID == "" {
		config.ProfilCommun = &p
	} else {
		if config.Profils == nil {
			config.Profils = map[string]Profil{}
		}
		config.Profils[strings.ToUpper(titleID)] = p
	}
	muConfig.Unlock()
	sauverConfig()
	return nil
}

func oublierProfil(titleID string) {
	muConfig.Lock()
	delete(config.Profils, strings.ToUpper(titleID))
	muConfig.Unlock()
	sauverConfig()
	retirerProfilShad(titleID)
	retirerProfilRPCS3(titleID)
}
