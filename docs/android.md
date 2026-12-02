# App Android

App Capacitor che riusa l'interfaccia web e legge l'archivio da un
database SQLite locale, con ricerca FTS5 completamente offline.

## Requisiti

- Node.js 20+ e npm
- JDK 21 (`JAVA_HOME` puntato alla JDK 21)
- Android SDK 35, build-tools 35.0.0, platform-tools

## Build

```bash
cd go/android
npm install
npm run assets          # assembla www/ da ../web + app/
npx cap sync android
cd android
./gradlew assembleDebug
```

APK: `android/android/app/build/outputs/apk/debug/app-debug.apk`
(circa 18 MB, con copertine e PDF.js incorporati).

Per una build release serve una keystore privata. Lo script fa tutto:

```bash
cd go
./scripts/release-android.sh            # build + verifica + dist/
PUBLISH=1 ./scripts/release-android.sh  # carica sulla release GitHub
```

Cosa fa:

- usa una JDK 17–23 (cerca la 21 se `JAVA_HOME` non è adatta);
- crea `~/lescienze.jks` la prima volta, con password chiesta a terminale;
- legge `versionName` da `go/VERSION` e calcola il `versionCode`;
- firma, verifica con `apksigner` e copia l'APK in
  `dist/lescienze-<versione>-android.apk`;
- rigenera `SHA256SUMS` con archivi desktop e APK;
- con `PUBLISH=1` carica APK e checksum sulla release `v<versione>`.

Variabili utili:

```
LESCIENZE_KEYSTORE          percorso della keystore
LESCIENZE_STORE_PASSWORD    password della keystore
LESCIENZE_KEY_PASSWORD      password della chiave (default: quella della keystore)
LESCIENZE_KEY_ALIAS         default: lescienze
LESCIENZE_JAVA_HOME         JDK 17–23 da usare
COVERS_DIR                  cartella delle copertine (default: clone/web/covers)
```

La keystore è l'unica cosa che rende aggiornabile l'app: senza la stessa
chiave Android rifiuta l'installazione sopra la versione precedente.
Conservala con i backup, fuori dal repository.

Verifica manuale:

```bash
$ANDROID_HOME/build-tools/35.0.0/apksigner verify --print-certs \
  dist/lescienze-0.1.1-android.apk
$ANDROID_HOME/build-tools/35.0.0/aapt dump badging \
  dist/lescienze-0.1.1-android.apk | head -1
```

In CI il workflow costruisce solo i binari Go: le copertine non sono nel
repository e l'APK va caricato con lo script locale (`PUBLISH=1`).

## Primo avvio

L'app chiede l'indirizzo del server (es. `http://192.168.1.10:8765`,
oppure `http://10.0.2.2:8765` dall'emulatore) e scarica una volta sola il
database:

- 256.655.360 byte, verifica SHA-256 dal manifest `/app/core.json`;
- ripresa dopo un'interruzione (Range + file `.part`);
- controllo dello spazio libero prima di iniziare;
- sostituzione atomica: il database vecchio resta finché il nuovo non è
  completo e verificato.

Con Basic Auth attiva, utente e password si inseriscono nella schermata
di primo avvio e vengono usati solo per il download.

## Cosa funziona offline

Ricerca full-text con filtri e ordinamenti, lettura degli articoli,
numeri completi, autori, categorie, rubriche e copertine (incluse
nell'APK). Il tasto indietro di Android naviga nella cronologia; le
preferenze di lettura (dimensione, tema, larghezza, carattere) restano
salvate.

## PDF remoti

Quando nel primo avvio è stato indicato il server, la scheda «PDF
originale» compare anche nell'app. Il plugin scarica il PDF dal server
con Basic Auth, lo passa a PDF.js come byte e cancella subito la copia
temporanea: nessun PDF resta sul dispositivo.

- niente richieste cross-origin: il file passa dal plugin nativo;
- nessuna credenziale negli URL;
- se il server non risponde, la scheda mostra un messaggio chiaro e il
  testo OCR resta disponibile.

La scelta evita mixed content e CORS (l'origine Capacitor è
`https://localhost`) e non richiede URL firmati: il PDF viene letto una
volta, con l'autenticazione già configurata.

## Perché SQLite "bundled"

L'SQLite di sistema su Android **non include FTS5**: una query su una
tabella FTS5 fallisce con `no such module: fts5`. L'app usa
`androidx.sqlite:sqlite-bundled` (SQLite 3.46 con FTS5), aperto in sola
lettura. Questo aggiunge circa 5 MB all'APK ma rende il database
identico a quello del server.

## Struttura

```
android/
  app/native-api.js    API locale: stesse query e stesso JSON del server Go
  app/native-boot.js   primo avvio, download, collegamento dell'API
  app/native.css       stili della schermata di setup e safe area
  scripts/assemble-web.sh
  android/…            progetto Capacitor (Java)
```

`app/native-api.js` è verificato contro il server Go con
`node android/test/parity.mjs`: 36 richieste su 36 identiche.
