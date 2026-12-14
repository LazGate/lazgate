#!/usr/bin/env python3
"""Record docker samples and bounded authenticated dashboard load."""
import argparse
import concurrent.futures
import http.cookiejar
import json
import os
import statistics
import subprocess
import threading
import time
import urllib.request
import urllib.parse
from pathlib import Path

p = argparse.ArgumentParser()
p.add_argument("--phase", required=True)
p.add_argument("--seconds", type=int, default=90)
p.add_argument("--requests", action="store_true")
p.add_argument("--active", type=int)
p.add_argument("--output", required=True, type=Path)
p.add_argument("--data-volume", default="lazgate-loadbench-data")
p.add_argument("--container-prefix", default="lazgate-loadbench")
p.add_argument("--base-url", default="http://localhost:28088")
p.add_argument("--origin", help="configured public origin when using a local port forward")
p.add_argument("--kinds", nargs="+", choices=("server", "hysteria", "amnezia", "masque"), default=["server", "hysteria", "amnezia", "masque"])
args = p.parse_args()
if args.active is not None:
    subprocess.run(["docker","run","--rm","-v",args.data_volume+":/lab","python:3.12-alpine@sha256:c5ba3deef00c7758561a0f03c26f44f10589263d40e732b8748e0d1f38f6dd89","python","-c",f'import json; from pathlib import Path; Path("/lab/control.json").write_text(json.dumps({{"Active":{args.active}}}))'],check=True)
names = [f"{args.container_prefix}-{kind}" for kind in args.kinds]

def process_counters(name):
    result = subprocess.run(["docker", "exec", name, "cat", "/proc/1/io",
                             "/sys/fs/cgroup/cpu.stat", "/sys/fs/cgroup/io.stat"],
                            capture_output=True, text=True)
    counters = {}
    for line in result.stdout.splitlines():
        fields = line.split()
        if len(fields) == 2 and fields[1].isdigit():
            counters[fields[0].rstrip(":")] = int(fields[1])
        elif fields and ":" in fields[0]:
            for field in fields[1:]:
                key, value = field.split("=", 1)
                counters["block_" + key] = counters.get("block_" + key, 0) + int(value)
    return {"at": time.time(), "values": counters, "error": result.stderr if result.returncode else ""}

counter_start = {name: process_counters(name) for name in names}
samples = []
stop = threading.Event()
def monitor():
    proc = subprocess.Popen(["docker","stats","--format","{{json .}}",*names],stdout=subprocess.PIPE,text=True)
    try:
        for line in proc.stdout:
            if stop.is_set(): break
            try: samples.append({"at":time.time(),**json.JSONDecoder().raw_decode(line[line.index("{"):])[0]})
            except (ValueError,KeyError): pass
    finally:
        proc.terminate()
        proc.wait(timeout=10)
thread = threading.Thread(target=monitor,daemon=True)
results = []
base = args.base_url
origin = args.origin or base
admin_host = urllib.parse.urlsplit(origin).netloc
opener = None
if args.requests:
    jar = http.cookiejar.CookieJar()
    opener = urllib.request.build_opener(urllib.request.HTTPCookieProcessor(jar))
    req = urllib.request.Request(base+"/admin/api/v1/auth/login",data=json.dumps({"login":"load-admin","password":os.environ["LOAD_ADMIN_PASSWORD"]}).encode(),headers={"Content-Type":"application/json","Host":admin_host,"Origin":origin})
    with opener.open(req,timeout=30) as r: assert r.status==200
thread.start()
start=time.monotonic()
end=start+args.seconds
sections=["summary","traffic","servers","downtime","top","online","traffic-servers"]
def request(index):
    section=sections[index%len(sections)]
    days=[1,7,30][(index//len(sections))%3]
    now=int(time.time()*1000)
    url=f"{base}/admin/api/v1/dashboard/{section}?from_ms={now-days*86400000}&to_ms={now}&limit=10"
    t=time.monotonic()
    try:
        with opener.open(urllib.request.Request(url,headers={"Host":admin_host}),timeout=60) as r:
            raw=r.read();json.loads(raw)
        result={"section":section,"days":days,"seconds":time.monotonic()-t,"bytes":len(raw),"ok":True}
    except Exception as e:
        result={"section":section,"days":days,"seconds":time.monotonic()-t,"ok":False,"error":str(e)}
    results.append(result)
with concurrent.futures.ThreadPoolExecutor(max_workers=2) as pool:
    futures=[]
    index=0
    while time.monotonic()<end:
        futures=[f for f in futures if not f.done()]
        if opener and len(futures)<2:
            futures.append(pool.submit(request,index));index+=1
        time.sleep(1)
    for f in futures: f.result()
stop.set()
thread.join(timeout=10)
def mib(raw):
    raw=raw.split("/")[0].strip()
    for unit,factor in [("GiB",1024),("MiB",1),("KiB",1/1024),("B",1/1048576)]:
        if raw.endswith(unit):return float(raw[:-len(unit)])*factor
    raise ValueError(raw)
summary={}
for name in names:
    values=[s for s in samples if s.get("Name")==name]
    if values:
        cpu=[float(v["CPUPerc"].rstrip("%")) for v in values]
        summary[name]={"samples":len(cpu),"cpu_mean_pct":statistics.mean(cpu),"cpu_peak_pct":max(cpu),"working_set_peak_mib":max(mib(v["MemUsage"]) for v in values)}
    proc=subprocess.run(["docker","exec",name,"cat","/proc/1/status","/sys/fs/cgroup/memory.peak","/sys/fs/cgroup/memory.events"],capture_output=True,text=True)
    summary.setdefault(name,{})["process_status"]=proc.stdout
    first, last = counter_start[name], process_counters(name)
    elapsed = last["at"] - first["at"]
    delta = {key: value-first["values"][key] for key, value in last["values"].items() if key in first["values"]}
    summary[name]["counters"] = {"seconds": elapsed, "delta": delta, "errors": [first["error"], last["error"]]}
    if "usage_usec" in delta:
        summary[name]["cpu_integrated_pct"] = delta["usage_usec"] / (elapsed * 10000)
out={"phase":args.phase,"wall_seconds":time.monotonic()-start,"summary":summary,"requests":results,"samples":samples}
args.output.parent.mkdir(parents=True,exist_ok=True)
args.output.write_text(json.dumps(out,indent=2))
compact = {name: {key: value for key, value in row.items() if key not in ("process_status", "counters")} for name, row in summary.items()}
print(json.dumps({"phase":args.phase,"summary":compact,"requests":len(results),"failures":sum(not x["ok"] for x in results)}),flush=True)
if any(not x["ok"] for x in results):
    raise SystemExit("dashboard requests failed; inspect measurement.json")
