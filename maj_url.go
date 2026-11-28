package main

// dossierMaj : adresse (se terminant par « / ») d'un dossier web qui contient maj.json
// (+ éventuellement shadps4/shadps4-perso.json). VIDE par défaut = mise à jour automatique
// de BillyPKG et canal shadPS4 « Personnalisée » désactivés.
// Pour activer votre propre serveur de mises à jour, compilez avec :
//
//	go build -ldflags "-X main.dossierMaj=https://exemple.org/billypkg/" .
var dossierMaj = ""
