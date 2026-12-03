$ErrorActionPreference = "Stop"

Write-Host "Building frontend..."
Push-Location web
npm ci
npm run build
Pop-Location

New-Item -ItemType Directory -Force -Path dist | Out-Null

$targets = @(
  @{ GOOS = "windows"; GOARCH = "amd64"; Out = "dist/meshmind-windows-amd64.exe" },
  @{ GOOS = "linux";   GOARCH = "amd64"; Out = "dist/meshmind-linux-amd64" },
  @{ GOOS = "darwin";  GOARCH = "amd64"; Out = "dist/meshmind-darwin-amd64" },
  @{ GOOS = "darwin";  GOARCH = "arm64"; Out = "dist/meshmind-darwin-arm64" }
)

foreach ($t in $targets) {
  Write-Host "Compiling $($t.GOOS)/$($t.GOARCH) -> $($t.Out)"
  $env:CGO_ENABLED = "0"
  $env:GOOS = $t.GOOS
  $env:GOARCH = $t.GOARCH
  go build -ldflags="-s -w" -o $t.Out ./cmd/meshmind
}

Remove-Item Env:\GOOS -ErrorAction SilentlyContinue
Remove-Item Env:\GOARCH -ErrorAction SilentlyContinue
Write-Host "All cross-platform binaries ready in ./dist"
