# Android

Progetto Capacitor dell'app offline. Guida completa in
[`../docs/android.md`](../docs/android.md).

```bash
npm install
npm run assets
npx cap sync android
cd android && ./gradlew assembleDebug
```

Il livello dati locale è in `app/native-api.js`; il primo avvio e il
download del core in `app/native-boot.js`; il plugin nativo (SQLite
bundled + download) in
`android/app/src/main/java/it/lescienze/archive/ArchiveCorePlugin.java`.
