#!/usr/bin/env python3
"""Disposable, source-built load lab. Never attaches to a development database."""
import argparse
import json
import os
from pathlib import Path
import secrets
import signal
import subprocess
import sys
import time
import urllib.request

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
PYTHON = "python:3.12-alpine@sha256:c5ba3deef00c7758561a0f03c26f44f10589263d40e732b8748e0d1f38f6dd89"
KINDS = ("hysteria", "amnezia", "masque")


def run(*args, **kwargs):
    return subprocess.run([str(x) for x in args], check=True, text=True, **kwargs)


def arguments():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("scenario", nargs="?", choices=("smoke", "steady", "offline"), default="smoke")
    p.add_argument("--seconds", type=int, default=60, help="measurement window; use 600 for comparisons")
    p.add_argument("--warmup", type=int, default=35)
    p.add_argument("--history", action="store_true", help="seed 60 days, retaining 14 days of raw reports (several GiB)")
    p.add_argument("--active", type=int, choices=(0, 100, 200, 300), default=300)
    p.add_argument("--requests", action="store_true", help="also request dashboard sections")
    p.add_argument("--observations", type=int, default=40320, help="offline: 30-second observations; 40320 represents 14 days")
    p.add_argument("--kind", choices=(*KINDS, "all"), default="all")
    p.add_argument("--no-build", action="store_true")
    p.add_argument("--keep", action="store_true", help="keep stopped fixtures; credentials are private test data")
    p.add_argument("--image", default="lazgate-loadtest:local")
    a = p.parse_args()
    if not 1 <= a.seconds <= 3600 or not 0 <= a.warmup <= 3600:
        p.error("seconds must be 1..3600 and warmup 0..3600")
    if not 1 <= a.observations <= 40320:
        p.error("observations must be 1..40320")
    if a.scenario == "offline" and a.history:
        p.error("offline uses a fresh accounting database; omit --history")
    return a


def main():
    args = arguments()
    signal.signal(signal.SIGTERM, lambda *_: sys.exit(143))
    prefix = "lazbench-" + time.strftime("%Y%m%d-%H%M%S") + "-" + secrets.token_hex(3)
    out = ROOT / ".local-dev/load-results" / prefix
    out.mkdir(parents=True, mode=0o700)
    os.chmod(out, 0o700)
    volume = prefix + "-data"
    containers, volumes = [], [volume]
    network_created = False
    print("Results:", out, flush=True)
    if not args.no_build:
        run("docker", "build", "-f", ROOT / "deploy/dev/Dockerfile", "--target", "loadtest", "-t", args.image, ROOT)
    run("docker", "volume", "create", volume)

    def tool(*flags, entry="loadtest", state=None):
        mounts = ["-v", volume + ":/lab"]
        if state:
            mounts += ["-v", state + ":/state"]
        return run("docker", "run", "--rm", "--network", prefix, *mounts,
                   "--entrypoint", entry, args.image, *flags)

    def script(name, destination, state=None, extra=()):
        mounts = ["-v", volume + ":/lab", "-v", str(HERE) + ":/scripts:ro"]
        if state:
            mounts += ["-v", state + ":/state"]
        with destination.open("w") as log:
            run("docker", "run", "--rm", *mounts, PYTHON, "python", "/scripts/" + name, *extra, stdout=log)

    def start(name, *flags):
        containers.append(name)
        run("docker", "run", "-d", "--name", name, "--network", prefix, *flags)

    def wait_job(name):
        code = run("docker", "wait", name, capture_output=True).stdout.strip()
        logs = run("docker", "logs", name, capture_output=True)
        (out / (name + ".log")).write_text(logs.stdout + logs.stderr)
        if code != "0":
            raise RuntimeError(f"{name} failed ({code}); see saved log")

    try:
        run("docker", "network", "create", prefix)
        network_created = True
        tool(entry="lab-init")
        tool("-mode", "populate", "-connections-per-node", "150" if args.scenario == "offline" else "100")
        os.environ["LOAD_ADMIN_PASSWORD"] = secrets.token_urlsafe(32)
        run("docker", "run", "--rm", "-e", "LOAD_ADMIN_PASSWORD", "-v", volume + ":/lab", args.image, "-mode", "admin")
        if args.history:
            print("Seeding two months; progress is in history.log", flush=True)
            script("seed.py", out / "history.log")
            script("settle.py", out / "settle.log")
        script("disk.py", out / "disk-before.json")
        kinds = KINDS if args.kind == "all" else (args.kind,)
        states = {}
        if args.scenario == "offline":
            for kind in kinds:
                state = prefix + "-" + kind + "-state"
                states[kind] = state
                volumes.append(state)
                with (out / (kind + "-seed.log")).open("w") as log:
                    run("docker", "run", "--rm", "-v", volume + ":/lab", "-v", state + ":/state", args.image,
                        "-mode", "offline-seed", "-kind", kind, "-offline-observations", str(args.observations), stdout=log)
                script("agent_size.py", out / (kind + "-before.json"), state)
        env = {
            "LAZ_ADDR": "0.0.0.0:8088", "LAZ_PUBLIC_BASE_URL": "http://localhost",
            "LAZ_DATA": "/lab/server/laz.db", "LAZ_AUTH_DATA": "/lab/server/auth.db",
            "LAZ_TRANSPORT_DATA": "/lab/server/transport.db", "LAZ_RATE_LIMIT_ENABLED": "false",
            "LAZ_AGENT_GRPC_ADDR": "0.0.0.0:9443", "LAZ_AGENT_GRPC_TARGET": "server:9443",
            "LAZ_AGENT_GRPC_CERT_FILE": "/lab/server/server.crt", "LAZ_AGENT_GRPC_KEY_FILE": "/lab/server/server.key",
        }
        flags = [s for k, v in env.items() for s in ("-e", k + "=" + v)]
        start(prefix + "-server", "--network-alias", "server", "--cpus", "2", "--memory", "1g",
              "-p", "127.0.0.1::8088", "-p", "127.0.0.1::6060", "-v", volume + ":/lab",
              "-v", str(HERE) + ":/scripts:ro", *flags, "--entrypoint", "sh", args.image, "/scripts/start-profile.sh")
        port = run("docker", "port", prefix + "-server", "8088/tcp", capture_output=True).stdout.strip()
        base = "http://" + port
        for _ in range(90):
            try:
                urllib.request.urlopen(base + "/healthz", timeout=2).close()
                break
            except OSError:
                time.sleep(1)
        else:
            raise RuntimeError("load server failed readiness")
        if args.scenario == "offline":
            for kind in kinds:
                name = prefix + "-" + kind
                start(name, "--cpus", "1", "--memory", "512m", "-v", volume + ":/lab:ro",
                      "-v", states[kind] + ":/state", "-v", str(out) + ":/profiles", args.image,
                      "-mode", "offline-drain", "-kind", kind, "-offline-observations", str(args.observations),
                      "-offline-cpuprofile", "/profiles/" + kind + ".pprof")
                wait_job(name)
                script("agent_size.py", out / (kind + "-after.json"), states[kind])
        else:
            for kind in KINDS:
                state = prefix + "-" + kind + "-state"
                volumes.append(state)
                start(prefix + "-" + kind, "--cpus", "1", "--memory", "512m", "-v", volume + ":/lab:ro",
                      "-v", state + ":/state", args.image, "-kind", kind)
            time.sleep(args.warmup)
            profile_port = run("docker", "port", prefix + "-server", "6060/tcp", capture_output=True).stdout.strip()
            with (out / "server.pprof").open("wb") as f:
                profile = subprocess.Popen(["curl", "--fail", "--silent", "--show-error", "http://" + profile_port + "/debug/pprof/profile?seconds=" + str(args.seconds)], stdout=f)
                try:
                    command = [sys.executable, HERE / "measure.py", "--phase", args.scenario,
                               "--seconds", args.seconds, "--active", args.active, "--data-volume", volume,
                               "--container-prefix", prefix, "--base-url", base, "--origin", env["LAZ_PUBLIC_BASE_URL"], "--output", out / "measurement.json"]
                    if args.requests:
                        command.append("--requests")
                    run(*command)
                    if profile.wait(timeout=args.seconds + 30):
                        raise RuntimeError("CPU profile failed")
                finally:
                    if profile.poll() is None:
                        profile.terminate()
                        profile.wait()
        run("docker", "stop", *containers)
        if args.scenario == "offline":
            script("verify.py", out / "verification.json", extra=("--observations", str(args.observations), "--protocols", str(len(kinds))))
        elif args.active and args.warmup + args.seconds >= 65:
            script("verify.py", out / "verification.json")
        script("disk.py", out / "disk-after.json")
        (out / "manifest.json").write_text(json.dumps({"arguments": vars(args), "prefix": prefix, "volumes": volumes,
            "revision": run("git", "-C", ROOT, "rev-parse", "HEAD", capture_output=True).stdout.strip(),
            "changes": run("git", "-C", ROOT, "status", "--short", capture_output=True).stdout,
            "docker": run("docker", "info", "--format", "{{json .}}", capture_output=True).stdout,
            "image": run("docker", "image", "inspect", args.image, "--format", "{{.Id}}", capture_output=True).stdout.strip()}, indent=2))
        print("Completed:", out)
    finally:
        for name in containers:
            logs = subprocess.run(["docker", "logs", name], capture_output=True, text=True)
            (out / (name + ".log")).write_text(logs.stdout + logs.stderr)
            subprocess.run(["docker", "stop", name], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        if not args.keep:
            if containers:
                subprocess.run(["docker", "rm", "-f", *containers], check=True)
            for v in volumes:
                subprocess.run(["docker", "volume", "rm", v], check=True)
            if network_created:
                subprocess.run(["docker", "network", "rm", prefix], check=True)


if __name__ == "__main__":
    main()
