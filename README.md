<p align="center">
  <img src="docs/images/banniere.png" alt="BillyPKG : paquets PS3, PS4, PS5 et jeux Switch, analysés, rangés et lancés dans le bon émulateur" width="100%">
</p>

<p align="center">
  <a href="https://github.com/billy770013/BillyPKG/releases/latest"><img alt="Version" src="https://img.shields.io/github/v/release/billy770013/BillyPKG?label=version&color=0ea5e9&style=for-the-badge"></a>
  <img alt="Windows 10/11" src="https://img.shields.io/badge/Windows-10%20%7C%2011-2563eb?style=for-the-badge&logo=windows11&logoColor=white">
  <img alt="Go" src="https://img.shields.io/badge/Go-1.24-00ADD8?style=for-the-badge&logo=go&logoColor=white">
  <a href="LICENSE"><img alt="Licence MIT" src="https://img.shields.io/badge/licence-MIT-22c55e?style=for-the-badge"></a>
</p>

<p align="center">
  <b>BillyPKG</b> est une petite application Windows qui lit tes paquets de jeux PlayStation et Switch,<br>
  te dit ce qu'ils contiennent, les extrait ou les installe, et les lance dans le bon émulateur, avec un journal en direct et un diagnostic en français si ça plante.
</p>

<p align="center">
  <a href="#-télécharger">Télécharger</a> ·
  <a href="#-fonctionnalités">Fonctionnalités</a> ·
  <a href="#-captures-décran">Captures</a> ·
  <a href="#-utilisation-pas-à-pas">Utilisation</a> ·
  <a href="#-faq--dépannage">FAQ</a> ·
  <a href="#-compiler-depuis-les-sources">Compiler</a> ·
  <a href="#english">English</a>
</p>

---

<p align="center">
  <img src="docs/images/presentation.gif" alt="Aperçu animé de BillyPKG" width="90%">
</p>

## ✨ En bref

- **Un seul outil pour 4 consoles** : glisse un fichier, BillyPKG reconnaît tout seul s'il s'agit d'un paquet **PS3**, **PS4**, **PS5** ou d'un jeu **Switch**.
- **Une vraie bibliothèque** : tous tes jeux au même endroit, avec jaquette, identifiant et version, et un bouton **Jouer** qui lance le bon émulateur.
- **Les émulateurs gérés pour toi** : installés et mis à jour depuis leur **page GitHub officielle**, archives vérifiées. **Tes réglages et tes caches ne sont jamais touchés.**
- **Quand un jeu plante, tu sais pourquoi** : le journal de l'émulateur défile en direct, et BillyPKG explique l'erreur en français, avec quoi faire.
- **Envoyer sur la console, sans clé USB** : un paquet part du PC vers une **PS4** ou une **PS5** débloquée par le réseau, avec l'avancement en direct.
- **Léger et sans installation** : un seul `.exe` d'environ 9 Mo, écrit en Go. L'interface s'ouvre dans une fenêtre Edge et reste 100 % locale.

> [!IMPORTANT]
> BillyPKG **ne fournit, ne télécharge et ne déchiffre aucun jeu, aucune clé ni aucune licence**. Il est fait pour être utilisé avec **tes propres sauvegardes** de jeux et les clés, firmwares et licences de **tes propres consoles**. Voir [Avertissement légal](#%EF%B8%8F-avertissement-légal).

## 🎮 Consoles et émulateurs pris en charge

| Console | Fichiers reconnus | Émulateur piloté | Installation de l'émulateur | Ce que fait BillyPKG |
|:-:|---|---|---|---|
| <img src="https://img.shields.io/badge/PS3-111827?style=flat-square" alt="PS3"> | `.pkg` PS3, `.iso` de disque, dossiers `PS3_GAME` / jeux installés | [RPCS3](https://rpcs3.net) | Automatique (GitHub officiel) | Lit l'en-tête du pkg, l'**installe dans RPCS3**, lance les `.iso` directement, installe le firmware officiel de Sony à ta demande |
| <img src="https://img.shields.io/badge/PS4-2563eb?style=flat-square" alt="PS4"> | `.pkg` PS4 (fpkg / développement), jeux extraits (`eboot.bin` + `sce_sys`) | [shadPS4](https://shadps4.net) + interface Qt | Automatique, canal **Stable / Nightly / Personnalisée** | Analyse, **extrait**, ajoute à la bibliothèque, lance le jeu |
| <img src="https://img.shields.io/badge/PS5-f8fafc?style=flat-square&labelColor=f8fafc&color=f8fafc&logoColor=0f172a" alt="PS5"> | `.pkg` PS5 (fpkg / développement), jeux extraits (`app0` + `param.json`) | [KytyPS5](https://github.com/KytyPS5/KytyPS5) | Automatique (GitHub officiel) | Analyse, **extrait**, ajoute à la bibliothèque, lance le jeu |
| <img src="https://img.shields.io/badge/Switch-e60012?style=flat-square" alt="Switch"> | `.nsp`, `.xci`, `.nro`, `.nso`, `.nca` | [Eden](https://git.eden-emu.dev/eden-emu/eden) | Manuelle (tu choisis son dossier) | Lit ce qui est en clair (PFS0, en-tête `HEAD`), ajoute à la bibliothèque, lance le jeu |

> Les pkg officiels du commerce sont chiffrés par Sony : BillyPKG les **reconnaît** et te l'indique, mais ne les déchiffre pas.

## 🚀 Fonctionnalités

<table>
<tr>
<td width="50%" valign="top">

### 📦 Analyse instantanée
- Reconnaissance par les **octets magiques** : `7F 50 4B 47` (PS3), `7F 43 4E 54` (PS4), `7F 46 49 48` (PS5), `PFS0` / `HEAD` (Switch).
- Nom du jeu, identifiant (`CUSA…`, `PPSA…`, `BLES…`, Title ID Switch), version, catégorie (jeu, mise à jour, DLC), jaquette.
- Détection des fichiers **incomplets** (téléchargement interrompu) et des paquets illisibles.

### 🗂️ Bibliothèque
- Tous les jeux des 4 consoles sur une seule grille, avec jaquette.
- « **Rechercher dans un dossier** » (3 niveaux, sans doublon), « **Ajouter un jeu déjà extrait** », **glisser-déposer**.
- Lit aussi les jeux déjà installés dans RPCS3 (`dev_hdd0/game`, `games.yml`).

### ▶️ Jouer
- Le bouton **Jouer** lance le bon émulateur avec les bons arguments.
- **Réglages par jeu**, appliqués au lancement : résolution, plein écran, synchronisation, FPS affichés, mode Pro, fréquence d'images, cache des shaders…
- Les fichiers de configuration de l'émulateur ne sont modifiés que pour ce jeu, et l'original est conservé.

</td>
<td width="50%" valign="top">

### 📜 Journal en direct et diagnostic
- La sortie de l'émulateur et son fichier journal (`shad_log.txt`, `RPCS3.log`, `eden_log.txt`…) **défilent en direct**.
- Erreurs en rouge, avertissements en orange, filtre « erreurs seulement », copier / enregistrer.
- En cas de plantage, un **diagnostic en français** : code de sortie Windows traduit (`0xC0000005`, `0xC0000409`, `0xC0000135`…), cause probable, quoi faire.
- Un **rapport de partie** prêt à coller dans une demande d'aide.

### 🛠️ Émulateurs à jour, en toute sécurité
- Installation et mise à jour depuis les **releases GitHub officielles**, empreinte SHA-256 vérifiée.
- **Jamais pendant une partie**, et jamais en écrasant `user/`, `config/`, les caches ou les sauvegardes.
- shadPS4 : choix du canal **Stable**, **Nightly** (version de développement du jour) ou **Personnalisée** (ta propre compilation).

### 🔄 Mise à jour de BillyPKG
- Optionnelle : si tu héberges un `maj.json`, BillyPKG se met à jour tout seul, jamais pendant une extraction ou une partie (voir [Compiler](#-compiler-depuis-les-sources)).

</td>
</tr>
</table>

## 🖼️ Captures d'écran

> Les jeux affichés sont des **jeux factices de démonstration** créés pour les captures.

<table>
<tr>
<td width="50%"><img src="docs/images/accueil.png" alt="Accueil : glisser un paquet"><p align="center"><sub><b>Accueil</b> : glisse un paquet ou choisis un dossier déjà extrait</sub></p></td>
<td width="50%"><img src="docs/images/bibliotheque.png" alt="Bibliothèque multi-consoles"><p align="center"><sub><b>Bibliothèque</b> : PS3, PS4, PS5 et Switch au même endroit</sub></p></td>
</tr>
<tr>
<td><img src="docs/images/paquet-ps3.png" alt="Analyse d'un pkg PS3"><p align="center"><sub><b>Paquet PS3</b> : analyse, puis installation dans RPCS3</sub></p></td>
<td><img src="docs/images/paquet-switch.png" alt="Analyse d'un jeu Switch"><p align="center"><sub><b>Jeu Switch</b> : prêt à jouer dans Eden</sub></p></td>
</tr>
<tr>
<td><img src="docs/images/journal-direct.png" alt="Journal en direct"><p align="center"><sub><b>Journal en direct</b> pendant la partie</sub></p></td>
<td><img src="docs/images/diagnostic.png" alt="Diagnostic d'un plantage"><p align="center"><sub><b>Diagnostic</b> en français quand l'émulateur s'arrête</sub></p></td>
</tr>
<tr>
<td><img src="docs/images/parties.png" alt="Historique des parties"><p align="center"><sub><b>Parties</b> : chaque lancement est suivi</sub></p></td>
<td><img src="docs/images/reglages.png" alt="Réglages par jeu"><p align="center"><sub><b>Réglages par jeu</b>, appliqués au lancement</sub></p></td>
</tr>
<tr>
<td colspan="2"><img src="docs/images/emulateurs.png" alt="Gestion des émulateurs"><p align="center"><sub><b>Émulateurs</b> : installés et tenus à jour depuis leur page officielle</sub></p></td>
</tr>
</table>

## 📥 Télécharger

1. Va dans **[Releases](https://github.com/billy770013/BillyPKG/releases/latest)** et télécharge `BillyPKG.exe`.
2. Mets-le où tu veux (le Bureau, par exemple) et double-clique dessus. Aucune installation.
3. Au premier lancement, Windows SmartScreen peut afficher « Windows a protégé votre ordinateur », parce que l'exe n'est pas signé : clique sur **Informations complémentaires → Exécuter quand même**.

**Configuration requise :** Windows 10 ou 11 (64 bits), Microsoft Edge (déjà présent sur Windows), et une carte graphique compatible **Vulkan 1.3** pour les émulateurs.

Tes données (configuration, journaux, outils d'extraction) sont rangées dans `%LOCALAPPDATA%\BillyPKG`.

## 🧭 Utilisation pas à pas

<details open>
<summary><b>PS4 / PS5 : extraire puis jouer</b></summary>

1. Onglet **Émulateurs** → **Installer** shadPS4 (PS4) ou KytyPS5 (PS5).
2. Onglet **Extraire** → glisse ton `.pkg` (ou **Choisir un paquet**).
3. BillyPKG affiche le jeu, sa version et la place nécessaire. Choisis le dossier de destination, puis lance l'**extraction**.
4. À la fin, le jeu est ajouté à la **Bibliothèque** : clique sur **Jouer**.

Un jeu déjà extrait ailleurs ? **Bibliothèque → Ajouter un jeu déjà extrait** ou **Rechercher dans un dossier**.
</details>

<details>
<summary><b>PS3 : installer un pkg ou lancer un disque</b></summary>

1. Onglet **Émulateurs** → installe **RPCS3**, puis **Installer le firmware**. Il est récupéré sur le serveur officiel de Sony, comme le recommande RPCS3.
2. Glisse un `.pkg` PS3 → **Installer dans RPCS3**. L'installation se fait en arrière-plan, sans ouvrir RPCS3.
3. Un `.iso` de disque ou un dossier `PS3_GAME` se lance **directement**, sans rien extraire.
4. Les jeux PSN qui demandent une licence (`.rap`) s'installent, mais ne démarrent qu'avec **ta** licence.
</details>

<details>
<summary><b>Switch : jouer avec Eden</b></summary>

1. Télécharge **Eden** depuis sa [page officielle](https://git.eden-emu.dev/eden-emu/eden/releases), puis indique son dossier dans **Émulateurs → Eden → Changer le dossier d'Eden**.
2. Copie les clés (`prod.keys`, `title.keys`) **extraites de ta propre Switch** dans le dossier ouvert par **Ouvrir le dossier des clés**, puis installe le firmware de ta console depuis Eden.
3. Glisse un `.nsp` ou un `.xci` : il est ajouté à la bibliothèque. Clique sur **Jouer**.

Les mises à jour et les DLC (`.nsp`) sont signalés comme tels : installe-les depuis Eden.
</details>

<details>
<summary><b>Quand un jeu plante</b></summary>

1. Le panneau **Journal** s'ouvre au lancement et affiche le diagnostic dès que l'émulateur s'arrête.
2. **Copier le rapport** copie le résumé complet : jeu, émulateur, version, commande, code de sortie et lignes utiles du journal. Colle-le dans une [issue](https://github.com/billy770013/BillyPKG/issues/new/choose) ou sur le forum de l'émulateur.
3. Les 5 derniers journaux de chaque jeu restent dans `%LOCALAPPDATA%\BillyPKG\journaux`.
</details>

## ❓ FAQ / Dépannage

<details>
<summary><b>« Ce fichier est incomplet »</b></summary>
La taille annoncée dans l'en-tête du paquet est plus grande que le fichier : le téléchargement ou la copie s'est arrêté avant la fin. Télécharge ou copie-le à nouveau.
</details>

<details>
<summary><b>« Ce fichier .nsp n'est pas lisible »</b></summary>
Un vrai <code>.nsp</code> commence par <code>PFS0</code>. Si ce n'est pas le cas, le fichier est abîmé, ou c'est une archive (7z, rar, zip) renommée. Ouvre-le avec 7-Zip pour vérifier.
</details>

<details>
<summary><b>L'émulateur se ferme tout de suite (codes de sortie)</b></summary>

| Code | Signification | Piste |
|---|---|---|
| `0xC0000005` (3221225477) | Accès mémoire interdit | Fonction du jeu pas encore émulée. Essaie une autre version de l'émulateur (Nightly) |
| `0x80000003` (2147483651) | Point d'arrêt / assertion | L'émulateur a rencontré un cas qu'il ne gère pas (souvent un shader). Regarde la ligne `Assertion Failed` dans le journal |
| `0xC0000409` | Dépassement de pile / arrêt forcé | Souvent un bug de l'émulateur : mets-le à jour |
| `0xC0000135` | DLL manquante | Installe les redistribuables Visual C++ 2015-2022 (x64) |

BillyPKG traduit lui-même les codes les plus courants dans son diagnostic.
</details>

<details>
<summary><b>Switch : « clés manquantes » / « Failed to load ROM (0007-000D) »</b></summary>
Eden n'a pas trouvé <code>prod.keys</code>, ou les clés sont plus anciennes que le jeu. Ces clés appartiennent à Nintendo : extrais-les de <b>ta propre Switch</b> (par exemple avec Lockpick_RCM), puis copie-les dans le dossier des clés d'Eden. BillyPKG n'en fournira jamais.
</details>

<details>
<summary><b>PS3 : « firmware absent »</b></summary>
RPCS3 a besoin du firmware officiel de la PS3. Clique sur <b>Installer le firmware</b> dans l'onglet Émulateurs : BillyPKG récupère <code>PS3UPDAT.PUP</code> sur le serveur officiel de Sony, puis l'installe avec <code>rpcs3 --installfw</code>.
</details>

<details>
<summary><b>Le jeu tourne en accéléré</b></summary>
Dans <b>Réglages par jeu</b>, remets la <b>fréquence d'images</b> de shadPS4 sur 60. Au-delà, certains jeux calent leur vitesse sur l'image et tournent trop vite.
</details>

<details>
<summary><b>Mes réglages d'émulateur vont-ils être écrasés ?</b></summary>
Non. Les mises à jour ne remplacent que les fichiers du programme. <code>user/</code>, <code>config/</code>, <code>dev_hdd0/</code>, les caches de shaders et les sauvegardes sont protégés, et un fichier de config existant n'est jamais écrasé.
</details>

## 🔧 Compiler depuis les sources

Prérequis : **Go 1.24+**. Pour l'icône et les informations de version de l'exe, il faut aussi `windres`, depuis `binutils-mingw-w64` ou LLVM.

```bash
git clone https://github.com/billy770013/BillyPKG.git
cd BillyPKG

# ressources Windows (icône, manifeste, version) : optionnel mais conseillé
x86_64-w64-mingw32-windres -i billypkg.rc -o rsrc_windows_amd64.syso -O coff
# ou : llvm-windres --target=x86_64-w64-mingw32 -i billypkg.rc -o rsrc_windows_amd64.syso -O coff

# exe Windows (compilable depuis Linux, macOS ou Windows, sans cgo)
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui -s -w" -o BillyPKG.exe .

# tests
go test ./...
```

**Activer ta propre mise à jour automatique (optionnel).** Par défaut, BillyPKG ne contacte aucun serveur de mise à jour. Pour l'activer, compile avec l'adresse d'un dossier web à toi, qui contient `maj.json` (`{version, fichier, sha256, taille, notes}`) et l'exe :

```bash
GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui -s -w -X main.dossierMaj=https://exemple.org/billypkg/" -o BillyPKG.exe .
```

Le même dossier peut contenir `shadps4/shadps4-perso.json` pour le canal shadPS4 **Personnalisée**.

<details>
<summary><b>Démo Linux et captures d'écran</b></summary>

L'interface tourne aussi sous Linux pour le développement. Il n'y a pas de fenêtre : elle s'ouvre dans un navigateur.

```bash
export BILLYPKG_DEMO=/tmp/demo BILLYPKG_DEMO_EMUS=1
go test -run TestPreparerDemo .          # crée de faux jeux et de faux émulateurs
USERPROFILE=/tmp/demo BILLYPKG_DIR=/tmp/demo/cfg BILLYPKG_JETON_TEST=demo \
BILLYPKG_SANS_FENETRE=1 BILLYPKG_SANS_MAJ=1 go run .
# puis ouvre http://127.0.0.1:47931/?t=demo
```
</details>

## 🏗️ Architecture

BillyPKG est un **serveur HTTP local** (`127.0.0.1:47931`, protégé par un jeton de session) et une **interface web** (`web/index.html`, intégrée à l'exe) ouverte dans une fenêtre Edge en mode application.

| Fichier | Rôle |
|---|---|
| `main.go` | Démarrage, configuration, serveur, routes principales |
| `pkginfo.go` | Lecture des en-têtes PS4/PS5 (`CNT`, `param.sfo`, `param.json`, jaquette) |
| `ps3.go` · `iso.go` | pkg PS3, dossiers PS3, lecteur ISO 9660, RPCS3 (installation, firmware, profils) |
| `switch.go` | `.nsp` (PFS0), `.xci` (`HEAD`), `.nro`/`.nso`/`.nca`, Eden (dossiers, clés, firmware) |
| `extraction.go` · `outils.go` | Extraction PS4/PS5 avec des outils libres vérifiés (SHA-256) |
| `emulateurs.go` · `shad_canal.go` | Installation et mise à jour des émulateurs, canaux shadPS4 |
| `bibliotheque.go` · `jeux_extraits.go` | Bibliothèque, recherche de jeux extraits |
| `parties.go` · `direct.go` · `diagnostic.go` | Lancement, journal en direct, diagnostic des plantages |
| `profils.go` | Réglages par jeu (shadPS4, KytyPS5, RPCS3) |
| `maj.go` · `maj_url.go` | Mise à jour automatique de BillyPKG (désactivée par défaut) |
| `sys_windows.go` · `sys_other.go` | Fenêtre Edge, dossiers et processus, selon le système |

## 🗺️ Feuille de route

- [ ] Reconnaître les archives renommées (`.7z`, `.rar`, `.zip` déguisés en `.nsp` / `.pkg`) avec un message clair
- [ ] Traduction anglaise de l'interface
- [ ] Jaquettes Switch, lues depuis le contrôle NACP quand c'est possible sans clés
- [ ] Profils de réglages pour Eden
- [ ] Exe signé

Tu as une idée ? [Ouvre une issue](https://github.com/billy770013/BillyPKG/issues/new/choose).

## 🙏 Crédits

BillyPKG ne contient pas ces logiciels. Il les **télécharge depuis leur page officielle** et les **lance comme des programmes séparés**. Merci à leurs auteurs :

| Projet | Rôle | Licence |
|---|---|---|
| [shadPS4](https://github.com/shadps4-emu/shadPS4) · [shadPS4 Qt Launcher](https://github.com/shadps4-emu/shadps4-qtlauncher) | Émulateur PS4 | GPL-2.0 |
| [KytyPS5](https://github.com/KytyPS5/KytyPS5) | Émulateur PS5 | GPL-2.0 |
| [RPCS3](https://github.com/RPCS3/rpcs3) | Émulateur PS3 | GPL-2.0 |
| [Eden](https://git.eden-emu.dev/eden-emu/eden) | Émulateur Switch | GPL-3.0 |
| [ShadPs4Plus PKG Extractor](https://github.com/AzaharPlus/shadPS4Plus) | Extraction des pkg PS4 | GPL-2.0 |
| [pkg-to-anyps5](https://github.com/awake-devel/pkg-to-anyps5) | Extraction des pkg PS5 | GPL-3.0 |
| [bodgit/sevenzip](https://github.com/bodgit/sevenzip) | Lecture des archives `.7z` (bibliothèque Go intégrée) | BSD-3-Clause |

Les autres dépendances Go (`klauspost/compress`, `ulikunitz/xz`, `pierrec/lz4`, `andybalholm/brotli`, `spf13/afero`, `hashicorp/golang-lru`, `golang.org/x/text`…) sont sous licences MIT, BSD, Apache-2.0 ou MPL-2.0.

## ⚖️ Avertissement légal

- BillyPKG est un **outil de gestion** : il lit des en-têtes de fichiers, range une bibliothèque et lance des émulateurs. **Il ne contient, ne fournit, ne télécharge et ne déchiffre aucun jeu, aucune clé, aucun firmware de console Switch, ni aucune licence**. Seul le firmware PS3 peut être récupéré, à ta demande, sur le serveur officiel de Sony, comme le recommande RPCS3.
- Utilise-le uniquement avec **des jeux que tu possèdes**, des sauvegardes faites **par toi-même** et les clés, firmwares et licences **de tes propres consoles**. Le respect de la loi de ton pays est de ta responsabilité.
- Les issues qui demandent ou partagent des jeux, des clés ou des liens de téléchargement seront fermées.
- *PlayStation*, *PS3*, *PS4* et *PS5* sont des marques de Sony Interactive Entertainment. *Nintendo Switch* est une marque de Nintendo. BillyPKG est un projet **indépendant**, **non affilié** à ces sociétés ni aux émulateurs cités.

## 📄 Licence

[MIT](LICENSE) © billy770013

---

<a name="english"></a>
<details>
<summary><b>🇬🇧 English</b></summary>

**BillyPKG** is a lightweight Windows app (a single ~9 MB Go executable with a local web UI) that **reads your PS3, PS4, PS5 packages and Switch games**, shows what they contain, extracts or installs them, keeps them in a **multi-console library**, and **launches them in the right emulator**: RPCS3, shadPS4, KytyPS5 or Eden. It shows the emulator **log live**, and gives a **plain-language diagnosis** when a game crashes.

- Detects packages by their magic bytes, shows title, ID, version and cover, and flags incomplete files.
- Installs and updates emulators from their **official GitHub releases** (SHA-256 checked), never during a game, and never touching your settings, caches or saves. shadPS4 channel: Stable, Nightly or Custom.
- Per-game settings: resolution, fullscreen, vsync, FPS counter, Pro mode, frame rate…
- The UI is in **French** for now; an English translation is on the roadmap.

**Download:** grab `BillyPKG.exe` from [Releases](https://github.com/billy770013/BillyPKG/releases/latest). **Build:** `GOOS=windows GOARCH=amd64 go build -ldflags "-H windowsgui -s -w" -o BillyPKG.exe .` (auto-update is disabled unless you build with `-X main.dossierMaj=<your url>`).

**Legal:** BillyPKG does **not** provide, download or decrypt any game, key or license. Use it only with games you own and with keys and firmware dumped from your own consoles. The PS3 firmware can be fetched from Sony's official server on request, as RPCS3 recommends. PlayStation is a trademark of Sony Interactive Entertainment, and Nintendo Switch is a trademark of Nintendo. This project is not affiliated with them. Licensed under **MIT**.
</details>
