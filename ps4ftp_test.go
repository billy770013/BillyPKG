package main

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// fauxFTP : un serveur FTP minimal qui note les commandes et garde le fichier reçu.
type fauxFTP struct {
	ln       net.Listener
	mu       sync.Mutex
	cmds     []string
	fichiers map[string][]byte
}

func lancerFauxFTP(t *testing.T) *fauxFTP {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s := &fauxFTP{ln: ln, fichiers: map[string][]byte{}}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.servir(c)
		}
	}()
	t.Cleanup(func() { ln.Close() })
	return s
}

func (s *fauxFTP) servir(c net.Conn) {
	defer c.Close()
	rd := bufio.NewReader(c)
	fmt.Fprintf(c, "220-Bienvenue\r\n220 GoldHEN faux\r\n")
	var dl net.Listener
	for {
		l, err := rd.ReadString('\n')
		if err != nil {
			return
		}
		l = strings.TrimRight(l, "\r\n")
		s.mu.Lock()
		s.cmds = append(s.cmds, l)
		s.mu.Unlock()
		verbe, arg, _ := strings.Cut(l, " ")
		switch verbe {
		case "USER":
			fmt.Fprintf(c, "331 ok\r\n")
		case "PASS":
			fmt.Fprintf(c, "230 ok\r\n")
		case "TYPE":
			fmt.Fprintf(c, "200 ok\r\n")
		case "MKD":
			fmt.Fprintf(c, "550 existe deja\r\n")
		case "PASV":
			dl, _ = net.Listen("tcp", "127.0.0.1:0")
			p := dl.Addr().(*net.TCPAddr).Port
			fmt.Fprintf(c, "227 Passive (9,9,9,9,%d,%d)\r\n", p/256, p%256) // hôte bidon : le client doit l'ignorer
		case "STOR":
			fmt.Fprintf(c, "150 go\r\n")
			dc, _ := dl.Accept()
			var b bytes.Buffer
			b.ReadFrom(dc)
			dc.Close()
			dl.Close()
			s.mu.Lock()
			s.fichiers[arg] = b.Bytes()
			s.mu.Unlock()
			fmt.Fprintf(c, "226 fini\r\n")
		case "NLST":
			fmt.Fprintf(c, "150 go\r\n")
			dc, _ := dl.Accept()
			fmt.Fprintf(dc, "data\r\nsystem\r\n")
			dc.Close()
			dl.Close()
			fmt.Fprintf(c, "226 fini\r\n")
		case "SIZE":
			s.mu.Lock()
			b, ok := s.fichiers[arg]
			s.mu.Unlock()
			if ok {
				fmt.Fprintf(c, "213 %d\r\n", len(b))
			} else {
				fmt.Fprintf(c, "550 absent\r\n")
			}
		case "QUIT":
			fmt.Fprintf(c, "221 bye\r\n")
			return
		default:
			fmt.Fprintf(c, "502 ?\r\n")
		}
	}
}

func TestEnvoiFTPPS4(t *testing.T) {
	s := lancerFauxFTP(t)
	dir := t.TempDir()
	local := filepath.Join(dir, "IV0000-TEST00001_00-BILLY.pkg")
	contenu := append([]byte{0x7F, 'C', 'N', 'T'}, bytes.Repeat([]byte("billy"), 700_000)...) // ~3,5 Mo
	os.WriteFile(local, contenu, 0o644)

	var n int64
	var mu sync.Mutex
	if err := envoyerFTP(context.Background(), s.ln.Addr().String(), local, &n, &mu); err != nil {
		t.Fatal(err)
	}
	recu := s.fichiers["/data/pkg/IV0000-TEST00001_00-BILLY.pkg"]
	if !bytes.Equal(recu, contenu) {
		t.Fatalf("contenu reçu différent : %d octets sur %d", len(recu), len(contenu))
	}
	if n != int64(len(contenu)) {
		t.Fatalf("compteur %d, attendu %d", n, len(contenu))
	}
	vus := strings.Join(s.cmds, "|")
	for _, c := range []string{"USER anonymous", "TYPE I", "MKD /data/pkg", "PASV", "STOR /data/pkg/", "SIZE /data/pkg/"} {
		if !strings.Contains(vus, c) {
			t.Errorf("commande %q jamais envoyée (%s)", c, vus)
		}
	}
	for nom := range s.fichiers {
		if !strings.HasPrefix(nom, "/data/pkg/") {
			t.Errorf("écrit hors de /data/pkg : %s", nom)
		}
	}
}

func TestEnvoiFTPAnnule(t *testing.T) {
	s := lancerFauxFTP(t)
	local := filepath.Join(t.TempDir(), "x.pkg")
	os.WriteFile(local, bytes.Repeat([]byte{1}, 1<<20), 0o644)
	ctx, stop := context.WithCancel(context.Background())
	stop()
	var n int64
	var mu sync.Mutex
	if err := envoyerFTP(ctx, s.ln.Addr().String(), local, &n, &mu); err == nil {
		t.Fatal("un envoi annulé ne doit pas réussir")
	}
}

func TestListerFTP(t *testing.T) {
	s := lancerFauxFTP(t)
	f, err := ftpOuvrir(context.Background(), s.ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer f.fermer()
	noms, err := f.lister(context.Background(), "/")
	if err != nil || len(noms) != 2 {
		t.Fatalf("liste %v %v", noms, err)
	}
}

func TestNomPS4Sur(t *testing.T) {
	for in, want := range map[string]string{`C:\a\Jeu.pkg`: "Jeu.pkg", "../../etc/x.pkg": "x.pkg", "..": "jeu.pkg"} {
		if got := nomPS4Sur(in); got != want {
			t.Errorf("%q → %q, attendu %q", in, got, want)
		}
	}
}
