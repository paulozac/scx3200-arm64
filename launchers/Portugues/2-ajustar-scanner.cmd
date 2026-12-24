@echo off
chcp 65001 >nul
cd /d "%~dp0.."
if not exist scx3200.exe (
  echo Extraia o zip inteiro primeiro e abra este arquivo de novo.
) else (
  scx3200.exe ajustar-scanner
)
echo.
pause
