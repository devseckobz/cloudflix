param([string]$Binary='baseline',[string[]]$Cases=@('audio:2:24:independent'))
$ErrorActionPreference='Stop'
$mount = "type=bind,src=$PSScriptRoot,dst=/stress,readonly"
foreach ($case in $Cases) {
 $parts=$case.Split(':')
 $name='cf-serve-'+[guid]::NewGuid().ToString('N').Substring(0,8)
 $id=docker run -d --rm --network none --cpus=2 --memory=1g --memory-swap=1g --name $name --mount $mount --volumes-from cf-stress-build:ro cloudflix-test python3 /stress/server.py $Binary
 if ($LASTEXITCODE -ne 0) {throw 'Cannot create test server'}
 try {
  $result=docker run --rm --network "container:$name" --mount $mount --volumes-from cf-stress-build:ro cloudflix-test python3 /stress/viewers.py @parts
  if ($LASTEXITCODE -ne 0) {docker logs --tail 6 $id;throw 'Viewer test failed'}
  $usage=docker exec $id sh -c 'cd /sys/fs/cgroup; cat cpu.max memory.max memory.swap.max memory.peak; grep "^oom_kill " memory.events; grep "^usage_usec " cpu.stat'
  if ($LASTEXITCODE -ne 0 -or $usage[0] -ne '200000 100000' -or $usage[1] -ne '1073741824' -or $usage[2] -ne '0') {throw 'Unexpected cgroup limits'}
  $row=$result | ConvertFrom-Json -AsHashtable
  $row.build=$Binary
  $row.peakMiB=[math]::Round([double]$usage[3]/1MB,1)
  $row.oom=$usage[4].Split(' ')[1]
  $row.cpuSeconds=[math]::Round([double]$usage[5].Split(' ')[1]/1e6,2)
  $row | ConvertTo-Json -Compress
 } finally {
  docker stop -t 1 $id | Out-Null
 }
}
