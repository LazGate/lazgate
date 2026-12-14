# Local Lab

[English](README.md) | [Русский](README.ru.md)

From the repository root:

```bash
bash deploy/dev/dev.sh demo
bash deploy/dev/dev.sh credentials
```

Open http://admin.localhost:18088/admin. Requires Docker with Compose v2.24.4 or newer.
See the [developer guide](../../docs/development.md) for ports, empty SSH targets,
seed/watch/clear, isolated load tests, Ubuntu/macOS prerequisites and limitations.

```bash
bash deploy/dev/dev.sh --help
```
