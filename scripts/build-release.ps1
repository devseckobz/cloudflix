#Requires -Version 7.4
# Build exactly the staged tree. This entry point has no publication capability.
[CmdletBinding()]
param()
$ErrorActionPreference='Stop'
$PSNativeCommandUseErrorActionPreference=$true
Set-StrictMode -Version Latest
Set-Location (Split-Path $PSScriptRoot)
$tree=git write-tree
$workflow=(git show "${tree}:.github/workflows/release.yml") -join "`n"
$tags=[regex]::Matches($workflow,'(?m)^\s*TAG="(v\d+\.\d+\.\d+)"\s*$')
if ($tags.Count -ne 1) {throw 'Expected one TAG assignment in the release workflow'}
$tag=$tags[0].Groups[1].Value
if (!$workflow.Contains("(for example $tag)")) {throw 'Release example must match TAG'}
$job="cloudflix-build-$([guid]::NewGuid().ToString('N'))"
$root=Join-Path $PWD "tmp/releases/$tag/$tree"
$artifactDir=Join-Path $root 'dist'
if (Test-Path -LiteralPath $root) {throw "Build directory already exists. Preserve it and use a new working directory or resume the verified build at $root"}
# PowerShell 7.4+ preserves binary data between native commands. Git archive
# excludes untracked and ignored paths and supplies the committed line endings.
$iid=Join-Path ([IO.Path]::GetTempPath()) "$job.id"
try {
 git archive --format=tar $tree | docker build --platform linux/amd64 -f scripts/test.Dockerfile --iidfile $iid -t cloudflix-build:local -
 $image=(Get-Content -Raw -LiteralPath $iid).Trim()
 if ($image -notmatch '^sha256:[a-f0-9]{64}$') {throw 'No immutable Docker image ID'}
} finally {
 if (Test-Path -LiteralPath $iid) {Remove-Item -LiteralPath $iid}
}
docker create --name $job --network none -v cloudflix-release-go-v1:/home/tester/.cache/go-build $image bash -c 'bash scripts/test-container.sh && bash scripts/package-release.sh "$1"' _ $tag | Out-Null
try {
 docker start -a $job
 if ((docker inspect -f '{{.State.ExitCode}}' $job) -ne '0') {throw 'Release gates or packaging failed'}
 New-Item -ItemType Directory -Path $root -Force | Out-Null
 docker cp "${job}:/work/dist" $artifactDir
 $files=Get-ChildItem -LiteralPath $artifactDir -File | Sort-Object Name
 if ($files.Count -ne 5) {throw 'Expected five release assets'}
 $assets=[ordered]@{}
 foreach ($file in $files) {
  if (!$file.Length) {throw "Empty release asset $($file.Name)"}
  $assets[$file.Name]=(Get-FileHash -Algorithm SHA256 -LiteralPath $file.FullName).Hash.ToLowerInvariant()
 }
 foreach ($name in 'cloudflix-linux-amd64.tar.gz','cloudflix-media-sources.tar.gz') {
  if ((Get-Content -Raw -LiteralPath "$artifactDir/$name.sha256").Trim() -cne "$($assets[$name])  $name") {throw "Checksum mismatch for $name"}
 }
 if ((git write-tree) -ne $tree) {throw 'Staged files changed while building'}
 [IO.File]::WriteAllText("$root/verified.json",(@{tree=$tree;tag=$tag;assets=$assets} | ConvertTo-Json))
 Write-Host "Verified $tag in $artifactDir"
} finally {
 docker rm -f $job | Out-Null
}
