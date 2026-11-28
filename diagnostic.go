package main

// Diagnostic d'une partie qui s'arrête mal : on lit la sortie de l'émulateur (et son journal), on repère
// les signes connus et on explique en français simple, avec des conseils concrets.

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type Diagnostic struct {
	Grave       bool     `json:"grave"` // plantage (sinon : fermeture normale)
	Titre       string   `json:"titre"`
	Explication string   `json:"explication"`
	Conseils    []string `json:"conseils"`
	Cle         string   `json:"cle"`     // signe reconnu (pour les tests et le rapport)
	Extrait     string   `json:"extrait"` // lignes utiles du journal
	Version     string   `json:"version"` // version de l'émulateur lue dans le journal
	Code        string   `json:"code"`    // code de sortie lisible
}

var (
	reHostExc    = regexp.MustCompile(`(?i)unhandled host exception:.*?code=(\d+)`)
	reFichierCpp = regexp.MustCompile(`(?i)\b(?:in|at)\s+\S*?[\\/]src[\\/]([^\s:]+\.(?:cpp|h|hpp)):(\d+)`)
	reBuildKyty  = regexp.MustCompile(`(?i)Official build (KytyPS5-[\w.-]+)`)
	reNID        = regexp.MustCompile(`(?i)unresolved (?:nid|symbol)s?\b|nid.*not (?:found|resolved)|unimplemented (?:function|syscall|nid)|not implemented|stub(?:bed)? function`)
	reVRAM       = regexp.MustCompile(`(?i)VK_ERROR_OUT_OF_DEVICE_MEMORY|out of (?:device|video) memory|VK_ERROR_OUT_OF_HOST_MEMORY|failed to allocate .*memory`)
	reDevLost    = regexp.MustCompile(`(?i)VK_ERROR_DEVICE_LOST|device lost|TDR`)
	reShader     = regexp.MustCompile(`(?i)shader.*(?:compil|recompil|translat|fail|error)|spir-?v.*(?:fail|error|invalid)|pipeline.*(?:fail|error)`)
	reModule     = regexp.MustCompile(`(?i)(?:failed to load|could not (?:load|find)|missing).{0,40}(?:module|\.sprx|\.prx|libSce\w+)`)
	reEboot      = regexp.MustCompile(`(?i)(?:eboot\.bin|param\.(?:json|sfo)).{0,40}(?:not found|missing|failed|cannot)|(?:cannot|can't|failed to) (?:open|read|load).{0,40}(?:eboot|elf)`)
	reVulkan     = regexp.MustCompile(`(?i)vulkan.{0,40}(?:not supported|unsupported|no (?:suitable|compatible)|failed to (?:create|init))|vkCreateInstance failed`)
	// RPCS3 (messages relevés dans son code source, 0.0.43)
	reVersionLogRPCS3 = regexp.MustCompile(`RPCS3 v?(\d+\.\d+\.\d+-\d+-[0-9a-f]+)`)
	reFirmwareManque  = regexp.MustCompile(`(?i)Firmware is missing|Firmware not installed|firmware_missing`)
	reFirmwareVieux   = regexp.MustCompile(`(?i)Firmware is too old|required firmware version is higher`)
	reLicence         = regexp.MustCompile(`(?i)Can't find RAP file|Failed to decrypt content|decryption_error|Invalid NPDRM license|Failed to decrypt (?:the )?(?:SELF|executable|EDAT|SDAT)`)
	reCleDisque       = regexp.MustCompile(`(?i)Missing decryption key for the disc|Wrong decryption key for the disc|disc_key_(?:missing|invalid)`)
	reBootRPCS3       = regexp.MustCompile(`(?i)Boot failed: reason: ([^,\n]+)|Invalid file or folder|Nothing to boot|Wrong disc location|Invalid dev_bdvd folder`)
	reLLVM            = regexp.MustCompile(`(?i)LLVM: (?:Failed|Verification failed)|PPU LLVM.*(?:fail|error)|Failed to compile`)
	reAssert     = regexp.MustCompile(`(?i)\bassert(?:ion)? (?:failed|fail)\b|\bunreachable\b|\bfatal\b|\bpanic\b|\bunrecoverable\b`)
)

// codeLisible : code de sortie Windows en clair.
func codeLisible(code int) string {
	u := uint32(code)
	switch u {
	case 0:
		return "0 (fermé normalement)"
	case 0xC0000005:
		return fmt.Sprintf("%d (0xC0000005 · accès mémoire interdit)", u)
	case 0xC0000409:
		return fmt.Sprintf("%d (0xC0000409 · erreur interne de l'émulateur)", u)
	case 0xC0000135:
		return fmt.Sprintf("%d (0xC0000135 · fichier de l'émulateur manquant)", u)
	case 0xC000001D:
		return fmt.Sprintf("%d (0xC000001D · instruction processeur non prise en charge)", u)
	case 0xC00000FD:
		return fmt.Sprintf("%d (0xC00000FD · débordement de pile)", u)
	case 0xC0000017:
		return fmt.Sprintf("%d (0xC0000017 · plus assez de mémoire)", u)
	case 1:
		return "1 (erreur)"
	}
	if u > 0xC0000000 {
		return fmt.Sprintf("%d (0x%08X)", u, u)
	}
	return strconv.Itoa(code)
}

// extraireLignes : les lignes qui comptent (erreurs, exceptions, contexte), 40 au plus.
func extraireLignes(journal string) string {
	var garde []string
	lignes := strings.Split(strings.ReplaceAll(journal, "\r\n", "\n"), "\n")
	for i, l := range lignes {
		ll := strings.ToLower(l)
		if strings.Contains(ll, "error") || strings.Contains(ll, "exception") || strings.Contains(ll, "fault") ||
			strings.Contains(ll, "critical") || strings.Contains(ll, "fatal") || strings.Contains(ll, "unresolved") ||
			strings.Contains(ll, "failed") || strings.Contains(ll, "assert") || strings.Contains(ll, "build") ||
			strings.Contains(ll, "<error>") || strings.Contains(ll, "<critical>") {
			garde = append(garde, strings.TrimRight(l, " \t"))
			if strings.Contains(ll, "--- error ---") && i+2 < len(lignes) { // KytyPS5 : le message suit
				garde = append(garde, lignes[i+1], lignes[i+2])
			}
		}
	}
	if len(garde) > 40 {
		garde = garde[len(garde)-40:]
	}
	return strings.TrimSpace(strings.Join(garde, "\n"))
}

// diagnostiquer : sortie de l'émulateur + code de sortie → explication.
func diagnostiquer(emu, journal string, code int, dureeSec int64) *Diagnostic {
	d := &Diagnostic{Code: codeLisible(code), Extrait: extraireLignes(journal)}
	if m := reBuildKyty.FindStringSubmatch(journal); m != nil {
		d.Version = m[1]
	}
	nom := nomEmulateur(emu)
	if emu == "eden" {
		if m := reVersionEden.FindStringSubmatch(journal); m != nil {
			d.Version = strings.TrimSpace(m[1])
		}
		// Eden affiche ses erreurs dans une fenêtre et reste ouvert : on lit son journal même après une fermeture normale
		if diagEden(d, journal, dossierEmulateur("eden")) {
			return d
		}
	}
	if emu == "rpcs3" {
		if m := reVersionLogRPCS3.FindStringSubmatch(journal); m != nil {
			d.Version = m[1]
		}
		// seulement si ça s'est mal passé : le journal de RPCS3 contient aussi des erreurs bénignes
		mal := code != 0 || strings.Contains(journal, "·F ") || reBootRPCS3.MatchString(journal) || (dureeSec > 0 && dureeSec < 20)
		if mal && diagRPCS3(d, journal, code) {
			return d
		}
	}
	host := reHostExc.FindStringSubmatch(journal)
	cpp := reFichierCpp.FindStringSubmatch(journal)
	acces := (host != nil && host[1] == "3221225477") || uint32(code) == 0xC0000005 || strings.Contains(strings.ToLower(journal), "access violation")
	plante := code != 0 || host != nil || strings.Contains(journal, "--- Guest fault context ---") || reAssert.MatchString(journal)

	switch {
	case cpp != nil && strings.Contains(strings.ToLower(cpp[1]), "runtimelinker"):
		d.Cle = "fonction-manquante"
		d.Titre = "Ce jeu n'est pas encore pris en charge par " + nom
		d.Explication = "Le jeu a démarré, puis il a appelé une fonction du système de la console que " + nom +
			" ne sait pas encore imiter (ou imite mal). L'émulateur s'est arrêté à cet endroit précis (" + cpp[1] + ", ligne " + cpp[2] + ")." +
			" Ce n'est pas un problème de ton PC ni de tes réglages."
		d.Conseils = []string{"Relance 2 ou 3 fois avec « Cache des shaders » activé : certains joueurs voient l'erreur disparaître.",
			"Mets " + nom + " à jour : de nouvelles fonctions sont ajoutées presque tous les jours.",
			"Si ça plante toujours au même endroit, il faut attendre une version qui prend ce jeu en charge."}
	case reVRAM.MatchString(journal):
		d.Cle = "vram"
		d.Titre = "Plus assez de mémoire sur la carte graphique"
		d.Explication = "Le jeu demande plus de mémoire vidéo que ta carte n'en a de libre (ta RTX 5050 a 8 Go)."
		d.Conseils = []string{"Baisse la résolution du jeu (1280 × 720 pour tester).", "Ferme les autres programmes qui utilisent la carte graphique (Veyra, OBS, navigateur avec vidéos).",
			"Désactive le mode Pro s'il est activé."}
	case reDevLost.MatchString(journal):
		d.Cle = "carte-graphique"
		d.Titre = "La carte graphique a décroché"
		d.Explication = "Le pilote NVIDIA a coupé le travail de l'émulateur (« appareil perdu ») : une commande graphique a pris trop de temps ou a échoué."
		d.Conseils = []string{"Mets à jour le pilote NVIDIA.", "Désactive les options de compatibilité « relecture » et « calcul rapide des shaders ».", "Relance le jeu."}
	case reVulkan.MatchString(journal):
		d.Cle = "vulkan"
		d.Titre = "Vulkan n'a pas pu démarrer"
		d.Explication = nom + " utilise Vulkan pour l'affichage, et il n'a pas réussi à l'initialiser."
		d.Conseils = []string{"Mets à jour le pilote NVIDIA.", "Dans les réglages du jeu, laisse la carte graphique sur « Automatique »."}
	case reNID.MatchString(journal):
		d.Cle = "fonction-manquante"
		d.Titre = "Il manque une fonction de la console à " + nom
		d.Explication = "Le jeu demande des fonctions du système de la console que " + nom + " n'imite pas encore. Il ne peut pas aller plus loin pour l'instant."
		d.Conseils = []string{"Mets " + nom + " à jour.", "Regarde la liste de compatibilité de l'émulateur pour ce jeu."}
	case reModule.MatchString(journal):
		d.Cle = "module"
		d.Titre = "Un fichier système de la console manque"
		d.Explication = "Le jeu veut charger un module système de la PlayStation qui n'est pas disponible. Ces fichiers appartiennent à Sony : BillyPKG ne peut pas les fournir."
		d.Conseils = []string{"Vérifie que le jeu a été extrait en entier (dossier sce_module présent).", "Mets l'émulateur à jour : il en imite de plus en plus lui-même."}
	case reEboot.MatchString(journal):
		d.Cle = "fichiers-jeu"
		d.Titre = "Les fichiers du jeu sont incomplets"
		d.Explication = "L'émulateur n'a pas trouvé ou pas pu lire le programme du jeu (eboot.bin) ou sa fiche (param)."
		d.Conseils = []string{"Refais l'extraction complète (sans l'option « Seulement les programmes »).", "Vérifie qu'il reste de la place sur le disque."}
	case uint32(code) == 0xC0000135:
		d.Cle = "emulateur-abime"
		d.Titre = nom + " est incomplet"
		d.Explication = "Un fichier de l'émulateur lui-même manque (une DLL)."
		d.Conseils = []string{"Dans Outils, clique « Réinstaller » sur " + nom + "."}
		if emu == "eden" {
			d.Conseils = []string{"Retélécharge Eden sur sa page officielle et remplace tout son dossier (garde le dossier user s'il existe)."}
		}
	case uint32(code) == 0xC000001D:
		d.Cle = "processeur"
		d.Titre = "Instruction du processeur non gérée"
		d.Explication = "Le jeu utilise une instruction du processeur de la console que l'émulateur ne traduit pas sur ton processeur."
		d.Conseils = []string{"Essaie l'option « Compatibilité processeur AMD » dans les réglages du jeu.", "Mets l'émulateur à jour."}
	case acces:
		d.Cle = "acces-memoire"
		d.Titre = "L'émulateur a planté (accès mémoire interdit)"
		d.Explication = "Le jeu a demandé quelque chose que " + nom + " n'a pas bien imité, et l'émulateur a voulu lire une zone de mémoire qui n'existe pas. C'est un plantage de l'émulateur, pas de ton PC."
		d.Conseils = []string{"Relance avec « Cache des shaders » activé.", "Mets " + nom + " à jour.", "Si le plantage revient toujours, le jeu n'est pas encore pris en charge."}
	case reShader.MatchString(journal) && plante:
		d.Cle = "shaders"
		d.Titre = "Problème avec les shaders (effets graphiques)"
		d.Explication = "L'émulateur n'a pas réussi à traduire un effet graphique du jeu pour ta carte."
		d.Conseils = []string{"Active « Cache des shaders » et relance 2 ou 3 fois.", "Désactive « Calcul rapide des shaders » s'il est activé.", "Mets l'émulateur à jour."}
	case plante:
		d.Cle = "plantage"
		d.Titre = nom + " s'est arrêté sur une erreur"
		d.Explication = "L'émulateur s'est fermé tout seul. Le détail technique ci-dessous dit où, mais aucune cause connue n'a été reconnue."
		d.Conseils = []string{"Mets " + nom + " à jour.", "Relance une fois : certains plantages ne se reproduisent pas.", "Copie le rapport : il contient tout ce qu'il faut pour chercher la cause."}
	default:
		d.Cle = "ferme"
		d.Titre = "Partie terminée"
		d.Explication = "L'émulateur s'est fermé normalement."
		return d
	}
	d.Grave = true
	if dureeSec > 0 && dureeSec < 4 && d.Cle == "plantage" {
		d.Explication += " Il s'est arrêté presque tout de suite : le jeu n'a sans doute même pas commencé à charger."
	}
	return d
}

// diagRPCS3 : causes propres à RPCS3, testées avant les causes communes. true = reconnu.
func diagRPCS3(d *Diagnostic, journal string, code int) bool {
	switch {
	case reFirmwareManque.MatchString(journal):
		d.Cle = "firmware"
		d.Titre = "Le firmware PS3 n'est pas installé"
		d.Explication = "RPCS3 a besoin du système de la PS3 (le « firmware ») pour lancer les jeux, et il ne l'a pas."
		d.Conseils = []string{"Dans BillyPKG, onglet Émulateurs, clique « Installer le firmware » : il est pris sur le site officiel de Sony.",
			"Ou dans RPCS3 : Fichier → Installer le firmware, avec le fichier PS3UPDAT.PUP du site de PlayStation."}
	case reFirmwareVieux.MatchString(journal):
		d.Cle = "firmware-ancien"
		d.Titre = "Le firmware PS3 est trop ancien pour ce jeu"
		d.Explication = "Ce jeu demande une version du système de la PS3 plus récente que celle installée dans RPCS3."
		d.Conseils = []string{"Dans Émulateurs, clique « Installer le firmware » pour mettre la dernière version officielle de Sony."}
	case reLicence.MatchString(journal):
		d.Cle = "licence"
		d.Titre = "Il manque la licence de ce jeu"
		d.Explication = "Ce jeu est protégé : pour le lancer, RPCS3 a besoin de sa licence (fichier .rap, liée au compte PSN qui l'a acheté). Sans elle, il ne peut pas lire le programme du jeu. BillyPKG ne fournit pas de licence."
		d.Conseils = []string{"Si tu as acheté ce jeu sur ton compte PSN, la licence se récupère depuis ta propre PS3.",
			"Les jeux gratuits ou en version « démo » n'en ont généralement pas besoin."}
	case reCleDisque.MatchString(journal):
		d.Cle = "cle-disque"
		d.Titre = "Ce disque est encore chiffré"
		d.Explication = "C'est une copie de disque encore protégée : RPCS3 a besoin d'une copie déchiffrée (un dossier avec PS3_GAME) ou de la clé du disque, que BillyPKG ne fournit pas."
		d.Conseils = []string{"Refais la copie de ton disque avec la méthode du guide officiel de RPCS3 (rpcs3.net → Quickstart), qui produit un dossier déchiffré."}
	case reBootRPCS3.MatchString(journal):
		m := reBootRPCS3.FindStringSubmatch(journal)
		d.Cle = "demarrage"
		d.Titre = "RPCS3 n'a pas pu démarrer ce jeu"
		d.Explication = "RPCS3 a refusé de lancer le jeu"
		if m != nil && m[1] != "" {
			d.Explication += " (raison donnée : « " + strings.TrimSpace(m[1]) + " »)"
		}
		d.Explication += ". Le plus souvent, le dossier du jeu est incomplet ou rangé au mauvais endroit."
		d.Conseils = []string{"Vérifie que le dossier contient PS3_GAME/USRDIR/EBOOT.BIN (disque) ou USRDIR/EBOOT.BIN (jeu PSN).",
			"Un jeu de disque ne doit pas être rangé dans dev_hdd0 de RPCS3."}
	case reLLVM.MatchString(journal) && code != 0:
		d.Cle = "ppu-llvm"
		d.Titre = "La préparation du jeu (compilation) a échoué"
		d.Explication = "Au premier lancement, RPCS3 traduit le programme du jeu pour ton processeur (« compilation PPU/SPU »). Cette étape a échoué."
		d.Conseils = []string{"Relance le jeu : la compilation reprend là où elle s'était arrêtée.",
			"Si ça recommence, dans RPCS3, clic droit sur le jeu → « Supprimer le cache PPU », puis relance.", "Mets RPCS3 à jour."}
	default:
		return false
	}
	d.Grave = true
	return true
}

// rapportTexte : ce que copie le bouton « Copier le rapport ».
func rapportTexte(p *Partie) string {
	var b strings.Builder
	fmt.Fprintf(&b, "BillyPKG %s — rapport de partie\n", version)
	fmt.Fprintf(&b, "Jeu : %s (%s) · %s\n", p.Titre, p.TitleID, p.Type)
	fmt.Fprintf(&b, "Émulateur : %s %s\n", p.Emulateur, p.VersionEmu)
	fmt.Fprintf(&b, "Commande : %s\n", p.Commande)
	fmt.Fprintf(&b, "Durée : %d s · code de sortie : %s\n", p.Fin-p.Debut, codeLisible(p.Code))
	if p.Diagnostic != nil {
		fmt.Fprintf(&b, "\n%s\n%s\n", p.Diagnostic.Titre, p.Diagnostic.Explication)
		if p.Diagnostic.Extrait != "" {
			fmt.Fprintf(&b, "\n--- lignes utiles ---\n%s\n", p.Diagnostic.Extrait)
		}
	}
	return b.String()
}
