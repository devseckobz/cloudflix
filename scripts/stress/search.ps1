# PowerShell 7.4+, from repository root. No access to real providers or user data.
$ErrorActionPreference='Stop'
$PSNativeCommandUseErrorActionPreference=$true
$image='cloudflix-search-v2'
$bench='cloudflix-search-'+[guid]::NewGuid().ToString('N')
docker build -f scripts/test.Dockerfile -t $image .
docker volume create $bench | Out-Null
try {
 docker run --rm --network none --user root -v "${bench}:/bench" $image bash -c 'bash scripts/stress/media.sh && chown tester:tester /bench'
 docker run --rm --network none -v cloudflix-release-go-v1:/home/tester/.cache/go-build -v "${bench}:/bench" $image bash -c 'npm run build --prefix frontend && go build -ldflags "-X main.knabenEndpoint=http://127.0.0.1:8914/search -X main.tmdbSearchEndpoint=http://127.0.0.1:8914/tmdb" -o /bench/search-v2 ./cmd/cloudflix'
 $mount="type=bind,src=$PWD/scripts/stress,dst=/stress,readonly"
 $job=docker run -d --network none --cpus=2 --memory=1g --memory-swap=1g --mount $mount -v "${bench}:/bench:ro" $image python3 /stress/server.py search-v2
 try {
  docker exec $job cat /sys/fs/cgroup/cpu.max /sys/fs/cgroup/memory.max /sys/fs/cgroup/memory.swap.max
  docker run --rm --network "container:$job" -v "${bench}:/bench:ro" --mount $mount $image python3 /stress/search_v2.py
  docker exec $job cat /sys/fs/cgroup/memory.peak /sys/fs/cgroup/memory.events
 } finally {
  docker rm -f $job | Out-Null
 }
} finally {
 docker volume rm $bench | Out-Null
}
