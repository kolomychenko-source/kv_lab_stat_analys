# Интерактивная генерация файла .env для kv_lab_stat_analys (Windows).
# Аналог setup-env.sh. Запуск: setup-env.bat (или напрямую:
#   powershell -NoProfile -ExecutionPolicy Bypass -File setup-env.ps1)
# Совместим с Windows PowerShell 5.1 и PowerShell 7+.

$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath $PSScriptRoot
try { [Console]::OutputEncoding = [System.Text.Encoding]::UTF8 } catch { }

$EnvFile  = '.env'
$InfoFile = 'SETUP_INFO.txt'
$Version  = '0.2.0'
if (Test-Path 'VERSION') {
    $v = (Get-Content 'VERSION' -TotalCount 1)
    if ($v) { $Version = $v.Trim() }
}

function New-RandomString([int]$Length) {
    $chars = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789'.ToCharArray()
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    $bytes = New-Object byte[] ($Length * 2)
    $rng.GetBytes($bytes)
    $sb = New-Object System.Text.StringBuilder
    foreach ($b in $bytes) {
        if ($sb.Length -ge $Length) { break }
        if ($b -lt 248) { [void]$sb.Append($chars[$b % 62]) }   # без смещения распределения
    }
    while ($sb.Length -lt $Length) { [void]$sb.Append($chars[(Get-Random -Maximum 62)]) }
    $sb.ToString()
}

function New-HexSecret([int]$Bytes) {
    $rng = [System.Security.Cryptography.RandomNumberGenerator]::Create()
    $buf = New-Object byte[] $Bytes
    $rng.GetBytes($buf)
    ($buf | ForEach-Object { $_.ToString('x2') }) -join ''
}

function Test-PortFree([int]$Port) {
    try {
        $listeners = [System.Net.NetworkInformation.IPGlobalProperties]::GetIPGlobalProperties().GetActiveTcpListeners()
        return -not ($listeners | Where-Object { $_.Port -eq $Port })
    } catch { return $true }
}

function Read-WithDefault([string]$Prompt, [string]$Default) {
    $val = Read-Host "$Prompt [$Default]"
    if ([string]::IsNullOrWhiteSpace($val)) { return $Default }
    $val.Trim()
}

function Read-Port([string]$Description, [int]$Default) {
    while ($true) {
        Write-Host ''
        Write-Host "  $Description"
        $raw = Read-Host "  Порт [$Default]"
        if ([string]::IsNullOrWhiteSpace($raw)) { $raw = "$Default" }
        $port = 0
        if (-not [int]::TryParse($raw.Trim(), [ref]$port) -or $port -lt 1 -or $port -gt 65535) {
            Write-Host '  ⚠ Некорректный номер порта, попробуйте снова.' -ForegroundColor Yellow
            continue
        }
        if (Test-PortFree $port) {
            Write-Host "  ✓ Порт $port свободен." -ForegroundColor Green
            return $port
        }
        Write-Host "  ⚠ ВНИМАНИЕ: порт $port уже занят на этом компьютере!" -ForegroundColor Yellow
        $ok = Read-Host "  Всё равно использовать порт $port? [y/N]"
        if ($ok -match '^[YyДд]$') { return $port }
    }
}

Write-Host ''
Write-Host '=================================================='
Write-Host "  kv_lab_stat_analys v$Version — настройка окружения"
Write-Host '=================================================='

if (Test-Path $EnvFile) {
    Write-Host ''
    Write-Host 'ВНИМАНИЕ: файл .env уже существует.' -ForegroundColor Yellow
    Write-Host '  Если БД уже инициализирована, новый DB_PASSWORD не подойдёт к существующему тому,'
    Write-Host '  а новый SETTINGS_ENC_KEY сделает нечитаемыми сохранённые в Настройках API-ключ и пароль LDAP.'
    $ans = Read-Host '.env уже существует. Перезаписать? [y/N]'
    if ($ans -notmatch '^[YyДд]$') { Write-Host 'Отменено.'; exit 0 }
    $bak = "$EnvFile.bak.$(Get-Date -Format 'yyyyMMddHHmmss')"
    Copy-Item $EnvFile $bak
    Write-Host "  Резервная копия старого .env сохранена: $bak"
}

# 1. PostgreSQL
Write-Host ''
$DbName = Read-WithDefault 'Имя БД' 'kv_lab_stat'
$DbUser = Read-WithDefault 'Пользователь БД' 'kv_lab_stat'
$DbPassword = New-RandomString 24

# 2. Порты
Write-Host ''
Write-Host '── Порты на хосте ─────────────────────────────────'
$FrontendPort = Read-Port 'Веб-интерфейс (nginx, через него же /api)' 23100
$DbExternalPort = Read-Port 'PostgreSQL (публикуется только на 127.0.0.1 — для резервного копирования/отладки)' 25433

# 3. Часовой пояс
Write-Host ''
$Timezone = Read-WithDefault 'Часовой пояс' 'Europe/Moscow'

# 4. Пароль администратора (скрытый ввод)
Write-Host ''
$adminPrompt = 'Пароль локального пользователя admin (Enter — сгенерировать)'
if ([Console]::IsInputRedirected) {
    # ввод из файла/конвейера: скрытый ввод невозможен
    $AdminPassword = Read-Host $adminPrompt
} else {
    $secure = Read-Host $adminPrompt -AsSecureString
    $bstr = [System.Runtime.InteropServices.Marshal]::SecureStringToBSTR($secure)
    try { $AdminPassword = [System.Runtime.InteropServices.Marshal]::PtrToStringBSTR($bstr) }
    finally { [System.Runtime.InteropServices.Marshal]::ZeroFreeBSTR($bstr) }
}
$GeneratedAdmin = 'нет'
if ([string]::IsNullOrEmpty($AdminPassword)) {
    $AdminPassword = New-RandomString 16
    $GeneratedAdmin = 'да'
}

$JwtSecret      = New-HexSecret 32
$SettingsEncKey = New-HexSecret 32
$Now            = Get-Date -Format 'yyyy-MM-dd HH:mm:ss'

$envLines = @(
    "# Сгенерировано setup-env.ps1 $Now",
    'COMPOSE_PROJECT_NAME=kv_lab_stat_analys',
    "APP_VERSION=$Version",
    "APP_TIMEZONE=$Timezone",
    '',
    "FRONTEND_PORT=$FrontendPort",
    "DB_EXTERNAL_PORT=$DbExternalPort",
    '',
    "DB_NAME=$DbName",
    "DB_USER=$DbUser",
    "DB_PASSWORD=$DbPassword",
    '',
    "JWT_SECRET=$JwtSecret",
    'JWT_TTL_HOURS=12',
    "SETTINGS_ENC_KEY=$SettingsEncKey",
    '',
    "ADMIN_INITIAL_PASSWORD=$AdminPassword",
    '',
    'SCHEDULER_ENABLED=true'
)

$infoLines = @(
    "kv_lab_stat_analys v$Version — данные установки ($Now)",
    'ХРАНИТЕ ЭТОТ ФАЙЛ В БЕЗОПАСНОМ МЕСТЕ И УДАЛИТЕ ПОСЛЕ СОХРАНЕНИЯ.',
    '',
    "Веб-интерфейс:      http://localhost:$FrontendPort",
    'Логин:              admin',
    "Пароль:             $AdminPassword (сгенерирован: $GeneratedAdmin)",
    '',
    "PostgreSQL:         127.0.0.1:$DbExternalPort",
    "  БД:               $DbName",
    "  Пользователь:     $DbUser",
    "  Пароль:           $DbPassword",
    '',
    'API-ключ ЛИС и параметры LDAP задаются после входа: Администрирование → Настройки',
    '(у каждого раздела есть кнопка «Проверить соединение»).'
)

# .env — UTF-8 без BOM и с LF (так его читает docker compose);
# SETUP_INFO.txt — UTF-8 с BOM, чтобы корректно открывался в Блокноте.
$full = Join-Path $PSScriptRoot $EnvFile
[System.IO.File]::WriteAllText($full, (($envLines -join "`n") + "`n"), (New-Object System.Text.UTF8Encoding($false)))
$infoFull = Join-Path $PSScriptRoot $InfoFile
[System.IO.File]::WriteAllText($infoFull, (($infoLines -join "`r`n") + "`r`n"), (New-Object System.Text.UTF8Encoding($true)))

Write-Host ''
Write-Host '=================================================='
Write-Host "  ✓ Файл .env создан, учётные данные записаны в $InfoFile" -ForegroundColor Green
Write-Host '    (храните его в безопасном месте).'
Write-Host ''
Write-Host '  Запуск:   docker compose up -d --build'
Write-Host "  Адрес:    http://localhost:$FrontendPort  (логин admin)"
Write-Host '=================================================='
