# mops_iot

Учебный IoT-проект на Go. [Задание](docs/task.md) · [Модель](docs/domain-model.md) · [Архитектура](docs/architecture.md) · [Стек](docs/stack.md)

## Что работает

IoT Controller принимает пакеты по HTTP и сохраняет их в MongoDB. Rule Engine получает [события телеметрии](docs/contracts.md) через RabbitMQ и сохраняет состояние проверок, отложенные пакеты и оповещения. У симулятора пока реализована только проверка процесса. Генерация и мониторинг остаются в плане.

## Быстрый старт

Для запуска IoT Controller, Rule Engine и инфраструктуры из корня репозитория нужен Docker Compose.

```sh
docker compose up -d --build --wait
docker compose ps
docker compose logs rule-engine
```

Дождитесь сообщения `consumer ready`. [Проверка процесса](http://127.0.0.1:8082/healthz) сама по себе не подтверждает соединение с брокером. Остановка через `docker compose down` сохраняет именованные тома с данными.

| Компонент | Как подключиться с компьютера |
| --- | --- |
| MongoDB Compass | `mongodb://127.0.0.1:27017/mops?replicaSet=rs0&directConnection=true` |
| [RabbitMQ Management](http://127.0.0.1:15672) | Пользователь `mops`, пароль `mops-local`, AMQP на порту 5672 |

Это локальное учебное окружение. Порты привязаны к 127.0.0.1. MongoDB работает без авторизации в одноузловом replica set, RabbitMQ использует общие демонстрационные реквизиты. Состав правил задаёт [rules.toml](deploy/rules.toml). Значение `required = 1` означает мгновенное правило. Для нового условия используйте новый идентификатор и отдельный поток с первого номера.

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

## Разработка на Go 1.27

Для запуска обоих сервисов на хосте остановите их контейнеры командой `docker compose stop rule-engine iot-controller` и поднимите зависимости через `docker compose up -d --wait mongo rabbitmq`. Локальные адреса заданы по умолчанию. Настройки можно переопределить через `MONGO_URI`, `MONGO_DATABASE`, `AMQP_URL`. Rule Engine принимает флаг `-rules`.

```sh
go version
go vet ./...
go test ./...
go build ./services/...
```

При работающих MongoDB и RabbitMQ запустите интеграционный тест с настройками Compose по умолчанию. Тест создаёт и удаляет собственную базу и виртуальный хост. Проверяет повторы, восстановление из буфера после перезапуска потребителя, обработку ошибочного события и откат транзакции.

```sh
go test -tags integration -count=1 -v ./services/rule-engine/internal/adapters/inbound/rabbitmq
```

Сквозной тест требует работающего Docker с Compose 2.24.4 или новее. Тест создаёт отдельный проект со случайным локальным HTTP-портом и удаляет свои контейнеры и тома при завершении. Проверяются откат при отказе outbox, конкурентные повторы, приём без брокера, отсутствие маршрута, перезапуск контроллера и результаты двух правил.

```sh
go test -tags integration -timeout 6m -count=1 -v ./tests/e2e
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

В [тестах](services/rule-engine/internal/application/engine_test.go) один экземпляр `memory.Store` реализует [три порта](services/rule-engine/internal/application/ports.go). Его можно передать в `application.NewEngine(store, store, store)`. Результат `Completed` означает завершение проверок, `Deferred` — ожидание пропущенного номера. При ошибке требуется повторная доставка. [Хранилище в памяти](services/rule-engine/internal/adapters/outbound/memory/store.go) теряет данные при завершении процесса. Для подтверждения сообщений брокеру потребуется устойчивое хранилище.

## Границы кода

В `internal/health` находится общая проверка процесса. Каждый сервис собирается из своего `cmd`. Предметные пакеты размещаются в `internal` соответствующего сервиса. Схема событий включается в бинарный файл при сборке. Зависимости зафиксированы в `go.mod` и `go.sum`.
