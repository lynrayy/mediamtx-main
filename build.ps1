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

$sourceText = [System.IO.File]::ReadAllText((Join-Path $root "main.go"))
$versionMatch = [regex]::Match(
    $sourceText,
    '(?m)^[ \t]*const appVersion[ \t]*=[ \t]*"(\d+\.\d+\.\d+)"[ \t]*$'
)
if (-not $versionMatch.Success) {
    throw 'main.go must define const appVersion = "MAJOR.MINOR.PATCH"'
}
$appVersion = $versionMatch.Groups[1].Value
$versionParts = $appVersion.Split(".")

function Set-SettingsVersion {
    param([string]$Path, [string]$Version)

    $content = [System.IO.File]::ReadAllText($Path)
    if ($content -match '(?im)^[ \t]*version[ \t]*=') {
        $pattern = [regex]::new('(?im)^([ \t]*version[ \t]*=[ \t]*).*$')
        $updated = $pattern.Replace($content, ('${1}' + $Version), 1)
    } else {
        $updated = "version=$Version`r`n$content"
    }

    if ($updated -cne $content) {
        [System.IO.File]::WriteAllText(
            $Path,
            $updated,
            [System.Text.UTF8Encoding]::new($false)
        )
    }
}

Set-SettingsVersion -Path (Join-Path $root "settings.ini") -Version $appVersion

# Сгенерированные ассеты, нужные для сборки (VERSION и hls.min.js — в .gitignore):
if (-not (Test-Path (Join-Path $root "internal\core\VERSION"))) {
    Set-Content -NoNewline -Path (Join-Path $root "internal\core\VERSION") -Value "v0.0.0"
}
if (-not (Test-Path (Join-Path $root "internal\servers\hls\hls.min.js"))) {
    & $goExe generate ./internal/core/ ./internal/servers/hls/
    if ($LASTEXITCODE -ne 0) { throw "go generate failed" }
}

New-Item -ItemType Directory -Force -Path (Join-Path $root "dist") | Out-Null

$ffmpegArchiveName = "ffmpeg-n9.1-latest-win64-gpl-9.1.zip"
$ffmpegArchiveUrl = "https://github.com/FFmpeg-Builds/FFmpeg-Builds/releases/download/latest/$ffmpegArchiveName"
$ffmpegArchiveSha256 = "a9d84520a101a59d5c9b19fefa317dbd1ec05c4fc9a51277527b7120b6b1800e"
$ffmpegCacheDir = Join-Path $env:TEMP "kilo\questStreamReciever-ffmpeg"
$ffmpegArchive = Join-Path $ffmpegCacheDir $ffmpegArchiveName
$ffmpegExecutable = Join-Path $ffmpegCacheDir "ffmpeg.exe"
$ffmpegAsset = Join-Path $root "internal\servers\webrtc\ffmpeg.exe.gz"
$resourcePath = Join-Path $root "resource.syso"

$env:CGO_ENABLED = "0"
try {
    New-Item -ItemType Directory -Force -Path $ffmpegCacheDir | Out-Null
    if (Test-Path $ffmpegArchive) {
        $actualSha256 = (Get-FileHash -Path $ffmpegArchive -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($actualSha256 -ne $ffmpegArchiveSha256) {
            Remove-Item $ffmpegArchive -Force
        }
    }
    if (-not (Test-Path $ffmpegArchive)) {
        $downloadPath = "$ffmpegArchive.download"
        Remove-Item $downloadPath -Force -ErrorAction SilentlyContinue
        $curl = Get-Command curl.exe -ErrorAction SilentlyContinue
        if ($curl) {
            & $curl.Source -L --fail --retry 3 --output $downloadPath $ffmpegArchiveUrl
            if ($LASTEXITCODE -ne 0) { throw "FFmpeg download failed" }
        } else {
            Invoke-WebRequest -Uri $ffmpegArchiveUrl -OutFile $downloadPath
        }
        $actualSha256 = (Get-FileHash -Path $downloadPath -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($actualSha256 -ne $ffmpegArchiveSha256) {
            Remove-Item $downloadPath -Force -ErrorAction SilentlyContinue
            throw "FFmpeg archive SHA-256 mismatch: $actualSha256"
        }
        Move-Item -Path $downloadPath -Destination $ffmpegArchive
    }

    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $zip = [System.IO.Compression.ZipFile]::OpenRead($ffmpegArchive)
    try {
        $entry = $zip.Entries |
            Where-Object { $_.FullName -match '(^|/)bin/ffmpeg\.exe$' } |
            Select-Object -First 1
        if (-not $entry) { throw "FFmpeg executable not found in the verified archive" }
        $entryStream = $entry.Open()
        $outputStream = [System.IO.File]::Create($ffmpegExecutable)
        try {
            $entryStream.CopyTo($outputStream)
        } finally {
            $entryStream.Dispose()
            $outputStream.Dispose()
        }
    } finally {
        $zip.Dispose()
    }

    $ffmpegBuildConfig = (& $ffmpegExecutable -hide_banner -buildconf 2>&1 | Out-String)
    if ($LASTEXITCODE -ne 0 -or
        $ffmpegBuildConfig -notmatch '--enable-gpl' -or
        $ffmpegBuildConfig -notmatch '--enable-libx264' -or
        $ffmpegBuildConfig -notmatch '--enable-libx265') {
        throw "The verified FFmpeg binary does not provide the required GPL/libx264/libx265 build"
    }

    $ffmpegInput = [System.IO.File]::OpenRead($ffmpegExecutable)
    $ffmpegOutput = [System.IO.File]::Create($ffmpegAsset)
    try {
        $gzip = [System.IO.Compression.GZipStream]::new(
            $ffmpegOutput,
            [System.IO.Compression.CompressionLevel]::Optimal
        )
        try {
            $ffmpegInput.CopyTo($gzip)
        } finally {
            $gzip.Dispose()
        }
    } finally {
        $ffmpegInput.Dispose()
        $ffmpegOutput.Dispose()
    }

    & $goExe run github.com/josephspurrier/goversioninfo/cmd/goversioninfo@v1.7.0 `
        "-ver-major=$($versionParts[0])" `
        "-ver-minor=$($versionParts[1])" `
        "-ver-patch=$($versionParts[2])" `
        "-ver-build=0" `
        "-product-ver-major=$($versionParts[0])" `
        "-product-ver-minor=$($versionParts[1])" `
        "-product-ver-patch=$($versionParts[2])" `
        "-product-ver-build=0" `
        "-file-version=$appVersion" `
        "-product-version=$appVersion" `
        "-company=Lynrayy" `
        "-description=questStreamReciever" `
        "-internal-name=questStreamReciever" `
        "-original-name=questStreamReciever.exe" `
        "-product-name=questStreamReciever" `
        "-o=$resourcePath"
    if ($LASTEXITCODE -ne 0) { throw "Version resource generation failed" }

    & $goExe build -tags embedded_ffmpeg -trimpath -ldflags "-s -w -X main.appVersion=$appVersion" -o (Join-Path $root "dist\questStreamReciever.exe") .
    if ($LASTEXITCODE -ne 0) { throw "go build failed" }
} finally {
    Remove-Item $resourcePath -Force -ErrorAction SilentlyContinue
    Remove-Item $ffmpegAsset -Force -ErrorAction SilentlyContinue
}

# go build оставляет рядом questStreamReciever.exe~ при перезаписи на Windows.
Remove-Item (Join-Path $root "dist\questStreamReciever.exe~") -Force -ErrorAction SilentlyContinue

# settings.ini в dist не затираем, если пользователь его уже правил.
$distIni = Join-Path $root "dist\settings.ini"
if (-not (Test-Path $distIni)) {
    Copy-Item (Join-Path $root "settings.ini") $distIni
}
Set-SettingsVersion -Path $distIni -Version $appVersion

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

$distLicenses = Join-Path $root "dist\LICENSES"
New-Item -ItemType Directory -Force -Path $distLicenses | Out-Null
Copy-Item (Join-Path $root "THIRD_PARTY_NOTICES.txt") (Join-Path $distLicenses "THIRD_PARTY_NOTICES.txt")
Copy-Item (Join-Path $root "COPYING.GPLv2.txt") (Join-Path $distLicenses "GPL-2.0.txt")

Write-Host ""
Write-Host "Готово. В dist\: exe, settings.ini и папка lang\ с переводами:"
Get-ChildItem (Join-Path $root "dist") -Recurse | ForEach-Object {
    $rel = $_.FullName.Substring((Join-Path $root "dist").Length + 1)
    Write-Host "  $rel  ($($_.Length) B)"
}
