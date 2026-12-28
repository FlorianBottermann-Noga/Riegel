# iPhone und iPad filtern

So gelten die Sperren von Riegel auch auf iPhone und iPad, im Heim-WLAN und im Mobilfunk. Dafür braucht es keine App. Denselben Zugang nutzen auch ein [Linux-Laptop](linux-laptop.md), [weitere Windows-PCs](windows-pc.md) und ein [Chromebook](chromebook.md).

## Wie es funktioniert

- Das Gerät bekommt ein Profil (`.mobileconfig`). Danach fragt es die Adressen von Websites verschlüsselt bei Riegel auf dem Rechner zu Hause nach (DNS über HTTPS).
- Gesperrte Namen beantwortet Riegel wie im Heimnetz mit `127.0.0.1`.
- Von außen erreichbar ist nur dieser Zugang, nicht die Verwaltung.
- **Zwei Ports:**
  - **Port im Router:** Er steht im Profil. Vorgabe ist 443. Das iPhone verlangt für diesen Weg offenbar Port 443, siehe [Erkenntnisse](#erkenntnisse).
  - **Port auf diesem Rechner:** Hierhin leitet der Router weiter. Vorgabe ist 8853. Ist er belegt, wählst du einen anderen.
- Jedes Gerät hat eine eigene geheime Adresse der Form `https://<name>.duckdns.org/dns-query/<geheim>`.
  - Wer sie nicht kennt, bekommt nur „404 page not found“.
  - Wer ohne den Namen anfragt, etwa ein Scanner, kommt nicht über den Verbindungsaufbau hinaus.
- Das Zertifikat kommt von Let's Encrypt. Das iPhone vertraut ihm ohne weiteren Schritt.
  - Riegel belegt den Besitz des Namens über einen TXT-Eintrag bei DuckDNS. Dafür ist kein weiterer Port nötig.
  - Riegel erneuert das Zertifikat selbst, sobald ein Drittel seiner Laufzeit übrig ist.
  - Ein Konto mit E-Mail-Adresse ist nicht nötig.
- Ein selbst ausgestelltes Zertifikat ist bewusst nicht vorgesehen. Laut einem Bericht nimmt das iPhone es zwar in Safari an, aber nicht für die verschlüsselte Namensauflösung.
- **Profil per QR-Code:** Riegel zeigt einen QR-Code mit einer Adresse, die 15 Minuten gilt, nach dem ersten Laden nur noch zwei Minuten. Das Gerät lädt darüber sein Profil über denselben Zugang.

## Was du brauchst

- Einen kostenlosen Namen mit Token bei [DuckDNS](https://www.duckdns.org/).
- Riegel als Dienst auf dem Dauerrechner, siehe [Installation](installation.md). Zum Ausprobieren geht auch `.\sainfra.exe lokal --daten .\test-daten --web 127.0.0.1:8054` aus dem entpackten Paket.
- Am Router eine Port-Umleitung (siehe unten).

## Einrichten in Riegel

Unter **Geräte › Zugang von unterwegs**:

1. Bei **„Dein Anschluss“** den DuckDNS-Namen und das Token speichern.
2. Bei **„Zugang“**:
   1. **Port auf diesem Rechner** wählen. Er muss frei sein. Ist er belegt, meldet Riegel das in der Zeile „Zugang“.
   2. **Port im Router** auf 443 lassen.
   3. **„Zugang einschalten“** anhaken und speichern.
3. Etwa zwei Minuten warten und die Seite neu laden. Bei „Zertifikat“ muss „Gültig bis …“ stehen.

## Windows-Firewall

- **Riegel im Fenster:** Windows fragt beim ersten Start nach. Nur **Private Netzwerke** erlauben. Das Heimnetz muss dann in Windows als „Privat“ eingestuft sein.
- **Riegel als Windows-Dienst:** Der Installer legt die Freigabe für Port 8853 selbst an („Riegel: iPhone, iPad und Computer“). Nur mit einem anderen Port legst du sie einmal selbst an; Windows fragt beim Dienst nicht nach, sondern blockiert still.

  In PowerShell als Administrator, mit deinem Port auf diesem Rechner statt 8853:

  ```powershell
  $exe = Join-Path $env:ProgramW6432 'SlowAutomatics Infrastructure\sainfra.exe'
  Remove-NetFirewallRule -Name 'SAInfra-DoH-TCP' -ErrorAction SilentlyContinue
  New-NetFirewallRule -Name 'SAInfra-DoH-TCP' -DisplayName 'Riegel: iPhone und iPad' -Group 'SlowAutomatics Infrastructure Webfilter' -Direction Inbound -Action Allow -Protocol TCP -LocalPort 8853 -Program $exe -Service 'SAInfraCore' -Profile Any
  ```

  - Die Regel lässt nur diesen einen Port und nur den Riegel-Dienst durch.
  - Sie gilt für alle Netzarten (`-Profile Any`). Windows stuft das Heim-WLAN oft als „Öffentlich“ ein. Eine Regel nur für private Netze würde dann nicht greifen.

## Router

Im Router eine Portfreigabe oder Port-Umleitung anlegen. Der Menüpunkt heißt je nach Gerät „Portfreigaben“, „Portfreischaltung“, „Portweiterleitung“ oder „NAT“:

- **Gerät:** der Rechner, auf dem Riegel läuft
- **Protokoll:** TCP
- **Port außen:** 443
- **Port innen:** dein Port auf diesem Rechner, meist 8853

Für Android-Geräte eine zweite Umleitung mit **Port außen 853** und demselben Port innen anlegen, siehe [Android filtern](android.md).

- Fragt der Router nach einem Bereich („von … bis“), bei einem einzelnen Port das Feld „bis“ leer lassen oder denselben Port eintragen.
- Der Rechner sollte im Heimnetz immer dieselbe Adresse bekommen. Viele Router bieten das beim Gerät als feste IPv4-Adresse an.
- Manche Router benutzen Port 443 selbst, etwa für den Fernzugriff auf ihre Oberfläche. Diesen dann ausschalten oder auf einen anderen Port legen.

Riegel stellt den Router nicht selbst ein. Das ginge nur über UPnP, und das ist aus Sicherheitsgründen oft ausgeschaltet.

## Vorprüfung ohne Profil

Am iPhone das WLAN ausschalten und in Safari `https://<name>.duckdns.org/` öffnen.

- **„404 page not found“ ohne Zertifikatswarnung:** Portfreigabe, Firewall und Zertifikat stimmen. In Riegel steht bei „Verbindungen“ jetzt „zuletzt … über Mobilfunk oder ein fremdes WLAN“.
- **Die Seite lädt nicht:** Port-Umleitung, Windows-Firewall und den laufenden Riegel-Dienst prüfen.
- **Zertifikatswarnung:** Riegel hat noch kein Zertifikat, oder ein anderes Gerät antwortet auf Port 443. Den Eintrag „Zertifikat“ in Riegel und die Port-Umleitung prüfen.

## Profil auf das Gerät

1. In Riegel unter **Geräte › Gerät hinzufügen** als Art **iPhone oder iPad** wählen, einen Namen eingeben und **Hinzufügen** drücken. Die Seite des Geräts öffnet sich mit dem QR-Code. Für ein vorhandenes Gerät zeigt **QR-Code zeigen** auf seiner Seite ihn erneut an.
2. Am Gerät das **WLAN ausschalten**. Dann den Code mit der **Kamera** scannen und den Link antippen.
   - Safari meldet „Profil geladen“.
   - Fragt das iPhone nach dem Gerät, **iPhone** wählen, nicht die Apple Watch.
   - In Riegel steht auf der Seite des Geräts jetzt „Einrichtung: Geladen …“.
3. Innerhalb von etwa 8 Minuten die **Einstellungen** öffnen. Ganz oben steht **„Profil geladen“**. Antippen, **Installieren**, Code eingeben, noch einmal **Installieren** und **Fertig**.
   - Der rote Hinweis „Nicht signiert“ ist normal.
   - Wird das Profil nicht rechtzeitig installiert, verwirft das Gerät es. Dann den QR-Code erneut scannen.
4. Unter **Einstellungen › Allgemein › VPN und Geräteverwaltung › DNS** prüfen, dass „Riegel Webfilter“ ausgewählt ist.
5. iCloud Privat-Relay und „Connectivity Assist“ ausschalten. Connectivity Assist steht unter Einstellungen › WLAN ganz unten und beim Heim-WLAN unter (i). Danach das Gerät neu starten.

Ohne QR-Code geht es auch: **Als Datei** lädt das Profil am Rechner. Du schickst es dann per E-Mail an dich selbst und öffnest es in der App „Mail“ oder „Dateien“.

Das Profil enthält die geheime Adresse des Geräts. Es gehört nur auf dieses eine Gerät.

## Wenn das Gerät danach nichts mehr lädt

Zuerst zurück ins Internet: **Einstellungen › Allgemein › VPN und Geräteverwaltung › DNS** und **„Automatisch“** wählen. Das Profil bleibt installiert, ist aber aus.

Dann in Riegel die Seite des Geräts öffnen und nachsehen:

- **„Verbindungen: noch keine seit dem Start“:** Das Gerät erreicht Riegel nicht. Port-Umleitung, Firewall und die Vorprüfung oben prüfen. Im Heim-WLAN kann zusätzlich der NAT-Loopback des Routers fehlen.
- **Verbindungen ja, beim Gerät aber „noch keine Anfrage“ und „… Anfragen abgewiesen“:** Das Gerät fragt mit einer Adresse, die Riegel nicht kennt, etwa aus einem alten Profil. Das Profil löschen und über den QR-Code neu laden.
- **Beim Gerät steigen die Anfragen, Seiten laden trotzdem nicht:** Riegel antwortet, aber die Antworten helfen nicht. Bitte melden, mit dem Inhalt der Karte.

## Gerät entfernen

- Auf dem Gerät unter **Einstellungen › Allgemein › VPN und Geräteverwaltung** das Profil „Riegel – …“ löschen.
- In Riegel das Gerät entfernen. Seine geheime Adresse gilt danach nicht mehr.

Den ganzen Zugang beendest du, indem du ihn in Riegel ausschaltest, im Router die Port-Umleitung für TCP 443 löschst und die Firewall-Regel entfernst: `Remove-NetFirewallRule -Name 'SAInfra-DoH-TCP'` in PowerShell als Administrator.

## Erkenntnisse

Mit einem echten iPhone geprüft sind das Profil über den QR-Code und die Sperren im Heim-WLAN und im Mobilfunk. Dabei hat sich gezeigt:

- **Port 443 muss es sein.** Steht im Profil ein anderer Port, etwa 8853, lädt das iPhone keine Seiten, und bei Riegel kommt nichts an. Apple dokumentiert das nicht. Deshalb nimmt der Router außen 443 an.
- **Im eigenen WLAN** ruft das iPhone die Internetadresse deines Anschlusses auf. Der Router muss solche Anfragen ins Heimnetz zurückleiten (NAT-Loopback). Die meisten können das.
- **„DNS konfigurieren“ beim WLAN bleibt auf „Automatisch“.** Das iPhone schlägt den Namen deines Anschlusses einmal über den normalen DNS-Server des WLANs nach. Steht dort von Hand eine Adresse, die nicht antwortet, lädt im WLAN nichts, im Mobilfunk schon.

**Noch offen:** Was passiert, wenn der Rechner aus oder nicht erreichbar ist? Lädt das Gerät dann ungefiltert oder gar nichts?

## Grenzen

- **Abschaltbar:** Das Profil lässt sich auf dem Gerät löschen oder unter „DNS“ abwählen. Ein Schutz vor dem Entfernen ohne Geräteverwaltung (MDM) ist noch nicht geklärt. Für Kindergeräte ist das ein eigener Schritt.
- **Name öffentlich:** Let's Encrypt trägt jedes Zertifikat in öffentliche Protokolle ein (Certificate Transparency). Der DuckDNS-Name wird dadurch öffentlich bekannt. Die geheimen Geräteadressen bleiben geheim.
- **QR-Code:** Wer den QR-Code innerhalb von 15 Minuten abfotografiert, kann das Profil und damit die geheime Adresse dieses Geräts laden. Den Code also nur zeigen, wenn niemand Fremdes zusieht. Ein neuer Code macht den vorigen ungültig.
- **Abhängig vom Rechner:** Ist der Rechner aus oder nicht erreichbar, hängt das Verhalten vom Gerät ab. Das ist noch nicht geprüft.
- **Keine vollständige Sperre:** DNS-Sperren sind keine vollständigen Zugangssperren. VPN-Apps, iCloud Privat-Relay, Caches und feste IP-Adressen umgehen sie.
- **Noch keine persönlichen Sperren:** Alle Geräte erhalten dieselben Sperren. Persönliche Sperren je Person folgen später. Dafür erkennt Riegel jedes Gerät schon heute an seiner geheimen Adresse.
- **Firewall von Hand:** Für Riegel als Windows-Dienst legt Riegel die Firewall-Regel dieses Zugangs noch nicht selbst an.
