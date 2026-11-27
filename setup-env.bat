@echo off
:: Интерактивная генерация файла .env для kv_lab_stat_analys
:: Аналог setup-env.sh для Windows (требует Docker Desktop с WSL2).
:: Запускать из корня проекта: setup-env.bat
chcp 65001 >nul 2>&1
setlocal EnableDelayedExpansion

set "ENV_FILE=.env"
set "INFO_FILE=SETUP_INFO.txt"
set "VERSION=0.1.0"
if exist VERSION (
    set /p VERSION=<VERSION
    :: убрать возможный перевод строки/CR
    for /f "tokens=* delims=" %%v in ('type VERSION') do (set "VERSION=%%v" & goto :version_ok)
)
:version_ok

echo.
echo ==================================================
echo   kv_lab_stat_analys v%VERSION% — настройка окружения
echo ==================================================

:: ---------- проверка docker compose ----------
docker compose version >nul 2>&1
if errorlevel 1 (
    docker-compose version >nul 2>&1
    if errorlevel 1 (
        echo.
        echo ОШИБКА: docker compose не найден.
        echo Установите Docker Desktop: https://docs.docker.com/desktop/install/windows-install/
        goto :done_err
    )
)

:: ---------- проверка pwsh/PowerShell для генерации секретов ----------
set "HAVE_PWSH=0"
where pwsh >nul 2>&1 && set "HAVE_PWSH=1"
if "%HAVE_PWSH%"=="0" (
    where powershell >nul 2>&1 && set "HAVE_PWSH=2"
)
if "%HAVE_PWSH%"=="0" (
    echo.
    echo ОШИБКА: PowerShell не найден — он нужен для генерации случайных секретов.
    echo Установите PowerShell: https://aka.ms/powershell
    goto :done_err
)
set "PS_CMD=powershell"
if "%HAVE_PWSH%"=="1" set "PS_CMD=pwsh"

:: ---------- резервная копия .env ----------
if exist "%ENV_FILE%" (
    echo.
    echo ВНИМАНИЕ: файл .env уже существует.
    echo   Если БД уже инициализирована, новый DB_PASSWORD не подойдёт к существующему тому,
    echo   а новый SETTINGS_ENC_KEY сделает нечитаемыми API-ключ и пароль LDAP из Настроек.
    set /p "OVERWRITE=.env уже существует. Перезаписать? [y/N]: "
    if /i not "!OVERWRITE!"=="y" (
        echo Отменено.
        goto :done_ok
    )
    :: резервная копия
    for /f "tokens=*" %%d in ('powershell -nologo -noprofile -command "Get-Date -Format yyyyMMddHHmmss"') do set "TS=%%d"
    copy /y "%ENV_FILE%" "%ENV_FILE%.bak.!TS!" >nul
    echo   Резервная копия сохранена: %ENV_FILE%.bak.!TS!
)

:: ---------- 1. Параметры PostgreSQL ----------
echo.
set "DB_NAME=kv_lab_stat"
set /p "DB_NAME=Имя БД [kv_lab_stat]: "
if "!DB_NAME!"=="" set "DB_NAME=kv_lab_stat"

set "DB_USER=kv_lab_stat"
set /p "DB_USER=Пользователь БД [kv_lab_stat]: "
if "!DB_USER!"=="" set "DB_USER=kv_lab_stat"

:: ---------- 2. Порты ----------
echo.
echo -- Порты на хосте -------------------------------------------
call :ask_port "Веб-интерфейс (nginx, через него же /api)" 23100 FRONTEND_PORT
call :ask_port "PostgreSQL (только 127.0.0.1 — для резервного копирования/отладки)" 25433 DB_EXTERNAL_PORT

:: ---------- 3. Часовой пояс ----------
echo.
set "APP_TIMEZONE=Europe/Moscow"
set /p "APP_TIMEZONE=Часовой пояс [Europe/Moscow]: "
if "!APP_TIMEZONE!"=="" set "APP_TIMEZONE=Europe/Moscow"

:: ---------- 4. Пароль admin ----------
echo.
echo Пароль локального пользователя admin (Enter — сгенерировать автоматически):
:: Скрытый ввод через PowerShell
for /f "tokens=*" %%p in ('%PS_CMD% -nologo -noprofile -command ^
    "$p = Read-Host -AsSecureString; ^
     $b = [System.Runtime.InteropServices.Marshal]::SecureStringToBSTR($p); ^
     [System.Runtime.InteropServices.Marshal]::PtrToStringAuto($b)"') do set "ADMIN_PASSWORD=%%p"

set "GENERATED_ADMIN=нет"
if "!ADMIN_PASSWORD!"=="" (
    for /f "tokens=*" %%s in ('%PS_CMD% -nologo -noprofile -command ^
        "[System.Web.Security.Membership]::GeneratePassword(16,4)"') do set "ADMIN_PASSWORD=%%s"
    if "!ADMIN_PASSWORD!"=="" (
        for /f "tokens=*" %%s in ('%PS_CMD% -nologo -noprofile -command ^
            "-join ((48..57)+(65..90)+(97..122) | Get-Random -Count 16 | %%{[char]$_})"') do set "ADMIN_PASSWORD=%%s"
    )
    set "GENERATED_ADMIN=да"
)

:: ---------- Генерация секретов ----------
echo.
echo Генерация криптографических секретов...

for /f "tokens=*" %%s in ('%PS_CMD% -nologo -noprofile -command ^
    "[System.BitConverter]::ToString([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).Replace('-','').ToLower()"') do set "JWT_SECRET=%%s"

for /f "tokens=*" %%s in ('%PS_CMD% -nologo -noprofile -command ^
    "[System.BitConverter]::ToString([System.Security.Cryptography.RandomNumberGenerator]::GetBytes(32)).Replace('-','').ToLower()"') do set "SETTINGS_ENC_KEY=%%s"

for /f "tokens=*" %%s in ('%PS_CMD% -nologo -noprofile -command ^
    "-join ((48..57)+(65..90)+(97..122) | Get-Random -Count 24 | %%{[char]$_})"') do set "DB_PASSWORD=%%s"

for /f "tokens=*" %%d in ('%PS_CMD% -nologo -noprofile -command "Get-Date -Format 'yyyy-MM-dd HH:mm:ss'"') do set "GEN_DATE=%%d"

:: ---------- Запись .env ----------
(
echo # Сгенерировано setup-env.bat %GEN_DATE%
echo COMPOSE_PROJECT_NAME=kv_lab_stat_analys
echo APP_VERSION=%VERSION%
echo APP_TIMEZONE=!APP_TIMEZONE!
echo.
echo FRONTEND_PORT=!FRONTEND_PORT!
echo DB_EXTERNAL_PORT=!DB_EXTERNAL_PORT!
echo.
echo DB_NAME=!DB_NAME!
echo DB_USER=!DB_USER!
echo DB_PASSWORD=!DB_PASSWORD!
echo.
echo JWT_SECRET=!JWT_SECRET!
echo JWT_TTL_HOURS=12
echo SETTINGS_ENC_KEY=!SETTINGS_ENC_KEY!
echo.
echo ADMIN_INITIAL_PASSWORD=!ADMIN_PASSWORD!
echo.
echo SCHEDULER_ENABLED=true
) > "%ENV_FILE%"

:: ---------- Запись SETUP_INFO.txt ----------
(
echo kv_lab_stat_analys v%VERSION% — данные установки (%GEN_DATE%^)
echo ХРАНИТЕ ЭТОТ ФАЙЛ В БЕЗОПАСНОМ МЕСТЕ И УДАЛИТЕ С СЕРВЕРА ПОСЛЕ СОХРАНЕНИЯ.
echo.
echo Веб-интерфейс:      http://localhost:!FRONTEND_PORT!
echo Логин:              admin
echo Пароль:             !ADMIN_PASSWORD! ^(сгенерирован: !GENERATED_ADMIN!^)
echo.
echo PostgreSQL:         127.0.0.1:!DB_EXTERNAL_PORT!
echo   БД:               !DB_NAME!
echo   Пользователь:     !DB_USER!
echo   Пароль:           !DB_PASSWORD!
echo.
echo API-ключ ЛИС и параметры LDAP задаются после входа:
echo   Администрирование -^> Настройки
echo   ^(у каждого раздела есть кнопка «Проверить соединение»^)
) > "%INFO_FILE%"

echo.
echo ==================================================
echo   .env создан. Учётные данные записаны в %INFO_FILE%
echo   ^(храните его в безопасном месте^).
echo.
echo   Запуск:   docker compose up -d --build
echo   Адрес:    http://localhost:!FRONTEND_PORT!   ^(логин admin^)
echo ==================================================
goto :done_ok


:: ============================================================
:ask_port  prompt  default  varname
:: ============================================================
set "_prompt=%~1"
set "_def=%~2"
set "_var=%~3"
:ask_port_loop
echo.
echo   %_prompt%
set "_val=%_def%"
set /p "_val=  Порт [%_def%]: "
if "!_val!"=="" set "_val=%_def%"
echo !_val!| findstr /r "^[0-9][0-9]*$" >nul 2>&1
if errorlevel 1 (
    echo   Некорректный номер порта, попробуйте снова.
    goto :ask_port_loop
)
if !_val! LSS 1 ( echo   Порт слишком мал. & goto :ask_port_loop )
if !_val! GTR 65535 ( echo   Порт слишком велик. & goto :ask_port_loop )
:: Проверка занятости через netstat
netstat -an 2>nul | findstr /r ":!_val! " | findstr "LISTENING" >nul 2>&1
if not errorlevel 1 (
    echo   ВНИМАНИЕ: порт !_val! уже занят!
    set "_ok=N"
    set /p "_ok=  Всё равно использовать порт !_val!? [y/N]: "
    if /i not "!_ok!"=="y" goto :ask_port_loop
) else (
    echo   Порт !_val! свободен.
)
set "!_var!=!_val!"
goto :eof

:done_ok
endlocal
exit /b 0

:done_err
endlocal
exit /b 1
