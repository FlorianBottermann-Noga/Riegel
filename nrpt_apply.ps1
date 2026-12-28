# Invoked by the local Windows agent. Namespace values arrive as data on stdin.
$ErrorActionPreference = 'Stop'
$owner = 'SlowAutomatics Infrastructure'
$server = '__TARGET__'
function Names($rule) { @($rule.Namespace | ForEach-Object { $_.Trim().ToLowerInvariant() } | Sort-Object -Unique) }
function Servers($rule) { @($rule.NameServers -split '[,; ]+' | Where-Object { $_ } | Sort-Object -Unique) }
function Own { @(Get-DnsClientNrptRule | Where-Object { $_.Comment -ceq $owner }) }
function Same($a,$b) { return (@($a) -join '|') -ceq (@($b) -join '|') }
function Check-Effective($wanted) {
    if (-not $wanted.Count) { return }
    $seen = @{}
    foreach ($rule in Get-DnsClientNrptPolicy -Effective) {
        $ok = Same (Servers $rule) @($server)
        foreach ($n in (Names $rule)) {
            if ($seen.ContainsKey($n)) { $seen[$n] = $seen[$n] -and $ok } else { $seen[$n] = $ok }
        }
    }
    foreach ($n in $wanted) { if (-not $seen[$n]) { throw 'Windows bestätigt die Namensauflösungsregel nicht.' } }
}
# HKLM is writable only by system administrators. Persist the previous own rules
# before the first mutation so a killed PowerShell process can resume rollback.
$journalKey='SOFTWARE\SlowAutomatics Infrastructure\NRPT'
function Read-Prior {
    $key=[Microsoft.Win32.Registry]::LocalMachine.OpenSubKey($journalKey)
    if($key){try {$value=$key.GetValue('InBearbeitung');if($null -ne $value){return (ConvertFrom-Json $value)}}finally{$key.Dispose()}}
    return $null
}
function Write-Prior($rules){
    $copy=@(foreach($r in $rules){@{Name=$r.Name;Namespace=@($r.Namespace);NameServers=@(Servers $r)}})
    $acl=New-Object Security.AccessControl.RegistrySecurity
    $acl.SetAccessRuleProtection($true,$false)
    foreach($sid in 'S-1-5-18','S-1-5-32-544'){
        $who=New-Object Security.Principal.SecurityIdentifier($sid)
        $acl.AddAccessRule((New-Object Security.AccessControl.RegistryAccessRule($who,'FullControl','Allow')))
    }
    $key=[Microsoft.Win32.Registry]::LocalMachine.CreateSubKey($journalKey,'ReadWriteSubTree','None',$acl)
    try{
        $key.SetAccessControl($acl)
        $key.SetValue('InBearbeitung',(ConvertTo-Json -InputObject @{version=1;rules=$copy} -Depth 6 -Compress))
        $key.Flush()
    }finally{$key.Dispose()}
}
function Clear-Prior {
    $key=[Microsoft.Win32.Registry]::LocalMachine.OpenSubKey($journalKey,$true)
    if($key){try{$key.DeleteValue('InBearbeitung',$false);$key.Flush()}finally{$key.Dispose()}}
}
function Restore-Prior($prior){
    if($prior.version -ne 1){throw 'Unbekanntes NRPT-Journal.'}
    $old=@(Own)
    $retained=@{}
    foreach($saved in @($prior.rules)){
        $match=@($old | Where-Object { -not $retained.ContainsKey($_.Name) -and $_.Name -eq $saved.Name } | Select-Object -First 1)
        if(-not $match.Count){$match=@($old | Where-Object {-not $retained.ContainsKey($_.Name) -and (Same (Names $_) (Names $saved)) -and (Same (Servers $_) (Servers $saved))} | Select-Object -First 1)}
        if($match.Count){
            if(-not (Same (Names $match[0]) (Names $saved)) -or -not (Same (Servers $match[0]) (Servers $saved))){
                Set-DnsClientNrptRule -Name $match[0].Name -Namespace $saved.Namespace -NameServers $saved.NameServers
            }
            $retained[$match[0].Name]=$true
        } else {
            $created=Add-DnsClientNrptRule -Namespace $saved.Namespace -NameServers $saved.NameServers -Comment $owner -PassThru
            $retained[$created.Name]=$true
        }
    }
    foreach($r in $old){if(-not $retained.ContainsKey($r.Name)){Remove-DnsClientNrptRule -Name $r.Name -Force}}
    Clear-DnsClientCache
    Clear-Prior
}
function Update-Own($desired) {
    $pending=Read-Prior
    if($null -ne $pending){Restore-Prior $pending}
    $prior = @(Own)
    if($desired.Count -eq 0 -and $prior.Count -eq 0){return}
    if($desired.Count -gt 0 -and $prior.Count -eq 1 -and (Same (Names $prior[0]) $desired) -and (Same (Servers $prior[0]) @($server))) {
        Check-Effective $desired
        return
    }
    Write-Prior $prior
    $keep = $null
    $modified = $false
    $created = $null
    $removed = @()
    try {
        if ($desired.Count) {
            if ($prior.Count) {
                $keep = $prior[0].Name
                if (-not (Same (Names $prior[0]) $desired) -or -not (Same (Servers $prior[0]) @($server))) {
                    $modified = $true
                    Set-DnsClientNrptRule -Name $keep -Namespace $desired -NameServers $server
                }
            } else {
                $created = Add-DnsClientNrptRule -Namespace $desired -NameServers $server -Comment $owner -PassThru
                $keep = $created.Name
                if (-not $keep) { throw 'Windows meldet keine Regelidentität.' }
            }
        }
        foreach ($rule in $prior) {
            if ($rule.Name -ne $keep) {
                Remove-DnsClientNrptRule -Name $rule.Name -Force
                $removed += $rule
            }
        }
        $now = @(Own)
        if ($desired.Count) {
            if ($now.Count -ne 1 -or -not (Same (Names $now[0]) $desired) -or -not (Same (Servers $now[0]) @($server))) { throw 'Lokale Regelprüfung fehlgeschlagen.' }
            Check-Effective $desired
        } elseif ($now.Count) { throw 'Die alte eigene Regel ist noch vorhanden.' }
        if ($created -or $modified -or $removed.Count) { Clear-DnsClientCache }
        Clear-Prior
    } catch {
        $saved=Read-Prior
        if($null -ne $saved){Restore-Prior $saved}
        throw
    }
}
$names = @([Console]::In.ReadToEnd() -split "\n" | ForEach-Object { $_.Trim().ToLowerInvariant() } | Where-Object { $_ } | Sort-Object -Unique)
$lease=New-Object Threading.Mutex($false,'Global\SlowAutomatics.Infrastructure.NRPT')
$held=$false
try {
    try {$held=$lease.WaitOne(5000)}catch [Threading.AbandonedMutexException]{$held=$true}
    if(-not $held){throw 'Eine Regeländerung läuft bereits.'}
    Update-Own $names
} finally {if($held){$lease.ReleaseMutex()};$lease.Dispose()}
