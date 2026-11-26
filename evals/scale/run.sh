#!/usr/bin/env bash
# Runs the scale benchmark against a throwaway PostgreSQL container limited to 2 CPUs and 4 GiB with no swap,
# the same pgvector image as compose.postgres.yaml and its default settings. The container and its anonymous volume
# are removed afterwards. Usage: evals/scale/run.sh <report.json> [benchmark flags...]
set -euo pipefail
out=${1:?report path}
shift
image=${MINDMAX_SCALE_IMAGE:-pgvector/pgvector:0.8.7-pg17-bookworm@sha256:7d0a41464797aeb9862dfdc0bbf1526b82cfd324cdd8036df19e3545f4a9ccb8}
go=${GO_BINARY:-/Users/grejo.j/.gvm/gos/go1.25.5/bin/go}
name=mindmax-scale-$$
port=${MINDMAX_SCALE_PORT:-55470}
cleanup() { docker rm -f -v "$name" >/dev/null 2>&1 || true; }
trap cleanup EXIT
docker run -d --pull=never --name "$name" --cpus 2 --memory 4g --memory-swap 4g \
  -e POSTGRES_PASSWORD=bench -e POSTGRES_USER=bench -e POSTGRES_DB=bench \
  -p "127.0.0.1:$port:5432" "$image" >/dev/null
for _ in $(seq 60); do docker exec "$name" pg_isready -h 127.0.0.1 -U bench -d bench >/dev/null 2>&1 && break; sleep 1; done
sleep 2
cd "$(dirname "$0")/../.."
env -u PGHOST "$go" run ./evals/scale -database-url "postgres://bench:bench@127.0.0.1:$port/bench?sslmode=disable" -out "$out" "$@"
# The container's memory high-water mark (includes page cache) and its anonymous memory now.
peak=$(docker exec "$name" cat /sys/fs/cgroup/memory.peak 2>/dev/null || echo unknown)
anon=$(docker exec "$name" sh -c "grep '^anon ' /sys/fs/cgroup/memory.stat | cut -d' ' -f2" 2>/dev/null || echo unknown)
oom=$(docker exec "$name" sh -c "grep '^oom_kill ' /sys/fs/cgroup/memory.events | cut -d' ' -f2" 2>/dev/null || echo unknown)
python3 - "$out" "$peak" "$anon" "$oom" "$image" <<'EOF'
import json, sys
path, peak, anon, oom, image = sys.argv[1:]
r = json.load(open(path))
r["container"] = {"image": image, "cpus": 2, "memoryLimitBytes": 4 * 1024**3, "swap": 0,
                  "memoryPeakBytes": int(peak) if peak.isdigit() else peak,
                  "anonBytesAtEnd": int(anon) if anon.isdigit() else anon,
                  "oomKills": int(oom) if oom.isdigit() else oom,
                  "note": "memory.peak includes page cache; the benchmark process ran outside the container"}
json.dump(r, open(path, "w"), indent=2, ensure_ascii=False)
open(path, "a").write("\n")
EOF
echo "report: $out"
