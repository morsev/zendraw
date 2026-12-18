$ErrorActionPreference = "Stop"

function Invoke-Step {
    param(
        [string]$Label,
        [scriptblock]$Action
    )
    Write-Host "==> $Label"
    & $Action
    if ($LASTEXITCODE -ne 0) {
        throw "$Label failed with exit code $LASTEXITCODE"
    }
}

$prevGOOS = $env:GOOS
$prevGOARCH = $env:GOARCH

try {
    Invoke-Step "Running tests" {
        go test ./...
    }

    Invoke-Step "Building WASM (web/main.wasm)" {
        $env:GOOS = "js"
        $env:GOARCH = "wasm"
        go build -o web/main.wasm ./cmd/wasm
    }
}
finally {
    if ($null -ne $prevGOOS) { $env:GOOS = $prevGOOS } else { Remove-Item Env:GOOS -ErrorAction SilentlyContinue }
    if ($null -ne $prevGOARCH) { $env:GOARCH = $prevGOARCH } else { Remove-Item Env:GOARCH -ErrorAction SilentlyContinue }
}

Invoke-Step "Building desktop executable (zendraw.exe)" {
    go build -ldflags="-H=windowsgui" -o zendraw.exe ./cmd/desktop
}

New-Item -ItemType Directory -Force -Path "cmd/installer/assets" | Out-Null
Copy-Item -Force "zendraw.exe" "cmd/installer/assets/zendraw.exe"

New-Item -ItemType Directory -Force -Path "dist" | Out-Null
Invoke-Step "Building installer (dist/ZenDraw-Setup.exe)" {
    go build -ldflags="-H=windowsgui" -o dist/ZenDraw-Setup.exe ./cmd/installer
}

Write-Host ""
Write-Host "Build artifacts:"
foreach ($path in @("web/main.wasm", "zendraw.exe", "dist/ZenDraw-Setup.exe")) {
    $item = Get-Item $path
    $sizeMB = "{0:N2} MB" -f ($item.Length / 1MB)
    Write-Host ("  {0,-26} {1,12} bytes ({2})" -f $path, $item.Length, $sizeMB)
}
