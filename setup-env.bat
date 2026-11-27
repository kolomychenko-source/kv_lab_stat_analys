@echo off
rem Генерация .env для kv_lab_stat_analys на Windows.
rem Вся логика в setup-env.ps1 (рядом), этот файл только запускает его.
chcp 65001 >nul 2>&1
setlocal

docker compose version >nul 2>&1
if errorlevel 1 (
    echo.
    echo ОШИБКА: docker compose не найден.
    echo Установите Docker Desktop: https://docs.docker.com/desktop/install/windows-install/
    exit /b 1
)

set "PS_EXE=powershell"
where pwsh >nul 2>&1 && set "PS_EXE=pwsh"

if not exist "%~dp0setup-env.ps1" (
    echo ОШИБКА: не найден файл setup-env.ps1 рядом с setup-env.bat
    exit /b 1
)

"%PS_EXE%" -NoLogo -NoProfile -ExecutionPolicy Bypass -File "%~dp0setup-env.ps1"
set "RC=%ERRORLEVEL%"
endlocal & exit /b %RC%
