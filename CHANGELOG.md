# Journal des versions

## 1.5 — Envoyer sur la PS5
- **Envoyer sur la PS5** : un paquet PS5 part du PC vers une **PS5 débloquée (etaHEN)** par le réseau, sans clé USB.
- Ça ne marche pas comme sur PS4 : l'installateur d'etaHEN (**DPI**, TCP **9090**) reçoit une adresse et **c'est la console qui télécharge le paquet elle-même**. BillyPKG publie donc le fichier sur le réseau local, sur un port libre et à une adresse contenant un jeton aléatoire : **ce seul fichier est joignable**, rien d'autre n'est exposé.
- Avancement en direct (octets, vitesse, temps restant), annulation, et des messages qui disent quoi faire quand la console ne répond pas.
- Sur la PS5 : etaHEN chargé, avec `DPI=1` dans `/data/etaHEN/config.ini`.
- ⚠️ **À tester sur une vraie console.** Cette fonction suit la documentation d'etaHEN et passe des tests automatisés contre une PS5 simulée, mais elle n'a pas encore été essayée sur une PS5 débloquée réelle — l'installateur d'etaHEN est lui-même annoncé « en travaux ». Les retours sont les bienvenus.

## 1.4 — Envoyer sur la PS4
- **Envoyer sur la PS4** : un paquet PS4 part du PC vers une **PS4 débloquée** par le réseau (serveur FTP de GoldHEN, port 2121), sans clé USB. Il arrive dans `/data/pkg`.
- Avancement en direct, annulation, vérification de la taille reçue, et des messages clairs quand le FTP est fermé ou la console introuvable.
- Sur la PS4 : Debug Settings → Package Installer, « Package source » sur ALL.

## 1.3 — Nintendo Switch et canaux shadPS4
- **Switch** : 4e console. Fichiers `.nsp`, `.xci`, `.nro`, `.nso` et `.nca` reconnus en lisant seulement ce qui est en clair (conteneur PFS0, en-tête `HEAD`). Les mises à jour et les DLC sont signalés comme tels.
- Lancement dans **Eden** (`eden.exe [-f] -g <jeu>`), journal `eden_log.txt` suivi en direct, diagnostic des clés absentes ou trop anciennes, du format non reconnu et de Vulkan.
- Carte Eden dans l'onglet Émulateurs : clés et firmware présents ou absents, « Ouvrir le dossier des clés », « Changer le dossier d'Eden ».
- **shadPS4 : choix du canal** Stable / Nightly / Personnalisée (remplace l'ancien interrupteur « versions de test »).
- Mention d'usage légal dans l'onglet Outils.

## 1.2.1 — Images disque PS3
- Les `.iso` de disque PS3 sont reconnus (lecteur ISO 9660 intégré), ajoutés à la bibliothèque et lancés **directement** dans RPCS3.
- Un ISO chiffré sans sa clé donne un message clair. BillyPKG ne déchiffre aucun disque.

## 1.2 — PS3 et RPCS3
- RPCS3 devient le 3e émulateur, installé et mis à jour depuis ses releases officielles (archive `.7z`).
- pkg PS3 : lecture de l'en-tête en clair (DRM, type, version, firmware demandé) et **installation dans RPCS3** en arrière-plan (`--installpkg`).
- Jeux PS3 reconnus (disque `PS3_GAME`, jeux installés, `games.yml`), journal `RPCS3.log` en direct, diagnostic dédié.
- Installation du firmware officiel depuis le serveur de Sony, à la demande.
- Compteur de FPS RPCS3 et fréquence d'images shadPS4 dans les réglages par jeu.

## 1.1 — Bibliothèque, parties et journal en direct
- Bibliothèque multi-consoles : « Ajouter un jeu déjà extrait », « Rechercher dans un dossier », glisser-déposer.
- Bouton **Jouer**, suivi des parties, **journal en direct** (filtre erreurs, copier, enregistrer), **diagnostic en français** des plantages.
- Réglages par jeu et compteur de FPS (shadPS4, KytyPS5).
- Installation et mise à jour des émulateurs depuis GitHub, sans toucher aux réglages ni aux caches.
- Mise à jour automatique de BillyPKG.

## 1.0 — Première version
- Analyse instantanée des pkg PS4 et PS5 (nom, identifiant, version, jaquette).
- Extraction avec des outils libres téléchargés depuis leur page officielle et vérifiés (SHA-256).
- Historique des extractions.
