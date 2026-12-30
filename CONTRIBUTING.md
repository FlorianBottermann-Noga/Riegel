# Mitmachen

Fehlermeldungen und Vorschläge sind willkommen. Riegel entsteht in der Freizeit. Ob und wann etwas umgesetzt wird, entscheidet der Herausgeber.

## Bevor du etwas baust

Beschreib die Idee zuerst in einem Issue. Riegel soll ein schlanker Webfilter bleiben, der das sehr gut kann. Was nicht dazu passt, kommt nicht hinein, auch wenn es gut gemacht ist:

- kein Clouddienst, keine eigene App für iPhone oder Android, keine Nutzungsstatistik,
- keine Funktionen jenseits des Webfilters (Hintergrund: [Entscheidungen](docs/entscheidungen.md)),
- die Oberfläche folgt [docs/gestaltung.md](docs/gestaltung.md): ein Stylesheet, eigene Linien-Symbole, auch auf dem Handy bedienbar, kurze und klare Sätze.

Die Regeln für Code, Texte und Prüfungen stehen in [AGENTS.md](AGENTS.md).

## Lokal prüfen

```sh
gofmt -l .
go vet ./...
go test -race ./...
for f in web/*.js browser/*.js werkzeuge/*.mjs; do node --check "$f"; done
```

Die Browserprüfungen brauchen Playwright mit Chromium: `go build -o sainfra-ci.exe .`, dann `node werkzeuge/browser-test.mjs` und die anderen `werkzeuge/*-browser-test.mjs`.

Ein Beitrag ist fertig, wenn alle Jobs von „Riegel CI“ für genau diesen Commit grün sind.

## Lizenz deines Beitrags

Riegel steht unter der [GNU General Public License, Version 3](LICENSE). Mit einem Beitrag (Code, Text, Daten, Grafik) bestätigst du, dass du ihn selbst geschaffen hast oder ihn beitragen darfst, und stellst ihn unter dieselbe Lizenz (GPL-3.0-only). Deine eigenen Rechte an deinem Beitrag bleiben dir.
