<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="../preview/logo_dark.svg">
    <img width="500" src="../preview/logo.svg" alt="atvloadly">
  </picture>
</p>


<div align="center">

[![platform](https://img.shields.io/badge/platform-linux%20%7C%20openwrt%20%7C%20macos%20%7C%20windows-989898)](https://github.com/bitxeno/atvloadly/releases)
[![release](https://img.shields.io/docker/v/bitxeno/atvloadly?label=docker%20latest&sort=semver)](https://hub.docker.com/r/bitxeno/atvloadly)
[![Docker Image Size](https://img.shields.io/docker/image-size/bitxeno/atvloadly)](https://hub.docker.com/r/bitxeno/atvloadly)
[![Docker Pulls](https://img.shields.io/docker/pulls/bitxeno/atvloadly)](https://hub.docker.com/r/bitxeno/atvloadly)
[![license](https://img.shields.io/github/license/bitxeno/atvloadly)](https://github.com/bitxeno/atvloadly/blob/master/LICENSE)

</div>

<div align="center">

[English](../../README.md) | Deutsch | [Français](README_fr.md) | [Italiano](README_it.md) | [Svenska](README_sv.md) | [中文](README_cn.md) | [Српски (ћирилица)](README_sr.md) | [Srpski (latinica)](README_sr_Latn.md) | [Русский](README_ru.md) | [Tiếng Việt](README_vi.md)

</div>

atvloadly ist ein Webdienst, mit dem du Apps per Sideloading auf dem Apple TV installieren kannst. Als Sideloading-Technik kommt [Impactor](https://github.com/claration/Impactor) zum Einsatz; die Apps werden automatisch aufgefrischt, damit sie dauerhaft nutzbar bleiben. atvloadly läuft als Docker-Dienst unter Linux/OpenWrt oder als native Desktop-App unter macOS und Windows.

## Funktionen

* Betrieb in Docker (Linux/OpenWrt) oder als native Desktop-App (macOS / Windows)
* Koppeln mit dem Apple TV
* Automatisches Auffrischen von Apps
* Überwachung von GitHub-Releases / AltStore-Quellen mit manuellen oder automatischen App-Updates
* Mehrere Apple-ID-Accounts
* Signieren mit einem eigenen Zertifikat (P12 + Bereitstellungsprofil), ganz ohne Apple-ID
* Mehrsprachige Oberfläche (i18n)
* Installation einer App unter einer eigenen Bundle-ID (Apple-ID oder P12) neben der Original-App

## Screenshots

<p align="center">
  <img width="600" src="../preview/home_en.png">
</p>
<p align="center">
  <img width="600" src="../preview/install_en.png">
</p>

## Installation

### Docker (Linux/OpenWrt)

1. Auf dem Linux/OpenWrt-Host muss `avahi-daemon` installiert sein.
   
   **OpenWrt：**
   ```
   opkg install avahi-dbus-daemon
   /etc/init.d/avahi-daemon start
   ```
   
   **Ubuntu:**
   ```
   sudo apt-get -y install avahi-daemon
   sudo systemctl restart avahi-daemon
   ```

2. Installiere atvloadly mit dem folgenden Befehl. Denk daran, das eingebundene Verzeichnis anzupassen.
   
   **Docker:**
   ```
   docker run --security-opt seccomp:unconfined -d --name=atvloadly --restart=always -p 5533:80 -v /path/to/mount/dir:/data -v /var/run/dbus:/var/run/dbus -v /var/run/avahi-daemon:/var/run/avahi-daemon bitxeno/atvloadly:latest
   ```

   Die Verzeichnisse `/var/run/dbus` und `/var/run/avahi-daemon` des Hosts müssen für den Docker-Container freigegeben werden.

   Wenn du das HOST-Netzwerk verwenden und den Port ändern möchtest, kannst du dem Container eine Umgebungsvariable mitgeben:

   ```
   SERVICE_PORT=5533
   ```

   **Docker Compose:**
   ```
   wget https://raw.githubusercontent.com/bitxeno/atvloadly/refs/heads/master/docker-compose.yml
   docker compose pull
   docker compose up -d
   ```

### Desktop-App (macOS / Windows)

**macOS 15+ (empfohlen, Homebrew):**

```
brew install --cask bitxeno/tap/atvloadly
```

**Windows 10/11 (x64 / arm64):**

Lade das Installationsprogramm (`.exe`) unter [Releases](https://github.com/bitxeno/atvloadly/releases) herunter und führe es aus.



## Erste Schritte

### Vorbereitung (sehr wichtig‼️)

1. Ein Wegwerf-Account
> Eine eigene Apple-ID nur für die Installation; kostenlose Accounts und Developer-Accounts funktionieren beide (**Verwende aus Sicherheitsgründen nicht deinen normalen Account, sondern lege einen eigenen Wegwerf-Account für die Installation an!**)
> Eine kostenlose Apple-ID erlaubt nur wenige Signaturzertifikate, die sich alle Sideloading-Tools teilen, die diesen Account verwenden. Wenn atvloadly kein neues Zertifikat anlegen kann, weil der Account voll ist, widerruft es nie selbstständig eines: Die Installationsseite fragt dich, welches Zertifikat (falls überhaupt) widerrufen werden darf.
2. Ein Telefon für die Zwei-Faktor-Authentifizierung
> atvloadly muss als vertrauenswürdiges Gerät autorisiert werden (es gibt sich als MacBook aus). Bei der Anmeldung schickt Apple einen Bestätigungscode an die hinterlegte Telefonnummer deines Accounts oder an ein Gerät, das bereits mit dem Installations-Account angemeldet ist. Bestätige die Anmeldung zeitnah.

### Ablauf

1. Öffne auf dem Apple TV die Einstellungen und wähle `Fernbedienungen und Geräte -> Fernbedienungs-App und Geräte`, um den Kopplungsmodus zu aktivieren.
2. Öffne die Weboberfläche; dort wird normalerweise das koppelbare `Apple TV` angezeigt.
3. Klicke auf das `Apple TV`, um die Kopplungsseite zu öffnen, und schließe die Kopplung ab.
4. Nach erfolgreicher Kopplung kehrst du zur Startseite zurück, wo das verbundene `Apple TV` angezeigt wird.
5. Klicke auf das verbundene `Apple TV`, um die Installationsseite zu öffnen, wähle die gewünschte IPA-Datei aus und klicke auf `Installieren`.

### Signieren mit externem Zertifikat (P12)

Wenn du bereits ein Code-Signing-Zertifikat besitzt, kannst du dessen `.p12` (mit Passwort, das auch leer sein darf) und ein passendes `.mobileprovision`-Profil importieren (für ein Apple TV ein **tvOS**-Profil, das die UDID des Apple TV enthält) und dann auf der Installationsseite **Externes Zertifikat** wählen. Es wird keine Apple-ID abgefragt oder verwendet. So signierte Apps werden nicht automatisch aufgefrischt: Sie laufen ab, sobald das Zertifikat oder das Profil abläuft (je nachdem, was zuerst eintritt), und eine Neuinstallation mit demselben Zertifikat und Profil verlängert dieses Datum nicht. Installiere oder aktualisiere die App nach dem Austausch des Profils (oder mit einer neuen Identität) erneut, um das neue Ablaufdatum zu übernehmen. Solche Apps können aus einer Quelle (GitHub-Releases oder AltStore) installiert werden und diese überwachen; Updates werden mit derselben Identität signiert.

Die privaten Schlüssel werden mit einer Schlüsseldatei der Installation verschlüsselt gespeichert (`signing.key_file`, Standard: `/data/keys/signing-identity.key`): Sichere sie zusammen mit der Datenbank. atvloadly hat keine Authentifizierung, betreibe es daher nur in einem vertrauenswürdigen Netzwerk.

[>> Anleitung zum externen Zertifikat (auf Englisch)](../external-certificate.md)

## FAQ

1. Wie viele Apps kann ich mit einem kostenlosen Account installieren?

> Mit jeder kostenlosen Apple-ID lassen sich bis zu 10 Apps registrieren und bis zu 3 Apps gleichzeitig aktivieren. Installierst du mehr als 3, sind zuvor installierte Apps nicht mehr nutzbar.

2. Das Apple TV wird nicht gefunden

> 1. Schalte das VPN aus, starte das Apple TV neu, aktiviere erneut den Kopplungsmodus, stelle sicher, dass unter **[Werkzeuge]** Geräte vom Typ `_remotepairing-manual-pairing._tcp` gefunden werden, und kopple erneut.
>
> 2. Starte den Dienst `avahi-daemon` neu.
>
> 3. Verwende `privileged: true` in deiner docker-compose.yml bzw. `--privileged` in deinem `docker run`-Befehl statt `--security-opt seccomp:unconfined`.
>
> 4. Bei der Desktop-App (macOS / Windows) wird kein avahi-daemon verwendet: Prüfe, ob sich das Apple TV im selben Netzwerk befindet und die lokale Firewall der App mDNS erlaubt.

3. Die Anmeldung beim Apple-Account schlägt fehl

> Möglicherweise wurde Apples Risikoerkennung ausgelöst; für bestimmte Regionen gibt es Anmeldebeschränkungen. Versuche es alternativ mit einem neuen Account.

4. Die IPA stürzt nach der Installation ab

> Benötigt die IPA Berechtigungen wie CloudKit, können nur kostenpflichtige Developer-Accounts sie signieren und aktivieren. Beim Sideloading mit atvloadly wird der `Bundle Identifier` der IPA geändert; manche IPAs schränken das ein und stürzen deshalb ab.

5. Die Installation schlägt nach einem Systemupdate fehl

> Nach einem Systemupdate musst du das Gerät erneut koppeln. Neu erschienene Systemversionen werden in der Regel noch nicht unterstützt. Es wird empfohlen, automatische Systemupdates zu deaktivieren.

6. Kann ich ein app-spezifisches Passwort verwenden? Ist das sicherer?

> Das wird derzeit nicht unterstützt.

## API

- `/healthcheck`: Gibt den Zustand des Dienstes zurück (200 bedeutet normal, 503 bedeutet, dass eine App abgelaufen ist).

- `/mcp`: MCP-Dienst-API (Streamable-HTTP-Transport), über die ein KI-Agent Apps installieren oder auffrischen kann.


## Selbst bauen

[>> Wiki](https://github.com/bitxeno/atvloadly/wiki/How-to-build)

## Danksagungen

[Impactor](https://github.com/claration/Impactor): der Sideloading-Kern

[idevice](https://github.com/jkcoxson/idevice): libimobiledevice in reinem Rust

[usbmuxd2](https://github.com/tihmstar/usbmuxd2): usbmuxd-Implementierung für Linux

[frida-core:](https://github.com/frida/frida-core): Referenz für die Remote-Pairing-Verbindung

## Haftungsausschluss

* Diese Software dient ausschließlich Lern- und Austauschzwecken. Der Autor übernimmt keinerlei rechtliche Verantwortung für Sicherheitsrisiken oder Schäden, die durch die Nutzung dieser Software entstehen.
* Vor der Nutzung solltest du die damit verbundenen Risiken verstehen und selbst tragen, einschließlich, aber nicht beschränkt auf die Sperrung deines Accounts; diese stehen in keinem Zusammenhang mit dieser Software.
