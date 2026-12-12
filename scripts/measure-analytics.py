"""Offline, disposable macOS benchmark. Pass a built aims binary and optionally --cycles N."""
import datetime
import json
import statistics
import subprocess
import argparse
import tempfile
import time
from pathlib import Path


def generate(folder, start, end):
    stamp = datetime.datetime.now(datetime.timezone.utc).isoformat()
    usage = dict(input_tokens=100, output_tokens=40, cache_read_input_tokens=60,
                 cache_creation_input_tokens=0)
    for i in range(start, end, 100):
        with (folder / f"{i // 100}.jsonl").open("a") as out:
            for n in range(i, min(i + 100, end)):
                message = dict(id=f"m{n}", model="claude-sonnet-4-6", usage=usage, content="." * 1024)
                print(json.dumps(dict(type="assistant", sessionId=f"s{i // 100}", timestamp=stamp,
                                      requestId=f"r{n}", message=message)), file=out)


def benchmark(home, cli, cycles):
    if not cli.is_file():
        raise ValueError("Pass the path to a built aims executable")
    wrapper = home / "energy"
    source = Path(__file__).with_name("analytics-energy.c")
    subprocess.run(["xcrun", "clang", "-O2", source, "-o", wrapper], check=True)
    env = dict(PATH="/usr/bin:/bin", HOME=str(home), AIMS_HOME=str(home / ".aims"),
               TMPDIR=str(home), DO_NOT_TRACK="1", NO_COLOR="1")
    folder = home / ".claude/projects/example"
    folder.mkdir(parents=True)
    generate(folder, 0, 100000)

    def measure(n, *args):
        start = time.monotonic()
        result = subprocess.run([wrapper, cli, "tokens", *args, "--json"], env=env,
                                check=True, capture_output=True, text=True)
        elapsed = (time.monotonic() - start) * 1000
        cpu, rss, writes, energy = map(float, result.stderr.splitlines()[-1].split())
        report = json.loads(result.stdout)
        total, stats = report["Total"], report["Stats"]
        assert total["Tokens"] == n * 200 and total["Hit"] == 37.5
        assert abs(total["APIUSD"] - 0.000918 * n) < 1e-6
        assert not stats["Unavailable"] and not stats["Skipped"]
        if not stats["Changed"]:
            assert stats["Reused"] and not stats["Bytes"]
        disk = sum(p.stat().st_size for p in (home / ".aims/analytics").glob("*.json"))
        return elapsed, cpu, rss / 2**20, writes, energy / 1e9, stats["Bytes"], disk

    print("phase wall_ms cpu_ms peak_MiB write_bytes energy_J source_bytes index_bytes")
    print("cold", *measure(100000, "enable"))
    idle = [measure(100000) for _ in range(cycles)]
    assert all(row[5] == 0 and row[6] == idle[0][6] for row in idle)
    print("unchanged_median", *map(statistics.median, zip(*idle)))
    print("unchanged_p95", *(sorted(col)[(cycles * 95 - 1) // 100] for col in zip(*idle)))
    print("cycles", cycles, "total_cpu_ms", sum(r[1] for r in idle),
          "total_estimated_J", sum(r[4] for r in idle))
    generate(folder, 100000, 100001)
    print("new", *measure(100001))
    generate(folder, 100001, 100002)
    print("append", *measure(100002))
    print("A reported energy of 0 means the macOS estimate was unavailable.")


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("cli", type=Path)
    parser.add_argument("--cycles", type=int, default=7)
    args = parser.parse_args()
    if args.cycles < 1:
        parser.error("--cycles must be positive")
    with tempfile.TemporaryDirectory(prefix="aims-offline-") as tmp:
        benchmark(Path(tmp), args.cli.resolve(), args.cycles)
