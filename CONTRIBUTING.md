# Contribuer à BillyPKG

Merci de ton intérêt !

- **Un bug ?** Ouvre une [issue « Bug »](../../issues/new/choose) et colle le **rapport de partie** (bouton « Copier le rapport » dans le journal).
- **Une idée ?** Ouvre une issue « Idée » avant de coder quelque chose de gros, pour qu'on en discute.
- **Une pull request ?**
  1. `go test ./...` doit passer, et `GOOS=windows go build .` aussi ;
  2. garde le style du projet : code et commentaires en français, pas de dépendance lourde, pas de cgo ;
  3. ajoute un test quand tu ajoutes un format ou un émulateur (de faux fichiers construits dans le test, jamais de vrais jeux).

**Règle absolue :** aucune issue, aucun commit ni aucune PR ne doit contenir ou renvoyer vers des jeux, clés, firmwares de console, licences ou sites de téléchargement. Ce sera fermé sans discussion.
