param(
    [ValidateRange(1,65535)][int]$Port = 17342,
    [string]$SdkDir = "$env:ProgramFiles\Microsoft Office\root\Office16\ADDINS\Microsoft Power Query for Excel Integrated\bin",
    [string]$LoaderDir = $SdkDir
)
$ErrorActionPreference = 'Stop'
$compiler = "$env:WINDIR\Microsoft.NET\Framework64\v4.0.30319\csc.exe"
$work = Join-Path ([IO.Path]::GetTempPath()) ("Playlet-WebView2-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $work | Out-Null
try {
    $core = 'Microsoft.Web.WebView2.Core.dll'
    $forms = 'Microsoft.Web.WebView2.WinForms.dll'
    Copy-Item -LiteralPath "$SdkDir\$core", "$SdkDir\$forms", "$LoaderDir\WebView2Loader.dll" -Destination $work
    Copy-Item -LiteralPath "$PSScriptRoot\test_webview2.cs" -Destination $work
    $exe = "$work\probe.exe"
    & $compiler /nologo /platform:x64 /target:exe "/out:$exe" "/reference:$work\$core" "/reference:$work\$forms" "$work\test_webview2.cs"
    if ($LASTEXITCODE) { throw 'Failed to compile WebView2 probe' }
    & $exe "http://127.0.0.1:$Port/" "$work\profile"
    if ($LASTEXITCODE) { throw 'WebView2 did not deliver the report' }
} finally {
    # WebView2 may hold profile files briefly after the control is disposed.
    for ($attempt = 0; ; $attempt++) {
        try { Remove-Item -LiteralPath $work -Recurse -Force; break }
        catch {
            if ($attempt -ge 40) { throw }
            Start-Sleep -Milliseconds 250
        }
    }
}
