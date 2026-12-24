
<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="./docs/preview/logo_dark.svg">
    <img width="500" src="./docs/preview/logo.svg" alt="atvloadly">
  </picture>
</p>

<div align="center">

[![platform](https://img.shields.io/badge/platform-linux%20%7C%20openwrt%20%7C%20macos%20%7C%20windows%20%7C%20home%20assistant-989898)](https://github.com/bitxeno/atvloadly/releases)
[![release](https://img.shields.io/docker/v/bitxeno/atvloadly?label=docker%20latest&sort=semver)](https://hub.docker.com/r/bitxeno/atvloadly)
[![Docker Image Size](https://img.shields.io/docker/image-size/bitxeno/atvloadly)](https://hub.docker.com/r/bitxeno/atvloadly)
[![Docker Pulls](https://img.shields.io/docker/pulls/bitxeno/atvloadly)](https://hub.docker.com/r/bitxeno/atvloadly)
[![license](https://img.shields.io/github/license/bitxeno/atvloadly)](https://github.com/bitxeno/atvloadly/blob/master/LICENSE)
[![Home Assistant](https://img.shields.io/badge/Home%20Assistant-community%20maintained-18BCF2?logo=homeassistant&logoColor=white)](https://github.com/MrAlexJRoberts/ha-atvloadly)

</div>

<div align="center">

English | [Deutsch](docs/readme/README_de.md) | [Français](docs/readme/README_fr.md) | [Italiano](docs/readme/README_it.md) | [Svenska](docs/readme/README_sv.md) | [中文](docs/readme/README_cn.md) | [Српски (ћирилица)](docs/readme/README_sr.md) | [Srpski (latinica)](docs/readme/README_sr_Latn.md) | [Русский](docs/readme/README_ru.md) | [Tiếng Việt](docs/readme/README_vi.md)

</div>

atvloadly is a web service that supports sideloading app on Apple TV. It uses [Impactor](https://github.com/claration/Impactor) as the underlying technology for sideloading and automatically refreshes the app to ensure its long-term availability. It runs as a Docker service on Linux/OpenWrt or as a native desktop app on macOS and Windows.

A community-maintained [Home Assistant OS app](https://github.com/MrAlexJRoberts/ha-atvloadly) is also available.

## Features

* Docker running (Linux/OpenWrt) or a native desktop app (macOS / Windows)
* Supports AppleTV pairing
* Supports automatic app refresh
* Supports tracking GitHub releases / AltStore sources, with manual or automatic app updates
* Supports use of multiple Apple ID accounts
* Supports signing with your own certificate (P12 + provisioning profile), without an Apple ID
* I18n support
* Supports installing an app under a custom bundle identifier (Apple ID or P12), next to the original app

## Screenshots

<p align="center">
  <img width="600" src="./docs/preview/home_en.png">
</p>
<p align="center">
  <img width="600" src="./docs/preview/install_en.png">
</p>

## Installation

**Home Assistant OS (Community-maintained)**

atvloadly is also available as a community-maintained Home Assistant app, allowing users to install, manage and update atvloadly directly through Home Assistant OS.

The app uses the upstream atvloadly images and provides:

* Home Assistant Ingress integration
* Installation and updates through the Home Assistant app store
* Persistent storage and Home Assistant backup support
* Dedicated mDNS/Avahi discovery handling
* Prebuilt amd64 and aarch64 container images
* Automated upstream release monitoring and container builds

- [GitHub repository (ha-atvloadly)](https://github.com/MrAlexJRoberts/ha-atvloadly)
- [Installation and setup guide](https://mralexjroberts.github.io/ha-atvloadly/)

The Home Assistant app is independently maintained by [MrAlexJRoberts](https://github.com/MrAlexJRoberts). Home Assistant-specific support and packaging issues should be directed to the [community repository](https://github.com/MrAlexJRoberts/ha-atvloadly/issues).

### Docker (Linux/OpenWrt)

1. The Linux/OpenWrt host needs to install `avahi-daemon`.
   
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

2. Please refer to the following command for installation, remember to modify the mount directory.
   
   **Docker:**
   ```
   docker run --security-opt seccomp:unconfined -d --name=atvloadly --restart=always -p 5533:80 -v /path/to/mount/dir:/data -v /var/run/dbus:/var/run/dbus -v /var/run/avahi-daemon:/var/run/avahi-daemon bitxeno/atvloadly:latest
   ```

   The `/var/run/dbus` and `/var/run/avahi-daemon` of the host machine need to be shared with the docker container for use.

   If you want to use the HOST network and want to modify the listening port, you can add environment variables to container:

   ```
   SERVICE_PORT=5533
   ```

   **Docker Compose:**
   ```
   wget https://raw.githubusercontent.com/bitxeno/atvloadly/refs/heads/master/docker-compose.yml
   docker compose pull
   docker compose up -d
   ```

### Desktop app (macOS / Windows)

**macOS 15+ (recommended, Homebrew):**

```
brew install --cask bitxeno/tap/atvloadly
```

**Windows 10/11 (x64 / arm64):**

Download and run the installer (`.exe`) from [Releases](https://github.com/bitxeno/atvloadly/releases).

## Getting Started

### Preparation (very important‼️)

1. A burned account
> Dedicated Apple ID installation account, both free or developer accounts are acceptable (**For security reasons, avoid using commonly used accounts. Instead, create a burned account for installation!**)
> A free Apple ID allows only a few signing certificates, shared by every sideloading tool that uses the account. When atvloadly cannot create one because the account is full, it never revokes a certificate on its own: the install page asks which certificate, if any, may be revoked.
2. A phone to 2FA Verification
> atvloadly needs to be authorized as a trusted device (it will be virtualized as a MacBook). When logging in, Apple will send a 2FA verification code to the registered phone number of your account or to a device that has already logged in with the installation account. Please authorize and verify promptly.

### Operation process

1. Open the Apple TV settings menu, select `Remote and Devices -> Remote App and Devices`, enter pairing mode.
2. Open the web management page, normally it will display the pairable `AppleTV`.
3. Click on the `AppleTV` device to enter the pairing page and complete the pairing operation.
4. After successful pairing, return to the home page, where the connected `AppleTV` will be displayed.
5. Click on the connected `AppleTV` to enter the sideload installation page, select the IPA file that needs to be sideloaded, and click `Install`.

### External certificate (P12) signing

If you already own a code signing certificate, you can import its `.p12` (with its password, which may be empty) and a matching `.mobileprovision` profile (a **tvOS** profile listing the Apple TV UDID for an Apple TV), then choose **External certificate** on the install page. No Apple ID is asked for or used. Apps signed this way are not refreshed automatically: they expire at the earlier of the certificate and profile expiries, and reinstalling with the same certificate and profile does not extend that date. After replacing the profile (or with a new identity), reinstall or update the app to apply the new expiry. They can be installed from and track a source (GitHub releases or AltStore), their updates being signed with the same identity.

The private keys are stored encrypted with a deployment key file (`signing.key_file`, default `/data/keys/signing-identity.key`): back it up together with the database. atvloadly has no authentication, so keep it on a trusted network.

[>> External certificate guide](./docs/external-certificate.md)

## FAQ

1. How many apps can be installed with a free account?

> Each free Apple ID can register up to 10 apps and activate up to 3 apps simultaneously. Installing more than 3 will cause previously installed apps to become unavailable.

2. Unable to find AppleTV

> 1. Please turn off the VPN, restart the AppleTV, re-enter pairing mode, make sure **[Tool]** can detect devices of the `_remotepairing-manual-pairing._tcp` type, and pair again.
>
> 2. Try restarting the `avahi-daemon` service.
>
> 3. Try using `privileged: true` in your docker-compose.yml or `--privileged` in your docker run command instead of `--security-opt seccomp:unconfined`.
>
> 4. On the desktop app (macOS / Windows) no avahi-daemon is involved: check that the Apple TV is on the same network and that the local firewall allows the app to use mDNS.

3. Failed to log in to Apple account

> This may have triggered Apple's risk control. Apple has login restrictions for certain regions. Alternatively, try creating a new account.

4. IPA crashes after installation

> If the IPA requires permissions such as CloudKit, only paid developer accounts can sign and enable them. After sideloading with atvloadly, the IPA's `Bundle Identifier` will be modified, and some IPAs may restrict this, causing crashes.

5. Installation failure after system upgrade.

> After upgrading the system, re-pairing is required. Generally, newly released systems are not supported. It is recommended to disable automatic system updates.

6. Can App-specific passwords be used for passwords? Is it more secure this way?

> Currently does not support it.

## API

- `/healthcheck`: Return service health status (200 indicates normal, 503 indicates that an app has expired).

- `/mcp`: MCP service api, streamable http transport, can connect to AI Agent to install or refresh apps. Set `mcp.enabled: false` (or `MCP_ENABLED=false`) to turn it off, or `mcp.token` (`MCP_TOKEN`) to require `Authorization: Bearer <token>`.

atvloadly has no login, so only expose it on a trusted network. Set `server.check_origin: true` (or `CHECK_ORIGIN=true`) to reject requests that other websites make through your browser. Origins in `server.trusted_origins` are still allowed.

## How to build

[>> wiki](https://github.com/bitxeno/atvloadly/wiki/How-to-build)

## Credits

[Impactor](https://github.com/claration/Impactor): the sideload core

[idevice](https://github.com/jkcoxson/idevice): libimobiledevice in pure Rust

[usbmuxd2](https://github.com/tihmstar/usbmuxd2): usbmuxd implementation for linux

[frida-core:](https://github.com/frida/frida-core): remote pairing connection reference

[ha-atvloadly](https://github.com/MrAlexJRoberts/ha-atvloadly): Home Assistant OS integration and packaging, maintained by [MrAlexJRoberts](https://github.com/MrAlexJRoberts)

## Disclaimer

* This software is only for learning and communication purposes. The author does not assume any legal responsibility for the security risks or losses caused by the use of this software.
* Before using this software, you should understand and bear corresponding risks, including but not limited to account freezing, which are unrelated to this software.
