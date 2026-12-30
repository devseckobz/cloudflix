#Requires -Version 7.4
# Offline contract check. All Git and GitHub commands are local functions.
Set-StrictMode -Version Latest
$ErrorActionPreference='Stop'
$env:GIT_INDEX_FILE=$null
$old=Get-Location
$dir=New-TemporaryFile
Remove-Item -LiteralPath $dir.FullName
$root=$dir.FullName
$tree='a'*40
$commit='c'*40
$head='b'*40
$repo='devseckobz/cloudflix'
$state=@{local=$head;remote=$head;published=$false;release=$null;fail=$true;uploads=0}
function git {
 switch ($args[0]) {
  'remote' {"https://github.com/$repo.git"}
  'branch' {'main'}
  'write-tree' {$tree}
  'show' {if ($args[1].StartsWith('HEAD:')) {'TAG="v1.2.3"'} else {'TAG="v1.2.4"'}}
  'rev-parse' {if ($args[1] -eq 'HEAD^{tree}') {$tree} else {$state.local}}
  'ls-remote' {
   if ($args[-1] -eq 'refs/heads/main') {$state.remote}
   elseif ($state.published) {$state.remote}
  }
  'commit' {$state.local=$commit}
  'push' {if ($args[2] -ne "${commit}:refs/heads/main") {throw 'Wrong push'}; $state.remote=$state.local}
  'ls-files' {}
  'diff' {}
  'tag' {}
  default {throw "Unexpected git $args"}
 }
}
function gh.exe {
 if ($args[0] -eq 'api') {
  if ($args -contains '.permissions.push') {return 'true'}
  if ($args -contains '--paginate') {if ($state.release) {return '17'}; return}
  if ($args -contains 'PATCH') {
   if ($state.release.assets.Count -ne 5 -or $state.remote -ne $commit) {throw 'Early publication'}
   $state.release.draft=$false
   $state.published=$true
  }
  return ($state.release | ConvertTo-Json -Depth 5)
 }
 if ($args[1] -eq 'create') {
  if ($state.release -or $args -notcontains '--draft' -or $args -notcontains $commit) {throw 'Unexpected draft'}
  $state.release=@{id=17;tag_name=$args[2];target_commitish=$commit;prerelease=$false;draft=$true;assets=@();html_url='offline'}
 } elseif ($args[1] -eq 'upload') {
  foreach ($file in $args[3..($args.Length-3)]) {
   $name=Split-Path $file -Leaf
   $state.release.assets+=@{name=$name;state='uploaded';digest="sha256:$($assets[$name])"}
   $state.uploads++
   if ($state.fail) {$state.fail=$false; throw 'Interrupted'}
  }
 } else {throw "Unexpected gh $args"}
}

try {
 $dist="$root/tmp/releases/v1.2.4/$tree/dist"
 New-Item -ItemType Directory -Path $dist,"$root/scripts" -Force | Out-Null
 Copy-Item -LiteralPath "$PSScriptRoot/release.ps1" -Destination "$root/scripts/"
 $runner="$root/scripts/release.ps1"
 $assets=@{}
 foreach ($name in 'cloudflix-linux-amd64.tar.gz','cloudflix-linux-amd64.tar.gz.sha256','cloudflix-media-sources.tar.gz','cloudflix-media-sources.tar.gz.sha256','cloudflix-media-notices.txt') {
  [IO.File]::WriteAllText("$dist/$name",$name)
  $assets[$name]=(Get-FileHash -LiteralPath "$dist/$name").Hash.ToLowerInvariant()
 }
 [IO.File]::WriteAllText("$dist/../verified.json",(@{assets=$assets;tree=$tree;tag='v1.2.4'} | ConvertTo-Json))
 & $runner
 try {& $runner -CommitMessage 'test';throw 'Expected interruption'} catch {if ($_.Exception.Message -ne 'Interrupted') {throw}}
 if ($state.published -or $state.uploads -ne 1) {throw 'Interrupted upload exposed release'}
 $saved=$state.release.assets[0].digest
 $state.release.assets[0].digest='sha256:broken'
 try {& $runner -Resume;throw 'Accepted bad asset'} catch {if ($_.Exception.Message -notlike 'Unexpected, incomplete*') {throw}}
 $state.release.assets[0].digest=$saved
 & $runner -Resume
 if (!$state.published -or $state.uploads -ne 5) {throw 'Missing assets or duplicate uploads'}
 try {& $runner -Resume;throw 'Reused tag'} catch {if ($_.Exception.Message -notlike 'Tag * already exists*') {throw}}
 Write-Host 'PASS draft, interruption, checksum refusal, resume, publication and tag reuse refusal'
} finally {
 Set-Location $old
 if ((Split-Path $root -Parent) -eq [IO.Path]::GetTempPath().TrimEnd([IO.Path]::DirectorySeparatorChar)) {
  Remove-Item -Recurse -Force -LiteralPath $root
 }
}
