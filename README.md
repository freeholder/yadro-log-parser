# Парсер логов

Микросервис на Go для загрузки логов из папки `data/`, парсинга секционных `ibdiagnet2`-логов, сохранения результата в PostgreSQL и получения топологии через REST API.

## Что реализовано

- Go 1.24;
- чтение файлов только из `data/`;
- поддержка обычного файла, директории, `.zip` и `.tar.gz`;
- парсинг секций `START_NODES`, `START_PORTS`, `START_SWITCHES`, `START_SYSTEM_GENERAL_INFORMATION`;
- парсинг файла `ibdiagnet2.sharp_an_info`;
- транзакционное сохранение результата в PostgreSQL;
- автоматическое применение миграций при старте приложения;
- REST API на стандартном `net/http`;
- структурные JSON-логи в stdout;
- Docker Compose с сервисами `app` и `db`.

## Запуск

Положите лог или архив в папку `data/`. В репозитории уже есть пример:

```text
data/ibdiagnet2.db_csv
data/ibdiagnet2.sharp_an_info
```

Запуск:

```bash
docker compose up -d --build
```

Приложение доступно на `http://localhost:8080`.

Порт можно переопределить:

```bash
PORT=8090 docker compose up -d --build
```

## Переменные окружения

| Переменная | Значение по умолчанию | Описание |
| --- | --- | --- |
| `DATABASE_URL` | `postgres://postgres:postgres@localhost:5432/logparser?sslmode=disable` | строка подключения к PostgreSQL |
| `PORT` | `8080` | порт HTTP-сервера |
| `LOG_LEVEL` | `info` | уровень логов: `debug`, `info`, `warn`, `error` |
| `DATA_DIR` | `data` | директория с логами |
| `MIGRATIONS_DIR` | `migrations` | директория миграций |

## API

### Healthcheck

```bash
curl http://localhost:8080/health
```

### Parse

Можно передать директорию:

```bash
curl -X POST http://localhost:8080/api/v1/parse/ \
  -H "Content-Type: application/json" \
  -d '{"path":"data"}'
```

Можно передать конкретный файл или архив внутри `data/`:

```bash
curl -X POST http://localhost:8080/api/v1/parse/ \
  -H "Content-Type: application/json" \
  -d '{"path":"data/ibdiagnet2.db_csv"}'
```

Успешный ответ:

```json
{
  "log_id": 1
}
```

Если лог битый, файл отклоняется, а в таблице `logs` сохраняется запись со статусом `failed`.

### Topology

```bash
curl http://localhost:8080/api/v1/topology/1
```

Ответ содержит список узлов и группы `hosts`, `switches`, `unknown`.

### Node

```bash
curl http://localhost:8080/api/v1/node/1
```

Возвращает узел, его дополнительную информацию и список портов.

### Ports

```bash
curl http://localhost:8080/api/v1/port/1
```

Возвращает порты узла.

### Log meta

```bash
curl http://localhost:8080/api/v1/log/1
```

Возвращает статус, количество узлов/портов, дату загрузки, время парсинга и ошибку, если файл был отклонен.

## Схема БД

Минимальные таблицы:

- `logs` - мета-информация о загрузке и статусе парсинга;
- `nodes` - узлы топологии;
- `ports` - порты узлов;
- `nodes_info` - дополнительная информация по узлам;
- `schema_migrations` - служебная таблица примененных миграций.

Связи:

- `nodes.log_id -> logs.id`;
- `ports.log_id -> logs.id`;
- `ports.node_id -> nodes.id`;
- `nodes_info.node_id -> nodes.id`.

## Идеи для связей топологии

Сейчас API группирует узлы по типам и привязывает порты к узлам. В реальном `ibdiagnet`-выводе связи между портами можно достраивать по дополнительным источникам:

- LLDP/CDP-соседи, если они есть в логе;
- таблицы forwarding database и MAC-адреса на портах;
- ARP/ND-таблицы для связи IP, MAC и портов;
- LID/GUID-соответствия InfiniBand;
- VLAN/PKey и признаки uplink/downlink;
- совпадения `PortGUID` и соседних записей диагностики.

## Проверка локально

```bash
gofmt -w ./cmd ./internal
go test ./...
go vet ./...
```

Также можно использовать `Makefile`:

```bash
make fmt
make test
make lint
make check
```

## Code style и тесты

Код форматируется стандартным `gofmt`. В качестве базовой lint-проверки используется `go vet`.

Unit-тесты находятся в `internal/parser/parser_test.go` и проверяют:

- успешный парсинг директории с несколькими файлами;
- ошибку на битом CSV без закрывающей секции;
- запрет чтения файлов за пределами `data/`;
- успешный парсинг `.zip`-архива;
- создание `unknown`-узла, если порт ссылается на неизвестный `NodeGUID`.

Postman-коллекция лежит в `postman/log-parser.postman_collection.json`.
