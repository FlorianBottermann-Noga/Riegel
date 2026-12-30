# Arbeit an Riegel

Regeln für alle, die am Code arbeiten, Menschen wie KI-Werkzeuge.

- **Produkt:** Riegel ist ein schlanker Webfilter für die eigenen Geräte, gesteuert von einem Rechner zu Hause. Kein Clouddienst, keine eigene App für iPhone oder Android, kein VPN, keine Nutzungsstatistik. Warum, steht in [docs/entscheidungen.md](docs/entscheidungen.md).
- **Oberfläche:** Sie folgt [docs/gestaltung.md](docs/gestaltung.md): ein Stylesheet `web/riegel.css`, eigene Linien-Symbole, keine fremden Symbolsätze, auch auf schmalen Bildschirmen bedienbar. Kurze Sätze, du-Form.
- **Einfach halten:** Was Riegel nicht braucht, wird gelöscht.
- **Technische Kennungen** (Programm `sainfra`, Dienste `SAInfraCore` und `SAInfraAgent`, Datenpfade, Hosts-Markierungen, Namen der Firewall-Regeln) bleiben, bis eine Umbenennung mit Migrationsweg umgesetzt ist.
- **Keine persönlichen Daten:** Nutzerdaten, Schlüssel, Router-Zugänge, IP-Adressen, Rechnernamen und benutzerbezogene Pfade gehören nicht ins Repository, auch nicht in Tests, Bilder oder Commit-Texte. Tests nutzen Beispielnamen.
- **Absender:** Commits und Tags im Namen des Herausgebers tragen ausschließlich `Florian Bottermann-Noga <280512680+FlorianBottermann-Noga@users.noreply.github.com>`, als Autor und als Committer. Keine andere Adresse von ihm in Commit-Texten; in Dateien stehen von ihm nur die Kontaktdaten aus [README](README.md#kontakt). GitHub hält falsche Adressen nicht auf; deshalb vor jedem Hochladen prüfen: `git log --format='%h %ae %ce' origin/main..HEAD`. Wer sonst beiträgt, nutzt die eigene Adresse.
- **Kein fremder Code:** Bibliotheken nur versioniert als Abhängigkeit, mit einer Lizenz, die sich mit der [PolyForm Noncommercial License](LICENSE) verträgt (etwa BSD, MIT, zlib, Apache 2.0, nicht GPL oder AGPL), und mit Lizenztext unter `lizenzen/`. Protokolle und dokumentierte Schnittstellen eigenständig umsetzen.
- **Ehrlich beschreiben:** DNS-Sperren nie als vollständige Zugangssperren darstellen. Geräte im Heimnetz unterscheidet Riegel nach IP-Adresse; NAT, Caches, VPN und feste IP-Adressen begrenzen die Wirkung. Was nicht geprüft ist, steht als „noch nicht geprüft“ in der Anleitung.
- **PowerShell:** Dateien, die Windows PowerShell 5.1 als Datei ausführt, mit UTF-8-BOM speichern. `nrpt_apply.ps1` läuft über `-Command` und bleibt ohne BOM. `installieren.ps1` läuft über `irm … | iex` und bleibt reines ASCII ohne BOM.
- **Geschichte:** Kein Force-Push und keine umgeschriebene History auf `main`.
- **Fertig** ist ein Arbeitspaket, wenn alle Jobs von Riegel CI für genau diesen Commit erfolgreich sind. Keine Prüfung überspringen oder abschalten.
- **Version:** `VERSION` ist die einzige Quelle. Jeder Build weist seinen vollständigen Quellcommit aus.
- **Veröffentlichen:** Nur von Hand über den Ablauf „Riegel veröffentlichen“ auf `main`, aus einem vollständig grünen Lauf von Riegel CI für genau diesen Commit. Keine automatischen Release-Tags, keine Registry-Veröffentlichungen.
- **Vorhandene Installationen** müssen eine Aktualisierung unverändert überstehen: Sperrliste, Passwort, Schlüssel, Geräte, Verlauf und Einstellungen. Die Installer-Prüfungen der CI decken das ab.
