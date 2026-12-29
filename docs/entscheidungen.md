# Entscheidungen

Warum Riegel so aufgebaut ist. Wer etwas daran ändern will, spricht es am besten zuerst in einem Issue an.

## Nur ein Webfilter

Riegel sperrt Websites und zeigt auf Wunsch, welche aufgerufen wurden. Mehr soll es nicht können. Kein Clouddienst, kein VPN, keine eigene App für iPhone oder Android: Riegel nutzt, was die Geräte mitbringen.

## Ein Rechner zu Hause steuert alles

- Riegel läuft auf einem Rechner, der immer an ist. Alle Daten bleiben dort.
- **Die Verwaltung gibt es nur auf diesem Rechner.** Sie lauscht nur auf `127.0.0.1` und ist weder im Heimnetz noch im Internet erreichbar. So bleibt die Angriffsfläche klein.
- Unter Windows und Linux arbeiten zwei Dienste: der Webfilter mit eigenem Konto ohne Administratorrechte und ein kleiner Agent, der die Sperren auf dem Rechner selbst durchsetzt.

## Jedes Gerät mit eigener geheimer Adresse

- iPhone, iPad, Chromebook und die Browser auf Laptops fragen über DNS über HTTPS, Android über DNS über TLS („Privates DNS“). Beides ist verschlüsselt und braucht keine App.
- Jedes Gerät hat eine eigene geheime Adresse. Daran erkennt Riegel es, und eine entfernte Adresse gilt sofort nicht mehr.
- DuckDNS gibt dem Anschluss einen festen Namen, Let's Encrypt das Zertifikat dazu. Beides ist kostenlos.
- Auf Windows-PCs und Linux-Laptops stellt Riegel nur die Browser um, über deren offizielle Richtlinien. Das ganze System umzustellen, hieße: kein Internet, sobald der Rechner zu Hause aus ist.

## Normal und erweitert

- Eine normale Sperre lässt sich mit dem Passwort ändern. Eine **erweiterte** Sperre lässt sich nur mit dem Einrichtungsschlüssel aufheben oder abschwächen. Das gilt auch für Ausnahmen, „Immer erlauben“ und mehr Minuten bei „Kurz erlauben“ und das Übernehmen einer Sicherung.
- Ein vergessener Schlüssel lässt sich ersetzen, aber höchstens alle 30 Tage. Riegel zeigt den neuen einmal, und er gilt erst, wenn er abgetippt ist.
- Alle aktiven Sperren gelten zusammen. Eine Ausnahme gilt nur in ihrer eigenen Sperre, „Immer erlauben“ für alle.

## Aktualisieren nur auf Klick

- Riegel sucht nicht von selbst nach neuen Versionen. So baut es keine Verbindung auf, die niemand veranlasst hat, und der Filter startet nicht unerwartet neu.
- Der Webfilter kann sich nicht selbst ersetzen, denn er läuft ohne Administratorrechte. Das übernimmt der Agent, und zwar mit demselben Installer wie beim Befehl. So gibt es nur einen Weg mit Sicherung und Rückweg.

## Umzug mit einer Datei

- Geräte erkennen Riegel an Name, Adresse und Zertifikat. Nimmt der neue Rechner diese Daten mit, merken sie vom Umzug nichts.
- Die Datei ist immer verschlüsselt, denn sie enthält Zugänge und landet leicht in einem Cloudordner. Riegel nutzt dafür das Adminpasswort, damit man sich kein zweites merken muss.
- Riegel lädt sie nirgendwohin. Wo sie liegt, entscheidet, wer sie herunterlädt.

## Der Verlauf ist aus, bis man ihn einschaltet

- Wer ihn einschaltet, sieht die Websites anderer. Deshalb verlangt Riegel jedes Mal die Zusicherung, dass die Betroffenen geschützt sind und niemand heimlich überwacht wird. Eine Einwilligung ersetzt sie nicht.
- Er liegt im Klartext im Datenordner, nur für den Dienst und Administratoren lesbar. Verschlüsseln würde wenig ändern: Der Schlüssel läge daneben.
- Google ist freiwillig und läuft über einen eigenen Zugang in deiner Google Cloud Console. Riegel bringt keinen mit und bekommt vom Herausgeber keinen.

## Keine Code-Signatur

- Ein Zertifikat kostet im Jahr einige Hundert Euro. Die Warnung „Der Computer wurde durch Windows geschützt“ verschwände trotzdem erst, wenn sehr viele Menschen eine Datei geladen haben.
- Stattdessen prüft die [Installation mit einem Befehl](installation.md) die Prüfsumme bei GitHub. Der Installer entfernt danach die Download-Markierung, und Riegel startet ohne Warnfenster.
- Jedes Paket nennt seinen vollständigen Quellcommit. Eine Version entsteht nur von Hand und nur aus einem vollständig grünen Lauf von Riegel CI.

## Technische Namen

Das Programm heißt intern noch `sainfra`, die Dienste `SAInfraCore` und `SAInfraAgent`, die Ordner unter Windows „SlowAutomatics Infrastructure“. Das ist der frühere Projektname. Er bleibt, bis es für vorhandene Installationen einen sicheren Weg zur Umbenennung gibt.

## Nicht-kommerzielle Lizenz

Privatpersonen, gemeinnützige Organisationen, Schulen und Behörden sollen Riegel frei nutzen können. Geld verdienen soll damit niemand ohne Absprache. Deshalb steht Riegel unter der [PolyForm Noncommercial License 1.0.0](../LICENSE). Der Quellcode ist offen einsehbar, „Open Source“ im Sinne der Open Source Initiative ist das aber nicht, denn dafür müsste auch kommerzielle Nutzung erlaubt sein.
