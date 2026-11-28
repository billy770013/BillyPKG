//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const createNoWindow = 0x08000000

var (
	kernel32             = syscall.NewLazyDLL("kernel32.dll")
	procGetDiskFreeSpace = kernel32.NewProc("GetDiskFreeSpaceExW")
)

func cache(c *exec.Cmd) *exec.Cmd {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
	return c
}

func dossierAppli() string {
	d := os.Getenv("APPDATA")
	if d == "" {
		d, _ = os.UserConfigDir()
	}
	return filepath.Join(d, "BillyPKG")
}

func dossierLocal() string {
	d := os.Getenv("LOCALAPPDATA")
	if d == "" {
		d = dossierAppli()
	}
	return filepath.Join(d, "BillyPKG")
}

func placeLibre(dir string) (int64, error) {
	p, err := syscall.UTF16PtrFromString(dir)
	if err != nil {
		return 0, err
	}
	var libre, total, totalLibre uint64
	r, _, e := procGetDiskFreeSpace.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&libre)),
		uintptr(unsafe.Pointer(&total)), uintptr(unsafe.Pointer(&totalLibre)))
	if r == 0 {
		return 0, e
	}
	return int64(libre), nil
}

// ecritureEnCours : vrai si un autre programme a le fichier ouvert en écriture (téléchargement en cours).
func ecritureEnCours(chemin string) bool {
	p, err := syscall.UTF16PtrFromString(chemin)
	if err != nil {
		return false
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_READ, syscall.FILE_SHARE_READ, nil, syscall.OPEN_EXISTING, 0, 0)
	if err != nil {
		return err == syscall.Errno(32) // ERROR_SHARING_VIOLATION
	}
	syscall.CloseHandle(h)
	return false
}

func tuerArbre(pid int) error {
	return cache(exec.Command("taskkill", "/PID", fmt.Sprint(pid), "/T", "/F")).Run()
}

// powershell : lance un petit script PowerShell (fenêtres de choix natives) et renvoie sa sortie en UTF-8.
func powershell(script string) (string, error) {
	tmp := filepath.Join(os.TempDir(), fmt.Sprintf("billypkg-%d.ps1", os.Getpid()))
	// BOM UTF-8 : PowerShell 5 lit alors correctement les accents
	if err := os.WriteFile(tmp, append([]byte{0xEF, 0xBB, 0xBF}, []byte(script)...), 0o600); err != nil {
		return "", err
	}
	defer os.Remove(tmp)
	out, err := cache(exec.Command("powershell", "-NoProfile", "-STA", "-ExecutionPolicy", "Bypass", "-File", tmp)).Output()
	return strings.TrimSpace(strings.TrimPrefix(string(out), "\ufeff")), err
}

func psChaine(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

const psEntete = `[Console]::OutputEncoding = [Text.Encoding]::UTF8
Add-Type -AssemblyName System.Windows.Forms
[System.Windows.Forms.Application]::EnableVisualStyles()
$f = New-Object System.Windows.Forms.Form -Property @{TopMost=$true; ShowInTaskbar=$false; Opacity=0; StartPosition='CenterScreen'; Width=1; Height=1}
$null = $f.Show(); $f.Activate()
`

// choisirFichier : boîte « Ouvrir » de Windows, filtrée sur les pkg.
func choisirFichier(depart string) (string, error) {
	s := psEntete + `$d = New-Object System.Windows.Forms.OpenFileDialog
$d.Title = 'Choisis un paquet PlayStation ou un jeu Switch'
$d.Filter = 'Jeux PlayStation et Switch (*.pkg;*.iso;*.nsp;*.xci;*.nca;*.nro;*.nso)|*.pkg;*.iso;*.nsp;*.xci;*.nca;*.nro;*.nso|Tous les fichiers (*.*)|*.*'
$d.InitialDirectory = ` + psChaine(depart) + `
if ($d.ShowDialog($f) -eq 'OK') { $d.FileName }
$f.Close()`
	return powershell(s)
}

// choisirDossier : la boîte moderne de choix de dossier (IFileOpenDialog), pas l'ancien arbre.
func choisirDossier(depart, titre string) (string, error) {
	s := psEntete + `Add-Type -TypeDefinition @'
using System;
using System.Runtime.InteropServices;
public static class ChoixDossier {
  [ComImport, Guid("DC1C5A9C-E88A-4dde-A5A1-60F82A20AEF7")] class FileOpenDialogRCW {}
  [ComImport, Guid("42f85136-db7e-439c-85f1-e4075d135fc8"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IFileDialog {
    [PreserveSig] int Show(IntPtr parent);
    void SetFileTypes(uint c, IntPtr t); void SetFileTypeIndex(uint i); void GetFileTypeIndex(out uint i);
    void Advise(IntPtr p, out uint c); void Unadvise(uint c); void SetOptions(uint o); void GetOptions(out uint o);
    void SetDefaultFolder(IShellItem i); void SetFolder(IShellItem i); void GetFolder(out IShellItem i);
    void GetCurrentSelection(out IShellItem i); void SetFileName([MarshalAs(UnmanagedType.LPWStr)] string n);
    void GetFileName([MarshalAs(UnmanagedType.LPWStr)] out string n); void SetTitle([MarshalAs(UnmanagedType.LPWStr)] string t);
    void SetOkButtonLabel([MarshalAs(UnmanagedType.LPWStr)] string t); void SetFileNameLabel([MarshalAs(UnmanagedType.LPWStr)] string t);
    void GetResult(out IShellItem i);
  }
  [ComImport, Guid("43826D1E-E718-42EE-BC55-A1E261C37BFE"), InterfaceType(ComInterfaceType.InterfaceIsIUnknown)]
  interface IShellItem { void BindToHandler(IntPtr a, ref Guid b, ref Guid c, out IntPtr d); void GetParent(out IShellItem i);
    void GetDisplayName(uint s, [MarshalAs(UnmanagedType.LPWStr)] out string n); }
  [DllImport("shell32.dll", CharSet=CharSet.Unicode, PreserveSig=false)]
  static extern void SHCreateItemFromParsingName(string p, IntPtr b, ref Guid r, [MarshalAs(UnmanagedType.Interface)] out IShellItem i);
  public static string Choisir(IntPtr parent, string depart, string titre) {
    var d = (IFileDialog)new FileOpenDialogRCW();
    d.SetOptions(0x20 | 0x40 | 0x800);
    d.SetTitle(titre);
    if (!string.IsNullOrEmpty(depart) && System.IO.Directory.Exists(depart)) {
      try { var g = typeof(IShellItem).GUID; IShellItem it; SHCreateItemFromParsingName(depart, IntPtr.Zero, ref g, out it); d.SetFolder(it); } catch {}
    }
    if (d.Show(parent) != 0) return null;
    IShellItem r; d.GetResult(out r); string n; r.GetDisplayName(0x80058000, out n); return n;
  }
}
'@
$r = [ChoixDossier]::Choisir($f.Handle, ` + psChaine(depart) + `, ` + psChaine(titre) + `)
if ($r) { $r }
$f.Close()`
	return powershell(s)
}

// ouvrirExplorateur : ouvre un dossier, ou montre un fichier sélectionné.
func ouvrirExplorateur(chemin string, selectionner bool) error {
	if selectionner {
		return exec.Command("explorer", "/select,", chemin).Start()
	}
	return exec.Command("explorer", chemin).Start()
}

func ouvrirFenetre(url string, x, y, w, h int) {
	var cands []string
	for _, pf := range []string{os.Getenv("ProgramFiles(x86)"), os.Getenv("ProgramFiles")} {
		cands = append(cands, filepath.Join(pf, `Microsoft\Edge\Application\msedge.exe`))
	}
	for _, pf := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LocalAppData")} {
		cands = append(cands, filepath.Join(pf, `Google\Chrome\Application\chrome.exe`))
	}
	args := []string{"--app=" + url, fmt.Sprintf("--window-size=%d,%d", w, h), "--no-first-run",
		"--disable-features=Translate", "--user-data-dir=" + filepath.Join(dossierLocal(), "fenetre")}
	if x >= 0 && y >= 0 {
		args = append(args, fmt.Sprintf("--window-position=%d,%d", x, y))
	}
	for _, exe := range cands {
		if _, err := os.Stat(exe); err == nil {
			if cache(exec.Command(exe, args...)).Start() == nil {
				return
			}
		}
	}
	cache(exec.Command("cmd", "/c", "start", "", url)).Start()
}

func lecteurs() []string {
	var out []string
	for c := 'C'; c <= 'Z'; c++ {
		r := string(c) + `:\`
		if existe(r) {
			out = append(out, r)
		}
	}
	return out
}

var (
	muProc    sync.Mutex
	procCache map[string]bool
	procQuand time.Time
)

// processusOuverts : noms (en minuscules) des programmes ouverts, mis en cache 3 s (tasklist est lent).
func processusOuverts() map[string]bool {
	muProc.Lock()
	defer muProc.Unlock()
	if procCache != nil && time.Since(procQuand) < 3*time.Second {
		return procCache
	}
	out, err := cache(exec.Command("tasklist", "/FO", "CSV", "/NH")).Output()
	m := map[string]bool{}
	if err == nil {
		for _, l := range strings.Split(string(out), "\n") {
			l = strings.TrimSpace(l)
			if strings.HasPrefix(l, `"`) {
				if i := strings.Index(l[1:], `"`); i > 0 {
					m[strings.ToLower(l[1:1+i])] = true
				}
			}
		}
	}
	procCache, procQuand = m, time.Now()
	return m
}
