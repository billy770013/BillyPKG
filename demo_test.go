package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestPreparerDemo : crée de faux jeux pour les captures d'écran (BILLYPKG_DEMO=<dossier>), sinon ignoré.
func TestPreparerDemo(t *testing.T) {
	base := os.Getenv("BILLYPKG_DEMO")
	if base == "" {
		t.Skip()
	}
	ic, _ := os.ReadFile("icone.png")
	mk := func(rel, typ, id, titre string, icone bool) {
		d := filepath.Join(base, "Jeux", rel)
		os.MkdirAll(filepath.Join(d, "sce_sys"), 0o755)
		os.WriteFile(filepath.Join(d, "eboot.bin"), make([]byte, 4096), 0o644)
		if typ == "PS4" {
			os.WriteFile(filepath.Join(d, "sce_sys", "param.sfo"), construireSFO(map[string]string{"TITLE": titre, "TITLE_ID": id, "APP_VER": "01.05", "CATEGORY": "gd"}), 0o644)
		} else {
			os.WriteFile(filepath.Join(d, "sce_sys", "param.json"), []byte(`{"titleId":"`+id+`","contentVersion":"01.002.000","localizedParameters":{"defaultLanguage":"fr-FR","fr-FR":{"titleName":"`+titre+`"}}}`), 0o644)
		}
		if icone {
			os.WriteFile(filepath.Join(d, "sce_sys", "icon0.png"), ic, 0o644)
		}
	}
	mk("Jeu de test PS4/CUSA00001", "PS4", "CUSA00001", "Jeu de test PS4", true)
	mk("Homebrew PS4/CUSA12345", "PS4", "CUSA12345", "Homebrew Démo", false)
	mk("Demo PS5 (extrait)/app0", "PS5", "PPSA01234", "Démo PS5", true)
	mk("Autre PS5/app0", "PS5", "PPSA09999", "Test Kyty", false)
	// PS3 (1.2) : RPCS3 avec firmware, un jeu installé, un disque et un pkg
	rp := filepath.Join(base, "RPCS3")
	os.MkdirAll(filepath.Join(rp, "dev_flash", "vsh", "etc"), 0o755)
	os.WriteFile(filepath.Join(rp, "rpcs3.exe"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(rp, "dev_flash", "vsh", "etc", "version.txt"), []byte("release:04.9300:\n"), 0o644)
	os.WriteFile(filepath.Join(rp, ".billypkg-rpcs3.json"), []byte(`{"tag":"build-6ecaa5607ad51159291a82ba78d54fae2fcb8f35","asset":"rpcs3-v0.0.43-20664-6ecaa560_win64_msvc.7z"}`), 0o644)
	ps3 := func(dir string, disque bool, id, titre, cat string) {
		b := dir
		if disque {
			b = filepath.Join(dir, "PS3_GAME")
		}
		os.MkdirAll(filepath.Join(b, "USRDIR"), 0o755)
		os.WriteFile(filepath.Join(b, "USRDIR", "EBOOT.BIN"), make([]byte, 8192), 0o644)
		os.WriteFile(filepath.Join(b, "PARAM.SFO"), construireSFO(map[string]string{"TITLE": titre, "TITLE_ID": id, "APP_VER": "01.00", "CATEGORY": cat}), 0o644)
		os.WriteFile(filepath.Join(b, "ICON0.PNG"), ic, 0o644)
	}
	ps3(filepath.Join(rp, "dev_hdd0", "game", "NPEB00001"), false, "NPEB00001", "Jeu PSN de test", "HG")
	ps3(filepath.Join(base, "Jeux", "Disque PS3"), true, "BLES01234", "Disque PS3 de test", "DG")
	os.MkdirAll(filepath.Join(base, "Downloads"), 0o755)
	os.WriteFile(filepath.Join(base, "Downloads", "Demo.PS3.pkg"), construirePKG3(1, "EP0001-NPEB00002_00-DEMODEMODEMODEMO", 2, 5, 0x0E, [2]byte{1, 3}, 0), 0o644)
	// Switch (1.3) : Eden sur le Bureau (sans clés ni firmware), deux jeux et une mise à jour
	eden := filepath.Join(base, "Desktop", "eden")
	os.MkdirAll(eden, 0o755)
	os.WriteFile(filepath.Join(eden, "eden.exe"), []byte("#!/bin/sh\nexit 0\n"), 0o755)
	sw := filepath.Join(base, "Jeux", "Switch")
	os.MkdirAll(sw, 0o755)
	os.WriteFile(filepath.Join(sw, "Aventure Démo [0100ABCD12340000][v0].nsp"), nspJeu(), 0o644)
	os.WriteFile(filepath.Join(sw, "Kart de test (EU) [0100F00D00110000].xci"), construireXCI(0x40000, false), 0o644)
	os.WriteFile(filepath.Join(sw, "Aventure Démo Update [0100ABCD12340800][v65536].nsp"), construireNSP(map[string]int{"a.nca": 100, "0100abcd123408000000000000000004.tik": 0x2C0}), 0o644)
	// paquets PS4 / PS5 factices (homebrew de démonstration) pour la page « Extraire »
	sfo := construireSFO(map[string]string{"TITLE": "Homebrew Démo", "TITLE_ID": "CUSA12345", "APP_VER": "01.05", "CATEGORY": "gd"})
	os.WriteFile(filepath.Join(base, "Downloads", "Homebrew-Demo-CUSA12345.pkg"), construireCNT("UP0000-CUSA12345_00-HOMEBREWDEMO0000", map[uint32][]byte{0x1000: sfo, 0x1200: ic}), 0o644)
	pj := []byte(`{"titleId":"PPSA01234","contentVersion":"01.002.000","localizedParameters":{"defaultLanguage":"fr-FR","fr-FR":{"titleName":"Démo PS5"}}}`)
	os.WriteFile(filepath.Join(base, "Downloads", "Demo-PS5-PPSA01234.pkg"), construireCNT("EP0000-PPSA01234_00-DEMOPS5000000000", map[uint32][]byte{0x2000: pj, 0x1200: ic}), 0o644)
	// émulateurs factices (scripts) : shadPS4 écrit un petit journal puis s'arrête sur une erreur
	if os.Getenv("BILLYPKG_DEMO_EMUS") != "" {
		shad := filepath.Join(base, "shadPS4")
		os.MkdirAll(shad, 0o755)
		os.WriteFile(filepath.Join(shad, "shadPS4.exe"), []byte("#!/bin/sh\n"+
			"echo '[Loader] <Info> elf.cpp:120 Load: chargement de eboot.bin'\n"+
			"echo '[Render.Vulkan] <Info> instance.cpp:210 Vulkan 1.3, carte graphique trouvée'\n"+
			"echo '[Lib.AudioOut] <Info> sdl_audio_out.cpp:324 OpenDevice: Default Device (48000 Hz)'\n"+
			"sleep 3\n"+
			"echo '[Kernel.Fs] <Error> file_system.cpp:264 open: Opening path /app0/data.bin failed, file does not exist'\n"+
			"echo '[Debug] <Critical> control_flow_graph.cpp:136 EmitLabels: Assertion Failed!'\n"+
			"exit 3\n"), 0o755)
		os.WriteFile(filepath.Join(shad, ".billypkg-shadps4.json"), []byte(`{"tag":"v.0.21.0","asset":"shadps4-win64-sdl-0.21.0.zip"}`), 0o644)
		os.WriteFile(filepath.Join(shad, "shadPS4QtLauncher.exe"), []byte("#!/bin/sh\nexit 0\n"), 0o755)
		os.WriteFile(filepath.Join(shad, ".billypkg-shadps4qt.json"), []byte(`{"tag":"v0.21.0","asset":"shadps4qtlauncher-win64-qt-0.21.0.zip"}`), 0o644)
		ky := filepath.Join(base, "KytyPS5")
		os.MkdirAll(ky, 0o755)
		os.WriteFile(filepath.Join(ky, "kyty_emulator.exe"), []byte("#!/bin/sh\nexit 0\n"), 0o755)
		os.WriteFile(filepath.Join(ky, ".billypkg-kyty.json"), []byte(`{"tag":"KytyPS5-2026-11-26-61db2f8","asset":"KytyPS5-2026-11-26-61db2f8-Windows-x64.zip"}`), 0o644)
		os.MkdirAll(filepath.Join(eden, "user", "keys"), 0o755)
		os.WriteFile(filepath.Join(eden, "user", "keys", "prod.keys"), []byte("# fichier factice de démonstration\n"), 0o644)
		os.MkdirAll(filepath.Join(eden, "user", "nand", "system", "Contents", "registered"), 0o755)
		os.WriteFile(filepath.Join(eden, "user", "nand", "system", "Contents", "registered", "demo.nca"), []byte("x"), 0o644)
	}
}
