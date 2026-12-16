# Сборка questStreamReciever.exe для Windows — без Docker и Makefile.
# Результат: dist\questStreamReciever.exe + dist\settings.ini + dist\lang\*.json.
#
# Нужен Go (https://go.dev/dl/ или: winget install -e --id GoLang.Go).
# При первой сборке Go скачает зависимости из go.mod (нужен интернет).

$ErrorActionPreference = "Stop"

$go = Get-Command go -ErrorAction SilentlyContinue
if (-not $go) {
    $candidates = @(
        "C:\Program Files\Go\bin\go.exe",
        "$env:LOCALAPPDATA\Programs\Go\bin\go.exe",
        "$env:USERPROFILE\go\bin\go.exe",
        "C:\Users\kaisd\AppData\Local\Temp\kilo\go-sdk\bin\go.exe"
    )
    foreach ($c in $candidates) {
        if (Test-Path $c) { $go = Get-Item $c; break }
    }
}
if (-not $go) {
    throw "Go не найден. Установите: winget install -e --id GoLang.Go"
}
$goExe = $go.Source
if (-not $goExe) { $goExe = $go.FullName }
Write-Host "Go: $(& $goExe version)"

$root = $PSScriptRoot
if (-not $root) { $root = (Get-Location).Path }

# Сгенерированные ассеты, нужные для сборки (VERSION и hls.min.js — в .gitignore):
if (-not (Test-Path (Join-Path $root "internal\core\VERSION"))) {
    Set-Content -NoNewline -Path (Join-Path $root "internal\core\VERSION") -Value "v0.0.0"
}
if (-not (Test-Path (Join-Path $root "internal\servers\hls\hls.min.js"))) {
    & $goExe generate ./internal/core/ ./internal/servers/hls/
    if ($LASTEXITCODE -ne 0) { throw "go generate failed" }
}

New-Item -ItemType Directory -Force -Path (Join-Path $root "dist") | Out-Null

$env:CGO_ENABLED = "0"
& $goExe build -trimpath -ldflags "-s -w" -o (Join-Path $root "dist\questStreamReciever.exe") .
if ($LASTEXITCODE -ne 0) { throw "go build failed" }

# go build оставляет рядом questStreamReciever.exe~ при перезаписи на Windows.
Remove-Item (Join-Path $root "dist\questStreamReciever.exe~") -Force -ErrorAction SilentlyContinue

# settings.ini в dist не затираем, если пользователь его уже правил.
$distIni = Join-Path $root "dist\settings.ini"
if (-not (Test-Path $distIni)) {
    Copy-Item (Join-Path $root "settings.ini") $distIni
}

# Языковые паки: dist\lang\en.json, ru.json (существующие не затираем —
# это пользовательские переводы, сервер подхватывает их по запросу).
$distLang = Join-Path $root "dist\lang"
New-Item -ItemType Directory -Force -Path $distLang | Out-Null
foreach ($code in @("en", "ru")) {
    $dst = Join-Path $distLang "$code.json"
    if (-not (Test-Path $dst)) {
        Copy-Item (Join-Path $root "internal\servers\webrtc\lang\$code.json") $dst
    }
}

Write-Host ""
Write-Host "Готово. В dist\: exe, settings.ini и папка lang\ с переводами:"
Get-ChildItem (Join-Path $root "dist") -Recurse | ForEach-Object {
    $rel = $_.FullName.Substring((Join-Path $root "dist").Length + 1)
    Write-Host "  $rel  ($($_.Length) B)"
}
