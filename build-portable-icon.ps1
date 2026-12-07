param(
    [string]$Version = '7.1.2-37',
    [string]$RedistDir = ''
)
$ErrorActionPreference = 'Stop'
Set-Location -LiteralPath $PSScriptRoot
if (-not (Test-Path 'main.go') -or -not (Test-Path 'normalize.go') -or -not (Test-Path 'go.mod')) { throw 'Extract the fix into the root of webp-heic-converter first.' }
if (-not (Get-Command go -ErrorAction SilentlyContinue)) { throw 'Go is required on the build PC.' }
$env:GOOS = 'windows'
$env:GOARCH = 'amd64'
$env:CGO_ENABLED = '1'
$utf8 = New-Object System.Text.UTF8Encoding($false)
$work = Join-Path ([System.IO.Path]::GetTempPath()) ('converter-build-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $work | Out-Null
try {
    $headers = @{ 'User-Agent' = 'webp-heic-converter-build'; 'Accept' = 'application/vnd.github+json' }
    $release = Invoke-RestMethod -Headers $headers -Uri "https://api.github.com/repos/ImageMagick/ImageMagick/releases/tags/$Version"
    $assetName = "ImageMagick-$Version-portable-Q16-x64.7z"
    $asset = @($release.assets | Where-Object { $_.name -eq $assetName })
    if ($asset.Count -ne 1 -or $asset[0].digest -notmatch '^sha256:[a-fA-F0-9]{64}$') { throw "Release asset or SHA256 not found: $assetName" }
    $archive = Join-Path $work $assetName
    Write-Host "Downloading $assetName ..."
    Invoke-WebRequest -UseBasicParsing -Uri $asset[0].browser_download_url -OutFile $archive
    $actual = (Get-FileHash -Algorithm SHA256 -LiteralPath $archive).Hash
    if ($actual -ne $asset[0].digest.Substring(7)) { throw 'ImageMagick archive SHA256 mismatch.' }
    $unpack = Join-Path $work 'unpacked'
    New-Item -ItemType Directory -Path $unpack | Out-Null
    # Use an existing 7-Zip if available; otherwise fetch the official standalone extractor.
    $sevenZip = $null
    $sevenZipCommand = Get-Command 7z.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1
    if ($sevenZipCommand) { $sevenZip = $sevenZipCommand.Source }
    if (-not $sevenZip) {
        $candidate = Join-Path $env:ProgramFiles '7-Zip\7z.exe'
        if (Test-Path -LiteralPath $candidate -PathType Leaf) { $sevenZip = $candidate }
    }
    if (-not $sevenZip) {
        $sevenZipVersion = '26.06'
        Write-Host "Downloading standalone 7-Zip $sevenZipVersion ..."
        $sevenZipRelease = Invoke-RestMethod -Headers $headers -Uri "https://api.github.com/repos/ip7z/7zip/releases/tags/$sevenZipVersion"
        $sevenZipAsset = @($sevenZipRelease.assets | Where-Object { $_.name -eq '7zr.exe' })
        if ($sevenZipAsset.Count -ne 1 -or $sevenZipAsset[0].digest -notmatch '^sha256:[a-fA-F0-9]{64}$') { throw 'Official 7zr.exe asset or SHA256 not found.' }
        $sevenZip = Join-Path $work '7zr.exe'
        Invoke-WebRequest -UseBasicParsing -Uri $sevenZipAsset[0].browser_download_url -OutFile $sevenZip
        if ((Get-FileHash -Algorithm SHA256 -LiteralPath $sevenZip).Hash -ne $sevenZipAsset[0].digest.Substring(7)) { throw '7zr.exe SHA256 mismatch.' }
    }
    Write-Host 'Extracting portable ImageMagick with 7-Zip ...'
    & $sevenZip x $archive "-o$unpack" -y
    if ($LASTEXITCODE -ne 0) { throw "7-Zip extraction failed (exit code $LASTEXITCODE)." }
    $magicks = @(Get-ChildItem -LiteralPath $unpack -Filter 'magick.exe' -File -Recurse)
    if ($magicks.Count -ne 1) { throw 'Expected exactly one magick.exe in portable archive.' }
    $root = $magicks[0].Directory.FullName
    $magick = $magicks[0].FullName
    # Optional app-local MSVC runtime files from an authorized VS redist directory.
    # Copy only into the private package; no system installation is performed.
    if ($RedistDir) {
        Get-ChildItem -LiteralPath $RedistDir -Filter '*.dll' -File -Recurse | ForEach-Object {
            $target = Join-Path $root $_.Name
            if (-not (Test-Path -LiteralPath $target)) { Copy-Item -LiteralPath $_.FullName -Destination $target }
        }
    }
    # Public-domain ICC v2 profile, suitable for older printing software.
    $profile = Join-Path $root 'print-srgb.icc'
    Invoke-WebRequest -UseBasicParsing -Uri 'https://raw.githubusercontent.com/saucecontrol/Compact-ICC-Profiles/master/profiles/sRGB-v2-magic.icc' -OutFile $profile
    $icc = [System.IO.File]::ReadAllBytes($profile)
    if ($icc.Length -lt 128 -or [Text.Encoding]::ASCII.GetString($icc,36,4) -ne 'acsp') { throw 'Downloaded ICC profile is invalid.' }
    [System.IO.File]::WriteAllText((Join-Path $root 'print-srgb-license.txt'), "sRGB-v2-magic.icc: saucecontrol/Compact-ICC-Profiles, CC0 1.0. https://github.com/saucecontrol/Compact-ICC-Profiles", $utf8)
    # Test the portable binary in an environment without developer PATH or global ImageMagick config.
    $oldPath = $env:PATH
    $oldHome = $env:MAGICK_HOME
    $oldConfig = $env:MAGICK_CONFIGURE_PATH
    try {
        $env:PATH = "$root;$env:SystemRoot\System32;$env:SystemRoot"
        $env:MAGICK_HOME = $root
        $env:MAGICK_CONFIGURE_PATH = $root
        & $magick -version
        if ($LASTEXITCODE -ne 0) { throw 'Portable ImageMagick cannot start. If needed, use -RedistDir with the x64 MSVC redistributable DLL directory.' }
        foreach ($format in @('webp','heic','jpg')) {
            $sample = Join-Path $work "test.$format"
            if ($format -eq 'heic') {
                # Real 128x128 HEVC/HEIC fixture, generated offline and verified with libheif.
                # Windows ImageMagick may decode HEIC without supporting HEIC encoding.
                $heicFixture = 'AAAAGGZ0eXBoZWljAAAAAG1pZjFoZWljAAABYW1ldGEAAAAAAAAAL2hkbHIAAAAAAAAAAHBpY3QAAAAAAAAAAAAAAABQaWN0dXJlSGFuZGxlcgAAAAAOcGl0bQAAAAAAAQAAAB5pbG9jAAAAAEQAAAEAAQAAAAEAAAGBAAAAHgAAACZpaW5mAAAAAAABAAAAGGluZmUCAAAAAAEAAGh2YzFSZWQAAAAA1GlwcnAAAAC1aXBjbwAAABRpc3BlAAAAAAAAAIAAAACAAAAAdmh2Y0MBAWAAAACQAAAAAAAe8AD8/fj4AAAPA6AAAQAYQAEMAf//AWAAAAMAkAAAAwAAAwAelZgJoQABAClCAQEBYAAAAwCQAAADAAADAB6gECAgWWVmkkyuaAgAAAMACAAAAwDIQKIAAQAHRAHBcrQiQAAAABBwaXhpAAAAAAMICAgAAAATY29scm5jbHgAAQANAAYAAAAAF2lwbWEAAAAAAAAAAQABBAGCAwQAAAAmbWRhdAAAABooAa8dgPfPgP/xzB/KXhczla6+s1htePBjwA=='
                [System.IO.File]::WriteAllBytes($sample, [Convert]::FromBase64String($heicFixture))
            } else {
                & $magick -size 128x128 'xc:red' $sample
                if ($LASTEXITCODE -ne 0) { throw "Cannot encode test $format" }
            }
            $result = Join-Path $work "from-$format.jpg"
            & $magick ($sample+'[0]') -auto-orient -colorspace sRGB -background white -alpha remove -alpha off -type TrueColor -depth 8 -strip -profile $profile -interlace none -sampling-factor '4:4:4' -quality 100 $result
            if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $result)) {
                & $magick -list format | Select-String -Pattern 'HEIC|HEIF|WEBP|JPEG'
                throw "Cannot normalize test $format (decode or JPEG output failed)."
            }
            Write-Host "PASS: $format -> JPEG" -ForegroundColor Green
        }
    } finally {
        $env:PATH = $oldPath
        $env:MAGICK_HOME = $oldHome
        $env:MAGICK_CONFIGURE_PATH = $oldConfig
    }
    # Bundle the full portable directory, including configs, dependencies and notices.
    $zip = Join-Path $PSScriptRoot 'portable-magick.zip'
    if (Test-Path -LiteralPath $zip) { Remove-Item -LiteralPath $zip -Force }
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    [System.IO.Compression.ZipFile]::CreateFromDirectory($root, $zip, [System.IO.Compression.CompressionLevel]::Optimal, $false)
    # Minimal, guarded patch of the original source; leave all conversion options intact.
    $normalizePath = Join-Path $PSScriptRoot 'normalize.go'
    $mainPath = Join-Path $PSScriptRoot 'main.go'
    $normalize = [System.IO.File]::ReadAllText($normalizePath)
    if (-not $normalize.Contains('portableMagickPath()')) {
        if ([regex]::Matches($normalize, 'exec\.LookPath\("magick"\)').Count -ne 2) { throw 'Unexpected normalize.go: expected two LookPath calls.' }
        $profilePattern = '(?s)profile\s*:=\s*filepath\.Join\(\s*os\.Getenv\("SystemRoot"\),.*?"sRGB Color Space Profile\.icm",?\s*\)'
        if ([regex]::Matches($normalize, $profilePattern).Count -ne 1) { throw 'Unexpected normalize.go: system ICC block not found.' }
        $normalize = [regex]::Replace($normalize, $profilePattern, 'profile := filepath.Join(filepath.Dir(magick), "print-srgb.icc")')
        $normalize = $normalize.Replace('exec.LookPath("magick")','portableMagickPath()').Replace('exec.Command(', 'portableMagickCommand(')
        $normalize = [regex]::Replace($normalize, '(?m)^\s*"os/exec"\s*\r?\n', "`n")
        $normalize = [regex]::Replace($normalize, 'fmt\.Errorf\("ImageMagick не установлен"\)', 'fmt.Errorf("portable ImageMagick: %w", err)')
    }
    $main = [System.IO.File]::ReadAllText($mainPath)
    if (-not $main.Contains('defer cleanupPortableMagick()')) {
        if (-not [regex]::IsMatch($main,'func main\(\)\s*\{')) { throw 'Unexpected main.go: main not found.' }
        $main = [regex]::Replace($main,'func main\(\)\s*\{',"func main() {`n`tdefer cleanupPortableMagick()")
    }
    [System.IO.File]::WriteAllText($normalizePath,$normalize,$utf8)
    [System.IO.File]::WriteAllText($mainPath,$main,$utf8)
    # Windows Explorer / shortcut icon: use the project's original icon.png.
    $iconPath = Join-Path $PSScriptRoot 'icon.png'
    if (-not (Test-Path -LiteralPath $iconPath -PathType Leaf)) { throw 'icon.png is missing from the project root.' }
    $iconWork = Join-Path $work 'winres'
    New-Item -ItemType Directory -Path $iconWork | Out-Null
    Copy-Item -LiteralPath $iconPath -Destination (Join-Path $iconWork 'icon.png')
    $iconJson = Join-Path $iconWork 'winres.json'
    # Only icon resources: do not introduce a new manifest or version metadata.
    [System.IO.File]::WriteAllText($iconJson, '{"RT_GROUP_ICON":{"APP":{"0000":"icon.png"}}}', $utf8)
    $iconObject = Join-Path $PSScriptRoot 'converter_icon_windows_amd64.syso'
    $otherObjects = @(Get-ChildItem -LiteralPath $PSScriptRoot -Filter '*.syso' -File | Where-Object { $_.FullName -ne $iconObject })
    $patchIconAfterBuild = $otherObjects.Count -gt 0
    # If an earlier version of this script generated the icon, regenerate it.
    if (Test-Path -LiteralPath $iconObject) { Remove-Item -LiteralPath $iconObject -Force }
    if (-not $patchIconAfterBuild) {
        Write-Host 'Embedding application icon ...'
        & go run github.com/tc-hib/go-winres@v0.3.3 make --in $iconJson --arch amd64 --out (Join-Path $PSScriptRoot 'converter_icon')
        if ($LASTEXITCODE -ne 0 -or -not (Test-Path -LiteralPath $iconObject -PathType Leaf)) { throw 'Windows icon resource generation failed.' }
    }
    & gofmt -w main.go normalize.go portable_magick.go
    if ($LASTEXITCODE -ne 0) { throw 'gofmt failed.' }
    & go test -tags nodynamic ./...
    if ($LASTEXITCODE -ne 0) { throw 'go test failed.' }
    $output = Join-Path $PSScriptRoot 'webp-heic-converter-portable.exe'
    & go build -tags nodynamic -ldflags '-H=windowsgui -s -w' -o $output .
    if ($LASTEXITCODE -ne 0) { throw 'go build failed.' }
    if ($patchIconAfterBuild) {
        # Avoid duplicate .rsrc sections if the project already has a resource object.
        # Preserve existing manifest and version resources.
        & go run github.com/tc-hib/go-winres@v0.3.3 patch --in $iconJson --no-backup $output
        if ($LASTEXITCODE -ne 0) { throw 'Windows icon patch failed.' }
    }
    Write-Host 'PASS: Windows executable icon embedded' -ForegroundColor Green
    Write-Host "Built: $output" -ForegroundColor Green
} finally {
    Remove-Item -LiteralPath $work -Recurse -Force -ErrorAction SilentlyContinue
}
