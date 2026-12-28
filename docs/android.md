# Android-Smartphone und -Tablet filtern

So gelten die Sperren von Riegel auch auf Android-Smartphones und -Tablets, zu Hause und unterwegs. Auf dem Gerät läuft dafür keine App. Android bringt die Einstellung „Privates DNS“ selbst mit. Gesteuert wird alles vom Rechner zu Hause.

## Wie es funktioniert

- „Privates DNS“ ist DNS über TLS (RFC 7858). Android fragt damit alle Namen verschlüsselt bei einem selbst gewählten Namen nach, im WLAN und im Mobilfunk.
- Jedes Android-Gerät bekommt in Riegel einen eigenen Namen, zum Beispiel `k7q4m2xd9p.<name>.duckdns.org`. DuckDNS leitet auch diese Namen auf deinen Anschluss.
- Android verbindet sich immer mit Port 853. Der Router leitet ihn auf denselben Port des Rechners weiter wie den Zugang für iPhone und Co. (8853). Riegel erkennt am Namen, welches Gerät fragt.
- Das Zertifikat von Let's Encrypt gilt dann auch für `*.<name>.duckdns.org`. Riegel holt es beim ersten Android-Gerät von selbst, das dauert etwa drei Minuten. Die Namen der Geräte stehen so nicht in den öffentlichen Zertifikatsprotokollen.

## Was du brauchst

- Den eingeschalteten Zugang unter **Geräte › Zugang von unterwegs**, wie in [iPhone und iPad filtern](iphone-und-ipad.md) beschrieben.
- Im Router eine **zusätzliche Weiterleitung:** außen TCP-Port **853**, innen der Port von Riegel (meist 8853), an den Rechner mit Riegel. Siehe [Router](iphone-und-ipad.md#router). Die Freigabe für 8853 in der Firewall des Rechners gibt es schon.
- Android 9 oder neuer.

## Einrichten

1. In Riegel unter **Geräte › Gerät hinzufügen** als Art **Android-Smartphone** oder **Android-Tablet** wählen, einen Namen eingeben und **Hinzufügen** drücken.
2. Riegel zeigt einen QR-Code und den Namen für „Privates DNS“. Steht dort „Riegel holt gerade das Zertifikat für Android“, etwa drei Minuten warten.
3. Den QR-Code mit der Kamera des Android-Geräts scannen und den Link öffnen. Die Seite zeigt den Namen. **Kopieren** drücken.
   - Ohne Kamera: den Namen aus Riegel abtippen.
   - Der QR-Code gilt 15 Minuten, nach dem ersten Laden nur noch zwei Minuten. **QR-Code zeigen** auf der Seite des Geräts zeigt einen neuen.
4. Einstellungen öffnen und oben nach **Privates DNS** suchen. Je nach Hersteller steht es unter „Netzwerk und Internet“ oder „Verbindungen › Weitere Verbindungseinstellungen“.
5. **Hostname des privaten DNS-Anbieters** wählen, den Namen einfügen und speichern.
6. Eine Seite öffnen, etwa `wikipedia.org`. Lädt sie, ist das Gerät eingerichtet.
7. In Riegel unter **Geräte** nachsehen. Beim Gerät steht „Zuletzt …“, auf seiner Seite auch „zu Hause“ oder „unterwegs“.

## Prüfen

- Eine gesperrte Seite öffnen. Der Browser findet sie nicht. In Riegel steigt beim Gerät die Zahl der Anfragen.
- Im Mobilfunk, mit ausgeschaltetem WLAN, steht beim Gerät „unterwegs“.

## Zurücknehmen

Am Gerät „Privates DNS“ auf **Automatisch** stellen. Erst dann das Gerät in Riegel entfernen. Andersherum lädt das Gerät bis zum Umstellen keine Seiten mehr.

## Wenn das Gerät nichts mehr lädt

Mit einem eingetragenen Namen weicht Android nicht auf die normale Namensauflösung aus. Ist der Rechner zu Hause aus, fehlt die Weiterleitung von Port 853 oder ist das Zertifikat noch nicht da, meldet Android „Kein Internet“ oder „Auf privaten DNS-Server kann nicht zugegriffen werden“. Dann „Privates DNS“ auf „Automatisch“ stellen.

## Grenzen

- **Nicht festsetzbar:** Jeder, der das Gerät bedient, kann „Privates DNS“ zurückstellen. Festsetzen lässt es sich nur mit einer Geräteverwaltung wie Family Link oder einer Firmenverwaltung.
- **Name sichtbar:** Beim Verbindungsaufbau nennt Android den Namen des Geräts unverschlüsselt. Wer das Netz mitliest, kann ihn sehen. Er öffnet nur den Filter, nicht die Verwaltung. Ein entferntes Gerät verliert ihn sofort.
- **Keine vollständige Sperre:** DNS-Sperren sind keine vollständigen Zugangssperren. VPN-Apps, Proxys, Caches und feste IP-Adressen umgehen sie. Manche Apps und Browser nutzen eine eigene Namensauflösung.
- **Gerätetest:** Ein Test an einem echten Android-Gerät steht aus. Die Bezeichnungen in den Einstellungen weichen je nach Hersteller ab; die Suche nach „Privates DNS“ findet die Einstellung.
