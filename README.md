# mops_iot

Учебный IoT-проект на Go. [Задание](docs/task.md) · [Модель](docs/domain-model.md) · [Архитектура](docs/architecture.md) · [Стек](docs/stack.md)

Итоговый отчёт — [Word](docs/report.docx) и [Markdown](docs/report.md).

## Что работает

Data Simulator генерирует показания и отправляет их по HTTP. IoT Controller принимает пакеты и сохраняет их в MongoDB. Rule Engine получает [события телеметрии](docs/contracts.md) через RabbitMQ и сохраняет состояние проверок, отложенные пакеты и оповещения. [Мониторинг](docs/monitoring.md) доступен через профиль `metrics`.

## Демонстрация

Из корня в PowerShell 7.4+ выполните `./demo.ps1`. Для запуска с Grafana и Kibana используйте `./demo.ps1 -Full`. Каждый запуск получает свою базу и порты. Скрипт проверяет 924 пакета, 21 мгновенное оповещение и две серии. [План показа, фильтры Compass и остановка](docs/demo.md).

## Быстрый старт

Для запуска IoT Controller, Rule Engine и инфраструктуры из корня репозитория нужен Docker Compose.

```sh
docker compose up -d --build --wait
docker compose ps
docker compose logs rule-engine
```

Флаг `--wait` дожидается проверок готовности. [Контроллер](http://127.0.0.1:8080/readyz) проверяет соединение с MongoDB, а [обработчик](http://127.0.0.1:8082/readyz) дополнительно ждёт активной подписки RabbitMQ. При недоступности зависимости `/readyz` возвращает 503. Проверка `/healthz` сообщает только о работе HTTP-сервера. Контроллер принимает данные и при отключённом брокере. Остановка через `docker compose down` сохраняет именованные тома с данными.

| Компонент | Как подключиться с компьютера |
| --- | --- |
| MongoDB Compass | `mongodb://127.0.0.1:27017/mops?replicaSet=rs0&directConnection=true` |
| [RabbitMQ Management](http://127.0.0.1:15672) | Пользователь `mops`, пароль `mops-local`, AMQP на порту 5672 |

Это локальное учебное окружение. Порты привязаны к 127.0.0.1. MongoDB работает без авторизации в одноузловом replica set, RabbitMQ использует общие демонстрационные реквизиты. Состав правил задаёт [rules.toml](deploy/rules.toml). Значение `required = 1` означает мгновенное правило. Rule Engine сохраняет параметры правил в `rule_catalog`. Порядок записей TOML можно менять. Для другого набора правил используйте отдельный проект Compose с чистой базой и потоком с первого номера.

При обновлении старого стенда с прогрессом или буфером без `rule_catalog` сначала сверьте `deploy/rules.toml` с исходной версией. Только если условия совпадают, при работающих MongoDB и RabbitMQ запустите `docker compose run --rm --no-deps rule-engine -adopt-legacy-rules`. После `consumer ready` остановите разовый процесс через Ctrl+C и запустите штатный сервис. Флаг не перезаписывает существующий каталог.

## Мониторинг

```sh
docker compose --profile metrics up -d --build --wait
```

Откройте [Поток телеметрии](http://127.0.0.1:3000/d/mops-overview/) или [Очереди и ошибки](http://127.0.0.1:3000/d/mops-reliability/). Локальный вход Grafana — `admin` / `mops-local`. Источник PostgreSQL и обе панели загружаются автоматически. Для демонстрации запустите [симулятор](#data-simulator). Он добавит 6 000 пакетов в текущую базу. [Описание метрик и проверка](docs/monitoring.md).

## Централизованные журналы

```sh
docker compose --profile metrics --profile logs up -d --build
docker compose --profile logs wait kibana-init
```

Откройте дашборды [Путь пакета](http://127.0.0.1:5601/app/dashboards#/view/mops-flow), [Ошибки и повторы](http://127.0.0.1:5601/app/dashboards#/view/mops-errors) или [Срабатывания правил](http://127.0.0.1:5601/app/dashboards#/view/mops-rules). В [Kibana Discover](http://127.0.0.1:5601/app/discover) откройте событие и отфильтруйте записи по полю `packetId`, чтобы увидеть путь пакета от симулятора до Rule Engine. [Формат записей, примеры поиска и сквозной тест](docs/logging.md).

## Приём телеметрии

После запуска [контроллера](http://127.0.0.1:8080/healthz) отправьте пакет из PowerShell.

```powershell
$packet = @{
    packetId = [guid]::NewGuid().ToString()
    deviceId = '42'
    measuredAt = [datetime]::UtcNow.ToString('o')
    measurements = @{ A = 6 }
} | ConvertTo-Json
Invoke-RestMethod -Method Post -Uri http://127.0.0.1:8080/v1/telemetry -ContentType application/json -Body $packet
```

Для нового пакета контроллер возвращает 201 и номер в потоке устройства. Повторите только последнюю строку, чтобы получить 200 и тот же номер. Изменение показаний с тем же идентификатором даст 409. В Compass найдите пакет и оповещения по `packetId`.

Одна транзакция обновляет `device_streams` и добавляет документы в `packets` и `outbox`. Пока брокер или маршрут недоступен, HTTP-приём продолжается. Контроллер отправляет событие в `telemetry` с ключом `telemetry.accepted.v1` и удаляет задание из `outbox` только после подтверждения публикации и маршрутизации. После сбоя между подтверждением и удалением возможна повторная доставка.

Основная очередь — `rules.telemetry.v1`. Сообщения, нарушающие схему, попадают в `rules.telemetry.v1.rejected`. При ошибке записи потребитель закрывает канал без подтверждения, затем повторно подключается. В базе `mops` проверяйте `rule_evaluations`, `pending_packets` и `alerts`.

## Data Simulator

Обычный запуск Compose оставляет симулятор выключенным. Чтобы отправить 60 показаний от каждого из 100 устройств в текущую базу, запустите после старта основных сервисов следующую команду.

```sh
docker compose --profile simulation up --build --no-deps data-simulator
```

Для другого профиля нагрузки передайте параметры в разовый контейнер. Пример ниже создаст 10 устройств с частотой 2 Гц на устройство и отправит по 30 случайных показаний.

```sh
docker compose run --rm --no-deps data-simulator -devices 10 -hz 2 -samples 30 -mode random
```

| Параметр | Поведение |
| --- | --- |
| `-devices`, `-hz` | Количество устройств и частота на каждое. По умолчанию 100 и 1 Гц. Идентификаторы устройств начинаются с 1. |
| `-samples` | Число пакетов на устройство. По умолчанию 60. Ноль включает непрерывную отправку до остановки. |
| `-mode` | `random` выбирает целое значение A от 0 до 10. `demo` повторяет [22 показания](docs/scenarios.md). По умолчанию CLI использует random, профиль Compose использует demo. |
| `-parallel`, `-timeout`, `-retries` | До 32 запросов одновременно, 12 секунд на попытку и до четырёх повторов. |
| `-url` | Полный URL приёма телеметрии. Имеет приоритет над `TELEMETRY_URL`. Локально используется `http://127.0.0.1:8080/v1/telemetry`. |

У каждого устройства своё расписание. Начало отправки распределено по первому периоду. При задержке устройство завершает отправку предыдущего пакета и затем догоняет расписание. Повтор сохраняет `packetId`, время и значение. При постоянной ошибке или исчерпании попыток симулятор учитывает отказ, продолжает работу и по завершении конечной серии возвращает ненулевой код.

Итоговая JSON-сводка содержит число пакетов, повторов и ошибок, скорость и задержки получения подтверждения HTTP. Повторный запуск создаёт новые идентификаторы пакетов, но продолжает историю тех же устройств в MongoDB. Для сравнимых измерений используйте [изолированный нагрузочный тест и отчёт](docs/load-test.md). [Комплексный тест с Grafana и Kibana](docs/load-stack.md) проверяет все 6 000 пакетов и измеряет задержку до Rule Engine.

## Разработка на Go 1.27

Для запуска обоих сервисов на хосте остановите их контейнеры командой `docker compose stop rule-engine iot-controller` и поднимите зависимости через `docker compose up -d --wait mongo rabbitmq`. Локальные адреса заданы по умолчанию. Настройки можно переопределить через `MONGO_URI`, `MONGO_DATABASE`, `AMQP_URL`. Rule Engine принимает флаг `-rules`.

```sh
go version
go vet -tags integration ./...
go test -count=1 ./...
go build ./services/...
```

[GitHub Actions](.github/workflows/checks.yml) при push и pull request проверяет форматирование, зависимости, три конфигурации Compose, сборку, `go vet`, гонки, интеграцию и два сквозных сценария. Для локального запуска детектора гонок нужны cgo и совместимый компилятор C. Можно выполнить `go test -race -count=1 ./...` в Linux либо из PowerShell через Docker.

```powershell
docker run --rm --mount "type=bind,source=$($PWD.Path),target=/src,readonly" -w /src golang:1.27.5 go test -mod=readonly -race -count=1 ./...
```

При работающих MongoDB и RabbitMQ запустите интеграционный тест с настройками Compose по умолчанию. Тест создаёт и удаляет собственную базу и виртуальный хост. Проверяет повторы, восстановление из буфера после перезапуска потребителя, обработку ошибочного события и откат транзакции.

```sh
go test -tags integration -count=1 -v ./services/rule-engine/internal/adapters/inbound/rabbitmq
```

Сквозной тест требует работающего Docker с Compose 2.24.4 или новее. Тест создаёт отдельный проект со случайным локальным HTTP-портом и удаляет свои контейнеры и тома при завершении. Проверяются откат при отказе outbox, конкурентные повторы, приём без брокера, отсутствие маршрута, перезапуск контроллера и результаты двух правил.

```sh
go test -tags integration -timeout 6m -count=1 -run '^TestControllerToRules$' -v ./tests/e2e
```

Запустите нужные команды в отдельных терминалах. Адрес можно изменить флагом `-listen 127.0.0.1:9090` после пути программы. Для остановки нажмите Ctrl+C.

| Сервис | Команда | Проверка |
| --- | --- | --- |
| IoT Controller | `go run ./services/iot-controller/cmd/controller` | [localhost:8080](http://127.0.0.1:8080/healthz) |
| Data Simulator | `go run ./services/data-simulator/cmd/simulator` | [localhost:8081](http://127.0.0.1:8081/healthz) |
| Rule Engine | `go run ./services/rule-engine/cmd/engine` | [localhost:8082](http://127.0.0.1:8082/healthz) |

Ожидаемый ответ контроллера — `{"service":"iot-controller","status":"ok"}`.

Для проверки срабатываний выполните `go test -v ./services/rule-engine/internal/...`. На 22 пакетах ожидаются 21 мгновенное срабатывание и два срабатывания за серию (№ 10 и 22).

## Rule Engine

[EvaluatePacket](services/rule-engine/internal/application/engine.go) принимает проверенное показание. Состояние и оповещение сохраняются вместе для каждой пары «правило и устройство». При повторной доставке уже завершённые проверки пропускаются. Если отсутствует предыдущий номер, пакет попадает в буфер. После устранения пропуска обработчик разбирает буфер по порядку. Для явного повтора отложенной работы есть `ResumePending`.

В [тестах](services/rule-engine/internal/application/engine_test.go) один экземпляр `memory.Store` реализует [три порта](services/rule-engine/internal/application/ports.go). Его можно передать в `application.NewEngine(store, store, store)`. Результат `Completed` означает завершение проверок, `Deferred` — ожидание пропущенного номера. При ошибке требуется повторная доставка. [Хранилище в памяти](services/rule-engine/internal/adapters/outbound/memory/store.go) теряет данные при завершении процесса. Рабочий потребитель использует MongoDB и подтверждает доставку после сохранения результата или отложенного пакета.

## Границы кода

В `internal/health` находятся проверки процесса и готовности, в `internal/env` — чтение настроек окружения. Каждый сервис собирается из своего `cmd`. Предметные пакеты размещаются в `internal` соответствующего сервиса. Схема событий включается в бинарный файл при сборке. Зависимости зафиксированы в `go.mod` и `go.sum`.
