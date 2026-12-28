@echo off
rem Riegel installieren, aktualisieren oder mit -Entfernen wieder entfernen.
rem Fragt nach Administratorrechten und zeigt die Meldungen in einem eigenen Fenster.
powershell.exe -NoProfile -ExecutionPolicy Bypass -File "%~dp0riegel-installieren.ps1" -Fenster %*
if errorlevel 1 pause
