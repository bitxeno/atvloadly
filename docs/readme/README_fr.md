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

[English](../../README.md) | [Deutsch](README_de.md) | Français | [Italiano](README_it.md) | [Svenska](README_sv.md) | [中文](README_cn.md) | [Српски (ћирилица)](README_sr.md) | [Srpski (latinica)](README_sr_Latn.md) | [Русский](README_ru.md) | [Tiếng Việt](README_vi.md)

</div>

atvloadly est un service web qui permet de faire du sideloading d'applications sur l'Apple TV. Il s'appuie sur [Impactor](https://github.com/claration/Impactor) comme technologie sous-jacente et actualise automatiquement les applications pour garantir leur disponibilité à long terme. Il fonctionne comme un service Docker sous Linux/OpenWrt ou comme une application de bureau native sous macOS et Windows.

## Fonctionnalités

* Fonctionnement en Docker (Linux/OpenWrt) ou en application de bureau native (macOS / Windows)
* Prise en charge de l'appairage de l'Apple TV
* Prise en charge de l'actualisation automatique des applications
* Suivi des releases GitHub / des sources AltStore, avec mises à jour manuelles ou automatiques des applications
* Utilisation de plusieurs comptes Apple ID
* Signature avec votre propre certificat (P12 + profil de provisionnement), sans Apple ID
* Prise en charge de l'i18n
* Installation d'une application sous un identifiant de bundle personnalisé (Apple ID ou P12), à côté de l'application d'origine

## Captures d'écran

<p align="center">
  <img width="600" src="../preview/home_en.png">
</p>
<p align="center">
  <img width="600" src="../preview/install_en.png">
</p>

## Installation

### Docker (Linux/OpenWrt)

1. L'hôte Linux/OpenWrt doit installer `avahi-daemon`.
   
   **OpenWrt :**
   ```
   opkg install avahi-dbus-daemon
   /etc/init.d/avahi-daemon start
   ```
   
   **Ubuntu :**
   ```
   sudo apt-get -y install avahi-daemon
   sudo systemctl restart avahi-daemon
   ```

2. Reportez-vous à la commande suivante pour l'installation ; pensez à modifier le répertoire de montage.
   
   **Docker :**
   ```
   docker run --security-opt seccomp:unconfined -d --name=atvloadly --restart=always -p 5533:80 -v /path/to/mount/dir:/data -v /var/run/dbus:/var/run/dbus -v /var/run/avahi-daemon:/var/run/avahi-daemon bitxeno/atvloadly:latest
   ```

   Les répertoires `/var/run/dbus` et `/var/run/avahi-daemon` de la machine hôte doivent être partagés avec le conteneur Docker.

   Si vous souhaitez utiliser le réseau HOST et modifier le port d'écoute, vous pouvez ajouter des variables d'environnement au conteneur :

   ```
   SERVICE_PORT=5533
   ```

   **Docker Compose :**
   ```
   wget https://raw.githubusercontent.com/bitxeno/atvloadly/refs/heads/master/docker-compose.yml
   docker compose pull
   docker compose up -d
   ```

### Application de bureau (macOS / Windows)

**macOS 15+ (recommandé, Homebrew) :**

```
brew install --cask bitxeno/tap/atvloadly
```

**Windows 10/11 (x64 / arm64) :**

Téléchargez et exécutez l'installateur (`.exe`) depuis [Releases](https://github.com/bitxeno/atvloadly/releases).



## Prise en main

### Préparation (très importante ‼️)

1. Un compte dédié (« compte sacrifié »)
> Compte Apple ID dédié à l'installation ; les comptes gratuits comme les comptes développeur conviennent (**pour des raisons de sécurité, évitez vos comptes habituels et créez plutôt un compte sacrifié pour l'installation !**).
> Un Apple ID gratuit n'autorise qu'un nombre limité de certificats de signature, partagés par tous les outils de sideloading qui utilisent le compte. Lorsqu'atvloadly ne peut pas en créer un parce que le compte est plein, il ne révoque jamais un certificat de lui-même : la page d'installation demande quel certificat, le cas échéant, peut être révoqué.
2. Un téléphone pour la vérification 2FA
> atvloadly doit être autorisé en tant qu'appareil de confiance (il sera virtualisé en MacBook). Lors de la connexion, Apple envoie un code de vérification 2FA au numéro de téléphone enregistré de votre compte, ou à un appareil déjà connecté avec le compte d'installation. Merci d'autoriser et de vérifier rapidement.

### Processus d'utilisation

1. Ouvrez le menu des réglages de l'Apple TV, sélectionnez `Télécommandes et appareils -> Apps télécommande`, et passez en mode appairage.
2. Ouvrez la page d'administration web : l'`AppleTV` appariable devrait normalement s'afficher.
3. Cliquez sur l'appareil `AppleTV` pour ouvrir la page d'appairage et terminer l'opération.
4. Une fois l'appairage réussi, revenez à la page d'accueil, où l'`AppleTV` connectée s'affiche.
5. Cliquez sur l'`AppleTV` connectée pour ouvrir la page d'installation, sélectionnez le fichier IPA à sideloader et cliquez sur `Installer`.

### Signature avec un certificat externe (P12)

Si vous possédez déjà un certificat de signature de code, vous pouvez importer son fichier `.p12` (avec son mot de passe, qui peut être vide) et un profil `.mobileprovision` correspondant (un profil **tvOS** listant l'UDID de l'Apple TV pour une Apple TV), puis choisir **Certificat externe** sur la page d'installation. Aucun Apple ID n'est demandé ni utilisé. Les applications signées de cette façon ne sont pas actualisées automatiquement : elles expirent à la plus proche des dates d'expiration du certificat et du profil, et une réinstallation avec le même certificat et le même profil ne repousse pas cette date. Après remplacement du profil (ou avec une nouvelle identité), réinstallez ou mettez à jour l'application pour appliquer la nouvelle date d'expiration. Elles peuvent être installées depuis une source (releases GitHub ou AltStore) et suivies, leurs mises à jour étant signées avec la même identité.

Les clés privées sont stockées chiffrées avec un fichier de clé de déploiement (`signing.key_file`, par défaut `/data/keys/signing-identity.key`) : sauvegardez-le avec la base de données. atvloadly n'a pas d'authentification : gardez-le sur un réseau de confiance.

[>> Guide du certificat externe](../external-certificate.md)

## FAQ

1. Combien d'applications peut-on installer avec un compte gratuit ?

> Chaque Apple ID gratuit peut enregistrer jusqu'à 10 applications et en activer jusqu'à 3 simultanément. En installer plus de 3 rendra les applications déjà installées indisponibles.

2. Impossible de trouver l'AppleTV

> 1. Désactivez le VPN, redémarrez l'AppleTV, repassez en mode appairage, vérifiez que l'outil détecte bien les appareils de type `_remotepairing-manual-pairing._tcp`, puis réappairez.
>
> 2. Essayez de redémarrer le service `avahi-daemon`.
>
> 3. Essayez d'utiliser `privileged: true` dans votre docker-compose.yml, ou `--privileged` dans votre commande docker run, au lieu de `--security-opt seccomp:unconfined`.
>
> 4. Sur l'application de bureau (macOS / Windows), aucun avahi-daemon n'intervient : vérifiez que l'Apple TV est sur le même réseau et que le pare-feu local autorise l'application à utiliser mDNS.

3. Échec de connexion au compte Apple

> Apple a peut-être déclenché son contrôle des risques. Apple applique des restrictions de connexion dans certaines régions. Vous pouvez aussi essayer de créer un nouveau compte.

4. L'IPA plante après l'installation

> Si l'IPA requiert des autorisations telles que CloudKit, seuls les comptes développeur payants peuvent les signer et les activer. Après un sideloading avec atvloadly, le `Bundle Identifier` de l'IPA est modifié, et certains IPA restreignent cela, ce qui provoque des plantages.

5. Échec d'installation après une mise à jour du système.

> Après une mise à jour du système, un nouvel appairage est nécessaire. En général, les systèmes nouvellement publiés ne sont pas pris en charge. Il est recommandé de désactiver les mises à jour automatiques du système.

6. Peut-on utiliser les mots de passe spécifiques aux applications ? Est-ce plus sûr ?

> Ce n'est actuellement pas pris en charge.

## API

- `/healthcheck` : renvoie l'état de santé du service (200 indique un fonctionnement normal, 503 indique qu'une application a expiré).

- `/mcp` : API de service MCP, transport HTTP streamable, permet de connecter un agent IA pour installer ou actualiser des applications.

## Comment compiler

[>> wiki](https://github.com/bitxeno/atvloadly/wiki/How-to-build)

## Crédits

[Impactor](https://github.com/claration/Impactor) : le cœur du sideloading

[idevice](https://github.com/jkcoxson/idevice) : libimobiledevice en Rust pur

[usbmuxd2](https://github.com/tihmstar/usbmuxd2) : implémentation d'usbmuxd pour Linux

[frida-core :](https://github.com/frida/frida-core) : référence pour la connexion d'appairage à distance

## Avertissement

* Ce logiciel est uniquement destiné à des fins d'apprentissage et de communication. L'auteur n'assume aucune responsabilité légale quant aux risques de sécurité ou aux pertes causés par l'utilisation de ce logiciel.
* Avant d'utiliser ce logiciel, vous devez comprendre et assumer les risques correspondants, y compris, mais sans s'y limiter, le gel du compte, sans lien avec ce logiciel.
