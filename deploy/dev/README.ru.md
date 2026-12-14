# Локальный стенд

[English](README.md) | [Русский](README.ru.md)

Из корня репозитория:

```bash
bash deploy/dev/dev.sh demo
bash deploy/dev/dev.sh credentials
```

Откройте http://admin.localhost:18088/admin. Нужен Docker с Compose v2.24.4 или новее.
Порты, пустые SSH-хосты, seed/watch/clear, изолированные нагрузочные тесты,
требования Ubuntu/macOS и ограничения описаны в
[руководстве разработчика](../../docs/development.ru.md).

```bash
bash deploy/dev/dev.sh --help
```
