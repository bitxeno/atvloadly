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

[English](../../README.md) | [Deutsch](README_de.md) | [Français](README_fr.md) | Italiano | [Svenska](README_sv.md) | [中文](README_cn.md) | [Српски (ћирилица)](README_sr.md) | [Srpski (latinica)](README_sr_Latn.md) | [Русский](README_ru.md) | [Tiếng Việt](README_vi.md)

</div>

atvloadly è un servizio web che permette il sideload di app su Apple TV. Usa [Impactor](https://github.com/claration/Impactor) come tecnologia di base per il sideload e rinnova automaticamente le app per garantirne la disponibilità nel tempo. Funziona come servizio Docker su Linux/OpenWrt oppure come app desktop nativa su macOS e Windows.

## Funzionalità

* Esecuzione in Docker (Linux/OpenWrt) o come app desktop nativa (macOS / Windows)
* Supporto all'abbinamento di Apple TV
* Supporto al rinnovo automatico delle app
* Supporto al monitoraggio delle release GitHub e delle sorgenti AltStore, con aggiornamento delle app manuale o automatico
* Supporto a più account ID Apple
* Supporto alla firma con un proprio certificato (P12 + profilo di provisioning), senza ID Apple
* Supporto all'internazionalizzazione (i18n)
* Supporto all'installazione di un'app con un bundle identifier personalizzato (ID Apple o P12), accanto all'app originale

## Screenshot

<p align="center">
  <img width="600" src="../preview/home_en.png">
</p>
<p align="center">
  <img width="600" src="../preview/install_en.png">
</p>

## Installazione

### Docker (Linux/OpenWrt)

1. Sull'host Linux/OpenWrt deve essere installato `avahi-daemon`.
   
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

2. Per l'installazione fai riferimento al comando seguente, ricordandoti di modificare la directory montata.
   
   **Docker:**
   ```
   docker run --security-opt seccomp:unconfined -d --name=atvloadly --restart=always -p 5533:80 -v /path/to/mount/dir:/data -v /var/run/dbus:/var/run/dbus -v /var/run/avahi-daemon:/var/run/avahi-daemon bitxeno/atvloadly:latest
   ```

   Le directory `/var/run/dbus` e `/var/run/avahi-daemon` della macchina host devono essere condivise con il container Docker.

   Se vuoi usare la rete HOST e modificare la porta di ascolto, puoi aggiungere una variabile d'ambiente al container:

   ```
   SERVICE_PORT=5533
   ```

   **Docker Compose:**
   ```
   wget https://raw.githubusercontent.com/bitxeno/atvloadly/refs/heads/master/docker-compose.yml
   docker compose pull
   docker compose up -d
   ```

### App desktop (macOS / Windows)

**macOS 15+ (consigliato, Homebrew):**

```
brew install --cask bitxeno/tap/atvloadly
```

**Windows 10/11 (x64 / arm64):**

Scarica ed esegui il programma di installazione (`.exe`) dalle [Release](https://github.com/bitxeno/atvloadly/releases).



## Per iniziare

### Preparazione (molto importante‼️)

1. Un account usa e getta
> Un ID Apple dedicato all'installazione: vanno bene sia gli account gratuiti sia quelli sviluppatore (**Per motivi di sicurezza, evita di usare gli account che usi abitualmente. Crea invece un account usa e getta per l'installazione!**)
> Un ID Apple gratuito consente solo pochi certificati di firma, condivisi da tutti gli strumenti di sideload che usano l'account. Quando atvloadly non riesce a crearne uno perché l'account è pieno, non revoca mai un certificato di sua iniziativa: la pagina di installazione chiede quale certificato, se ce n'è uno, può essere revocato.
2. Un telefono per la verifica 2FA
> atvloadly deve essere autorizzato come dispositivo attendibile (verrà virtualizzato come un MacBook). Durante l'accesso, Apple invierà un codice di verifica 2FA al numero di telefono registrato sull'account o a un dispositivo che ha già effettuato l'accesso con l'account di installazione. Autorizza e verifica tempestivamente.

### Procedura

1. Apri il menu Impostazioni dell'Apple TV, seleziona `Telecomandi e dispositivi -> App Remote e dispositivi` ed entra in modalità di abbinamento.
2. Apri la pagina web di gestione: normalmente mostrerà l'`AppleTV` abbinabile.
3. Fai clic sul dispositivo `AppleTV` per aprire la pagina di abbinamento e completa l'abbinamento.
4. Dopo l'abbinamento, torna alla home page, dove verrà mostrata l'`AppleTV` collegata.
5. Fai clic sull'`AppleTV` collegata per aprire la pagina di installazione, seleziona il file IPA da installare e fai clic su `Installa`.

### Firma con certificato esterno (P12)

Se possiedi già un certificato di firma del codice, puoi importare il suo `.p12` (con la relativa password, che può essere vuota) e un profilo `.mobileprovision` corrispondente (per un'Apple TV, un profilo **tvOS** che elenca l'UDID dell'Apple TV), quindi scegliere **Certificato esterno** nella pagina di installazione. Non viene richiesto né usato alcun ID Apple. Le app firmate in questo modo non vengono rinnovate automaticamente: scadono alla prima scadenza tra quella del certificato e quella del profilo, e reinstallarle con lo stesso certificato e profilo non estende questa data. Dopo aver sostituito il profilo (o con una nuova identità), reinstalla o aggiorna l'app per applicare la nuova scadenza. Possono essere installate da una sorgente (release GitHub o AltStore) e monitorarla: i loro aggiornamenti vengono firmati con la stessa identità.

Le chiavi private vengono memorizzate cifrate con un file di chiave di deployment (`signing.key_file`, predefinito `/data/keys/signing-identity.key`): fanne un backup insieme al database. atvloadly non ha autenticazione, quindi usalo solo su una rete fidata.

[>> Guida al certificato esterno (in inglese)](../external-certificate.md)

## FAQ

1. Quante app si possono installare con un account gratuito?

> Ogni ID Apple gratuito può registrare fino a 10 app e attivarne fino a 3 contemporaneamente. Installarne più di 3 renderà indisponibili le app installate in precedenza.

2. Impossibile trovare l'Apple TV

> 1. Disattiva la VPN, riavvia l'Apple TV, entra di nuovo in modalità di abbinamento, assicurati che **[Strumenti]** rilevi i dispositivi di tipo `_remotepairing-manual-pairing._tcp` e ripeti l'abbinamento.
>
> 2. Prova a riavviare il servizio `avahi-daemon`.
>
> 3. Prova a usare `privileged: true` nel tuo docker-compose.yml o `--privileged` nel comando docker run al posto di `--security-opt seccomp:unconfined`.
>
> 4. Nell'app desktop (macOS / Windows) avahi-daemon non è coinvolto: verifica che l'Apple TV sia sulla stessa rete e che il firewall locale consenta all'app di usare mDNS.

3. Accesso all'account Apple non riuscito

> Potrebbero essere stati attivati i controlli antifrode di Apple. Apple applica restrizioni all'accesso in alcune regioni. In alternativa, prova a creare un nuovo account.

4. L'IPA si chiude in modo anomalo dopo l'installazione

> Se l'IPA richiede autorizzazioni come CloudKit, solo gli account sviluppatore a pagamento possono firmarle e abilitarle. Dopo il sideload con atvloadly, il `Bundle Identifier` dell'IPA viene modificato e alcuni IPA potrebbero non consentirlo, causando chiusure anomale.

5. Installazione non riuscita dopo un aggiornamento del sistema.

> Dopo l'aggiornamento del sistema è necessario ripetere l'abbinamento. In genere i sistemi appena rilasciati non sono supportati. Si consiglia di disattivare gli aggiornamenti automatici del sistema.

6. Si possono usare le password specifiche per app? È più sicuro?

> Al momento non è supportato.

## API

- `/healthcheck`: restituisce lo stato di salute del servizio (200 indica che è tutto normale, 503 indica che un'app è scaduta).

- `/mcp`: API del servizio MCP, trasporto streamable HTTP; può essere collegata a un agente AI per installare o rinnovare le app.


## Come compilare

[>> wiki](https://github.com/bitxeno/atvloadly/wiki/How-to-build)

## Riconoscimenti

[Impactor](https://github.com/claration/Impactor): il nucleo del sideload

[idevice](https://github.com/jkcoxson/idevice): libimobiledevice in Rust puro

[usbmuxd2](https://github.com/tihmstar/usbmuxd2): implementazione di usbmuxd per Linux

[frida-core:](https://github.com/frida/frida-core): riferimento per la connessione di abbinamento remoto

## Esclusione di responsabilità

* Questo software è destinato esclusivamente a scopi di studio e di scambio. L'autore non si assume alcuna responsabilità legale per i rischi di sicurezza o le perdite causati dall'uso di questo software.
* Prima di usare questo software devi comprendere e assumerti i relativi rischi, inclusi ma non limitati al blocco dell'account, che non dipendono da questo software.
