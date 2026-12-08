package main

// Tests de « Envoyer sur la PS5 » sans console : une fausse PS5 qui parle le
// protocole du DPI d'etaHEN (TCP, {"url":…} → {"res":"0"}) puis télécharge
// vraiment le paquet servi par BillyPKG, comme le ferait la vraie console.

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math/rand"
	"net"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// faussePS5 : écoute en TCP, lit la commande, répond, et télécharge l'URL.
type faussePS5 struct {
	adr        string
	recu       chan []byte // le contenu téléchargé
	urlVue     chan string
	reponse    string // ce qu'elle répond ({"res":"0"} par défaut)
	telecharge bool
	ecoute     net.Listener
}

func lancerFaussePS5(t *testing.T, reponse string, telecharge bool) *faussePS5 {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("écoute impossible : %v", err)
	}
	f := &faussePS5{
		adr: l.Addr().String(), recu: make(chan []byte, 1), urlVue: make(chan string, 1),
		reponse: reponse, telecharge: telecharge, ecoute: l,
	}
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		c.SetDeadline(time.Now().Add(20 * time.Second))
		b := make([]byte, 4096)
		n, err := c.Read(b)
		if err != nil || n == 0 {
			return
		}
		var q struct {
			URL string `json:"url"`
		}
		if json.Unmarshal(b[:n], &q) != nil {
			return
		}
		f.urlVue <- q.URL
		c.Write([]byte(f.reponse))
		c.Close() // etaHEN ferme après sa réponse
		if !f.telecharge {
			return
		}
		rep, err := http.Get(q.URL)
		if err != nil {
			f.recu <- nil
			return
		}
		defer rep.Body.Close()
		d, _ := io.ReadAll(rep.Body)
		f.recu <- d
	}()
	t.Cleanup(func() { l.Close() })
	return f
}

// pkgFactice : un fichier qui commence comme un vrai paquet PS5 (7F 46 49 48).
func pkgFactice(t *testing.T, taille int) string {
	t.Helper()
	d := make([]byte, taille)
	rand.New(rand.NewSource(7)).Read(d)
	copy(d, []byte{0x7F, 'F', 'I', 'H'})
	p := filepath.Join(t.TempDir(), "jeu-test.pkg")
	if err := os.WriteFile(p, d, 0o600); err != nil {
		t.Fatalf("écriture impossible : %v", err)
	}
	return p
}

func TestEnvoyerPS5BoutEnBout(t *testing.T) {
	f := lancerFaussePS5(t, `{"res":"0"}`, true)
	chemin := pkgFactice(t, 300_000)
	attendu, _ := os.ReadFile(chemin)

	var envoye int64
	var mu sync.Mutex
	ctx, stop := context.WithTimeout(context.Background(), 30*time.Second)
	defer stop()
	if err := envoyerPS5(ctx, f.adr, chemin, &envoye, &mu, int64(len(attendu))); err != nil {
		t.Fatalf("l'envoi a échoué : %v", err)
	}

	// la console a-t-elle reçu EXACTEMENT le bon fichier ?
	select {
	case recu := <-f.recu:
		if !bytes.Equal(recu, attendu) {
			t.Fatalf("la PS5 a reçu %d octets au lieu de %d (ou un contenu différent)", len(recu), len(attendu))
		}
	case <-time.After(10 * time.Second):
		t.Fatal("la fausse PS5 n'a rien téléchargé")
	}

	mu.Lock()
	fait := envoye
	mu.Unlock()
	if fait != int64(len(attendu)) {
		t.Fatalf("compteur d'avancement faux : %d au lieu de %d", fait, len(attendu))
	}
}

func TestEnvoyerPS5URLImprevisible(t *testing.T) {
	f := lancerFaussePS5(t, `{"res":"0"}`, true)
	chemin := pkgFactice(t, 2048)
	var envoye int64
	var mu sync.Mutex
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	go envoyerPS5(ctx, f.adr, chemin, &envoye, &mu, 2048)

	var url string
	select {
	case url = <-f.urlVue:
	case <-time.After(10 * time.Second):
		t.Fatal("aucune commande reçue")
	}
	if len(url) < 40 || !bytes.Contains([]byte(url), []byte("jeu-test.pkg")) {
		t.Fatalf("URL inattendue : %s", url)
	}
	// le jeton doit faire 32 caractères : rien d'autre n'est joignable
	u, err := neturl.Parse(url)
	if err != nil {
		t.Fatalf("URL mal formée : %s", url)
	}
	morceaux := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(morceaux) != 2 {
		t.Fatalf("chemin inattendu : %s", u.Path)
	}
	jeton, nom := morceaux[0], morceaux[1]
	if len(jeton) != 32 {
		t.Fatalf("jeton de %d caractères au lieu de 32 : %s", len(jeton), jeton)
	}
	if nom != "jeu-test.pkg" {
		t.Fatalf("nom de fichier inattendu : %s", nom)
	}
	// et une autre adresse sur le même serveur doit être refusée
	rep, err := http.Get("http://" + u.Host + "/" + jeton + "/autre.pkg")
	if err == nil {
		defer rep.Body.Close()
		if rep.StatusCode == 200 {
			t.Fatal("le serveur sert d'autres fichiers que le paquet : fuite")
		}
	}
}

func TestEnvoyerPS5RefusDeLaConsole(t *testing.T) {
	f := lancerFaussePS5(t, `{"res":"5"}`, false)
	chemin := pkgFactice(t, 1024)
	var envoye int64
	var mu sync.Mutex
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Second)
	defer stop()
	err := envoyerPS5(ctx, f.adr, chemin, &envoye, &mu, 1024)
	if err == nil {
		t.Fatal("un refus de la console doit remonter une erreur")
	}
	if !bytes.Contains([]byte(err.Error()), []byte("code 5")) {
		t.Fatalf("erreur peu claire : %v", err)
	}
}

func TestEnvoyerPS5ConsoleEteinte(t *testing.T) {
	// un port fermé sur la machine locale = connexion refusée
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	adr := l.Addr().String()
	l.Close()
	chemin := pkgFactice(t, 512)
	var envoye int64
	var mu sync.Mutex
	err := envoyerPS5(context.Background(), adr, chemin, &envoye, &mu, 512)
	if err == nil {
		t.Fatal("une console injoignable doit remonter une erreur")
	}
	if msg := erreurPS5Fr(err); !bytes.Contains([]byte(msg), []byte("DPI=1")) {
		t.Fatalf("le message devrait expliquer comment activer l'installateur, reçu : %s", msg)
	}
}

func TestEstPkgPS5(t *testing.T) {
	if !estPkgPS5(pkgFactice(t, 64)) {
		t.Fatal("un fichier commençant par 7F 46 49 48 est un paquet PS5")
	}
	// un paquet PS4 (7F 43 4E 54) ne doit PAS partir sur la PS5
	p := filepath.Join(t.TempDir(), "ps4.pkg")
	os.WriteFile(p, append([]byte{0x7F, 'C', 'N', 'T'}, make([]byte, 60)...), 0o600)
	if estPkgPS5(p) {
		t.Fatal("un paquet PS4 ne doit pas être accepté pour la PS5")
	}
}
