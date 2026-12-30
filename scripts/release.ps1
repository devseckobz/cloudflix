#Requires -Version 7.4
# Explicit publication only. Use build-release.ps1 for an offline rehearsal.
[CmdletBinding(DefaultParameterSetName='Check')]
param(
 [Parameter(Mandatory,ParameterSetName='Ship')][string]$CommitMessage,
 [Parameter(Mandatory,ParameterSetName='Resume')][switch]$Resume
)
Set-StrictMode -Version Latest
$ErrorActionPreference='Stop'
$PSNativeCommandUseErrorActionPreference=$true
Set-Location (Split-Path $PSScriptRoot)
$repo='devseckobz/cloudflix'
$gh=if (Get-Command gh.exe -ErrorAction SilentlyContinue) {'gh.exe'} else {"$env:ProgramFiles\GitHub CLI\gh.exe"}
if (!(Get-Command $gh -ErrorAction SilentlyContinue)) {throw 'Install GitHub CLI and run gh auth login --hostname github.com --web'}
$ghRepo="github.com/$repo"
$api="repos/$repo/releases"

function Get-CloudflixRemote([string]$Ref) {
 $match=git ls-remote --refs origin $Ref
 if ($match) {return ($match -split '\s+')[0]}
 return ''
}

function Get-CloudflixRelease([string]$Tag) {
 # The releases list includes unpublished drafts for users with push access.
 $id=& $gh api --hostname github.com "$($api)?per_page=100" --paginate --jq ".[] | select(.tag_name == `"$Tag`") | .id"
 if (!$id) {return $null}
 if (@($id).Count -ne 1 -or $id -notmatch '^\d+$') {throw "Ambiguous release $Tag"}
 return (& $gh api --hostname github.com "$api/$id" | ConvertFrom-Json)
}

function Test-CloudflixAssets($Release,$Assets,[switch]$Partial) {
 if ($Release.tag_name -cne $tag -or $Release.target_commitish -cne $commit -or $Release.prerelease) {throw 'Unexpected release target'}
 $seen=@{}
 foreach ($asset in $Release.assets) {
  $name=$asset.name
  if (!$Assets.Contains($name) -or $seen[$name] -or $asset.state -ne 'uploaded' -or $asset.digest -cne "sha256:$($Assets[$name])") {
   throw "Unexpected, incomplete or mismatched asset $name. No existing asset was overwritten."
  }
  $seen[$name]=$true
 }
 if (!$Partial -and $seen.Count -ne 5) {throw 'Five matching assets required'}
}

if ((git remote get-url origin) -cne "https://github.com/$repo.git" -or
    (git remote get-url --push origin) -cne "https://github.com/$repo.git" -or
    (git branch --show-current) -cne 'main') {throw 'Expected Cloudflix origin and local main'}
if ((& $gh api --hostname github.com "repos/$repo" --jq '.permissions.push') -cne 'true') {throw "GitHub CLI requires write access to $repo"}
if ($PSCmdlet.ParameterSetName -eq 'Check') {Write-Host "GitHub CLI has push access to $repo"; return}
if ($env:GIT_INDEX_FILE) {throw 'Publication requires the normal Git index'}
if ((git ls-files --others --exclude-standard)) {throw 'Review untracked files before release'}
$head=git rev-parse HEAD
$tree=git write-tree
$workflow=(git show "${tree}:.github/workflows/release.yml") -join "`n"
if ($workflow -cnotmatch '(?m)^\s*TAG="(v\d+\.\d+\.\d+)"\s*$') {throw 'Missing release tag'}
$tag=$Matches[1]
$root=Join-Path $PWD "tmp/releases/$tag/$tree"
if ((git diff --name-only)) {throw 'Resolve unstaged tracked changes before releasing'}
$origin=Get-CloudflixRemote 'refs/heads/main'
$existing=Get-CloudflixRemote "refs/tags/$tag"
if ($existing) {throw "Tag $tag already exists. Refusing to reuse it."}
$release=Get-CloudflixRelease $tag
if (!$Resume) {
 if ($origin -cne $head -or $release) {throw 'Main diverged or a release already exists'}
 $old=(git show 'HEAD:.github/workflows/release.yml') -join "`n"
 if ($old -cnotmatch '(?m)^\s*TAG="v(\d+\.\d+)\.(\d+)"\s*$') {throw 'Missing previous version'}
 if ($tag -cne "v$($Matches[1]).$([int]$Matches[2]+1)") {throw 'Stage exactly one patch bump in release.yml'}
 if ((git tag --list $tag)) {throw "Local tag $tag already exists"}
 if (!(Test-Path -LiteralPath "$root/verified.json")) {& "$PSScriptRoot/build-release.ps1"}
} elseif ((git rev-parse 'HEAD^{tree}') -cne $tree -or ($origin -ne $head -and $origin -ne (git rev-parse 'HEAD^'))) {
 throw 'Resume only the verified release commit on main'
}
$receipt=Get-Content -Raw -LiteralPath "$root/verified.json" | ConvertFrom-Json -AsHashtable
$assets=$receipt.assets
if ($receipt.tree -cne $tree -or $receipt.tag -cne $tag -or $assets.Count -ne 5) {throw 'Build receipt mismatch'}
foreach ($name in 'cloudflix-linux-amd64.tar.gz','cloudflix-linux-amd64.tar.gz.sha256','cloudflix-media-sources.tar.gz','cloudflix-media-sources.tar.gz.sha256','cloudflix-media-notices.txt') {
 if (!$assets.Contains($name) -or (Get-FileHash -LiteralPath "$root/dist/$name" -Algorithm SHA256).Hash -ne $assets[$name]) {throw "Local asset mismatch for $name"}
}
if ((git write-tree) -cne $tree -or (git rev-parse HEAD) -cne $head) {throw 'Local source changed during build'}
if (!$Resume) {git commit -m $CommitMessage}
$commit=git rev-parse HEAD
if ((git rev-parse 'HEAD^{tree}') -cne $tree) {throw 'Commit does not match tested source'}
if ($origin -ne $commit) {git push origin "${commit}:refs/heads/main"}
if ((Get-CloudflixRemote 'refs/heads/main') -cne $commit -or (Get-CloudflixRemote "refs/tags/$tag")) {throw 'Remote target changed'}
if (!$release) {
 & $gh release create $tag --repo $ghRepo --target $commit --title "Cloudflix $tag" --generate-notes --draft
 $release=Get-CloudflixRelease $tag
}
if (!$release -or !$release.draft) {throw 'Expected a draft for this commit'}
Test-CloudflixAssets $release $assets -Partial
$missing=@(foreach ($name in $assets.Keys) {
 if ($name -cnotin @($release.assets | ForEach-Object { $_.name })) {"$root/dist/$name"}
})
if ($missing.Count) {& $gh release upload $tag @missing --repo $ghRepo}
$draft=& $gh api --hostname github.com "$api/$($release.id)" | ConvertFrom-Json
Test-CloudflixAssets $draft $assets
if (!$draft.draft -or (Get-CloudflixRemote "refs/tags/$tag") -or (Get-CloudflixRemote 'refs/heads/main') -cne $commit) {throw 'Remote changed during upload'}
$published=& $gh api --hostname github.com --method PATCH "$api/$($release.id)" -F draft=false -f make_latest=true | ConvertFrom-Json
Test-CloudflixAssets $published $assets
if ($published.draft -or (Get-CloudflixRemote "refs/tags/$tag") -cne $commit) {throw 'Release tag verification failed'}
Write-Host "$tag $commit $($published.html_url)"
