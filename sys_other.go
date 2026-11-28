//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

func cache(c *exec.Cmd) *exec.Cmd { return c }

func dossierAppli() string {
	if d := os.Getenv("BILLYPKG_DIR"); d != "" {
		return d
	}
	d, _ := os.UserConfigDir()
	return filepath.Join(d, "BillyPKG")
}

func dossierLocal() string { return dossierAppli() }

func placeLibre(dir string) (int64, error) {
	var s syscall.Statfs_t
	if err := syscall.Statfs(dir, &s); err != nil {
		return 0, err
	}
	return int64(s.Bavail) * int64(s.Bsize), nil
}

func ecritureEnCours(string) bool { return false }

func tuerArbre(pid int) error {
	p, err := os.FindProcess(pid)
	if err != nil {
		return err
	}
	return p.Kill()
}

var errPasWindows = errors.New("disponible seulement sur Windows")

func choisirFichier(string) (string, error)         { return "", errPasWindows }
func choisirDossier(string, string) (string, error) { return "", errPasWindows }
func ouvrirExplorateur(string, bool) error          { return errPasWindows }
func ouvrirFenetre(string, int, int, int, int)      {}
func lecteurs() []string                            { return []string{"/"} }

// processusOuverts : sur les machines de test, liste fournie par BILLYPKG_PROCESSUS (« a.exe,b.exe »).
func processusOuverts() map[string]bool {
	m := map[string]bool{}
	for _, n := range strings.Split(os.Getenv("BILLYPKG_PROCESSUS"), ",") {
		if n = strings.TrimSpace(strings.ToLower(n)); n != "" {
			m[n] = true
		}
	}
	return m
}
