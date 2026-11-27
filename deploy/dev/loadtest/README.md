# Isolated Load Tests

[English](README.md) | [Русский](README.ru.md)

```bash
bash deploy/dev/dev.sh bench smoke
bash deploy/dev/dev.sh bench steady --history --seconds 600 --warmup 120 --requests
bash deploy/dev/dev.sh bench offline --observations 12
```

Run from the repository root. Docker builds the binaries; Python 3 orchestrates
fresh, uniquely named fixtures. No existing development data or historical /tmp
binaries are used. Outputs are private under `.local-dev/load-results`.

See [development](../../../docs/development.md#load-tests) for workload semantics,
full 14-day delivery tests and interpreting results.

The Go synthetic adapters exercise the shared agent runtime and actual gRPC
transport. They do not measure VPN packet processing. `seed.py` creates retained
history; `settle.py` finishes fixture rollups before a steady-state measurement.
`disk.py` and `agent_size.py` inspect allocation outside timed phases.
