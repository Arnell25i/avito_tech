# PR Reviewer Assignment Service

Простой HTTP-сервис для назначения ревьюеров на pull request'ы по командам.

## Хранилище

Данные хранятся в PostgreSQL. Схема таблиц создаётся автоматически при старте сервиса.

## Запуск через Docker Compose

Нужны `docker` и `docker compose`.

```bash
docker compose up --build
```

Команда поднимет:

- сервис `db` (PostgreSQL 16) с базой `prreviewer`;
- сервис `app` с HTTP API на порту `8080`.

Стандартные значения окружения заданы в `docker-compose.yml`:

- `POSTGRES_DB=prreviewer`
- `POSTGRES_USER=prreviewer`
- `POSTGRES_PASSWORD=prreviewer`
- `ADDR=:8080`
- `DB_DSN=postgres://prreviewer:prreviewer@db:5432/prreviewer?sslmode=disable`

После старта сервиса можно проверить здоровье:

```bash
curl http://localhost:8080/health
```

## Локальный запуск без Docker

Нужен запущенный PostgreSQL и переменная окружения `DB_DSN`, например:

```bash
export DB_DSN=postgres://prreviewer:prreviewer@localhost:5432/prreviewer?sslmode=disable
go run ./cmd/server
```

Сервер слушает `:8080` или значение переменной `ADDR`.

## Нагрузочное тестирование

Для нагрузки используется отдельный бинарь:

```bash
go run ./loadtest
```

Пример результатов на локальной машине при 20 воркерах и 5 секундах теста:

```text
Load test: 20 workers, 5s, total requests: 189560
RPS: 37912.0
OK: 189560, errors: 0
Latency (microseconds): avg=521, p50=245, p90=1079, p99=4667
```

## Дополнительные эндпоинты

- `GET /stats/assignments` — статистика назначений ревьюеров по пользователям.
- `POST /team/deactivate` — массовая деактивация пользователей команды и переназначение ревьюверов в открытых PR.

## Линтер

Используется `golangci-lint` с конфигурацией из `.golangci.yml`:

- включены `govet`, `staticcheck`;
- `errcheck` отключен.
