@echo off
rem Avvia il server e apre il browser. Gli argomenti sono passati a
rem lescienze, quindi puoi aggiungere --iso, --host, --user, ecc.
cd /d "%~dp0"
lescienze.exe --open %*
if errorlevel 1 pause
