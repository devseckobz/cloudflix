# Run in an isolated Linux container. Never use an installed Cloudflix data directory.
param(
 [ValidateSet('native','hybrid','automatic')][string]$Mode='native',
 [string]$Volume='cloudflix-hybrid-fixture',
 [string]$Archive='tmp/hybrid/prowlarr.tar.gz',
 [switch]$SharedOrigin
)
$ErrorActionPreference='Stop'
$PSNativeCommandUseErrorActionPreference=$true
$job='cf-search-'+[guid]::NewGuid().ToString('N').Substring(0,8)
$key=[guid]::NewGuid().ToString('N')
$mount="type=bind,src=$PSScriptRoot,dst=/stress,readonly"
$shared=@('--mount',$mount,'--mount',"type=volume,src=$Volume,dst=/bench,readonly",'-e',"FIXTURE_KEY=$key")
$extra=@()
if($SharedOrigin){$shared+=@('-e','SHARED_ORIGIN=1')}
if($Mode -ne 'native'){
 $tar=(Resolve-Path -LiteralPath $Archive).Path
 if((Get-FileHash -LiteralPath $tar).Hash -ne '70997b717873236879c997141d52d30f767aad8f5c0bdb230559262a7c675593'){throw 'Unexpected Prowlarr binary'}
 $extra=@('--mount',"type=bind,src=$tar,dst=/fixture/prowlarr.tar.gz,readonly")
}
if($Mode -eq 'automatic'){$extra+=@('--user','root')}
$id=docker run -d --rm --network none --cpus=2 --memory=1g --memory-swap=1g --name $job @shared @extra cloudflix-prowlarr-test bash /stress/search-server.sh $Mode
try {
 docker run --rm --network "container:$job" @shared cloudflix-prowlarr-test python3 /stress/hybrid.py $Mode
 $usage=docker exec $id sh -c 'cd /sys/fs/cgroup; cat cpu.max memory.max memory.swap.max memory.peak; grep "^oom_kill " memory.events; grep "^usage_usec " cpu.stat'
 if ($usage[0] -ne '200000 100000' -or $usage[1] -ne '1073741824' -or $usage[2] -ne '0') {throw 'Unexpected cgroup limits'}
 [ordered]@{mode=$Mode;peakMiB=[math]::Round([double]$usage[3]/1MB,1);oom=$usage[4].Split(' ')[1];cpuSeconds=[math]::Round([double]$usage[5].Split(' ')[1]/1e6,2)}|ConvertTo-Json -Compress
} finally {
 docker stop -t 1 $id | Out-Null
}
