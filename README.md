# mops_iot

Учебный IoT-проект на Go. [Задание](docs/task.md) · [Модель](docs/domain-model.md) · [Архитектура](docs/architecture.md) · [Стек](docs/stack.md)

## Что работает

Rule Engine получает [события телеметрии](docs/contracts.md) через RabbitMQ и сохраняет состояние проверок, отложенные пакеты и оповещения в MongoDB. У симулятора и контроллера пока реализована только проверка процесса. Генерация, приём телеметрии по HTTP и мониторинг остаются в плане.

## Быстрый старт

Для запуска Rule Engine и инфраструктуры из корня репозитория нужен Docker Compose.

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

Опубликуйте в обменник `telemetry` событие `TelemetryAccepted.v1` с ключом `telemetry.accepted.v1`. Начинайте с `sequence = 1` для нового устройства. Пример из [контракта](docs/contracts.md) имеет номер 10 и будет ждать пакеты 1–9. Номера должны помещаться в положительный BSON int64.

Основная очередь — `rules.telemetry.v1`. Сообщения, нарушающие схему, попадают в `rules.telemetry.v1.rejected`. При ошибке записи потребитель закрывает канал без подтверждения, затем повторно подключается. В базе `mops` проверяйте `rule_evaluations`, `pending_packets` и `alerts`.

## Разработка на Go 1.27

Для запуска Rule Engine на хосте вместо контейнера поднимите только зависимости командой `docker compose up -d --wait mongo rabbitmq`. Если уже запущен контейнер обработчика, сначала выполните `docker compose stop rule-engine`. Локальные адреса заданы по умолчанию. Настройки можно переопределить через `MONGO_URI`, `MONGO_DATABASE`, `AMQP_URL` и флаг `-rules`.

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
