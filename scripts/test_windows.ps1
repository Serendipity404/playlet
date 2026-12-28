param([Parameter(Mandatory=$true)][string]$Library)
$ErrorActionPreference = 'Stop'
$absolute = (Resolve-Path -LiteralPath $Library).ProviderPath
Add-Type -TypeDefinition @"
using System;
using System.Runtime.InteropServices;
public static class PlayletNative {
 [DllImport(@"$absolute", CallingConvention=CallingConvention.Cdecl)]
 public static extern IntPtr DuanjuRequest(byte[] request);
 [DllImport(@"$absolute", CallingConvention=CallingConvention.Cdecl)]
 public static extern void DuanjuFree(IntPtr data);
}
"@
function Invoke-PlayletRequest($Request) {
    $payload = (ConvertTo-Json -Compress $Request) + "`0"
    $address = [PlayletNative]::DuanjuRequest([Text.Encoding]::UTF8.GetBytes($payload))
    try {
        $result = [Runtime.InteropServices.Marshal]::PtrToStringAnsi($address)
        if (!$result.StartsWith('{') -or !$result.Contains('"ok":true')) { throw 'DLL request failed' }
    } finally {
        [PlayletNative]::DuanjuFree($address)
    }
}
$root = Join-Path ([IO.Path]::GetTempPath()) ('playlet-test-' + [Guid]::NewGuid())
Invoke-PlayletRequest @{action='initialize';root=$root}
foreach ($n in 1..20) { Invoke-PlayletRequest @{action='cancelRead';readId='test'} }
Write-Output 'Windows bridge passed'
