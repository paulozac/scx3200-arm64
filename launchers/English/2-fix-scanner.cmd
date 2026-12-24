@echo off
chcp 65001 >nul
cd /d "%~dp0.."
if not exist scx3200.exe (
  echo Extract the whole zip first, then open this file again.
) else (
  scx3200.exe fix-scanner
)
echo.
pause
