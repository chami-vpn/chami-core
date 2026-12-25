# Участие в разработке ChaMi Core

Для обсуждения ошибки или предложения используйте [Issues](https://github.com/chami-vpn/chami-core/issues/new/choose). О возможных уязвимостях сообщайте [конфиденциально](SECURITY.md). Соблюдайте [правила сообщества](CODE_OF_CONDUCT.md).

## Подготовка изменений

1. Создайте ветку от актуального `main`. Для одной задачи подготовьте один pull request.
2. Опишите сценарий и добавьте тест, который воспроизводит ошибку до исправления. Используйте локальные серверы и вымышленные данные.
3. Сохраните путь импорта `github.com/xtls/xray-core`. При переносе патча из Xray-core укажите исходный коммит и сохраните авторство.
4. Отформатируйте изменённые файлы с помощью `gofmt`. Если меняется поведение, обновите документацию.

## Проверка

Для детектора гонок нужны поддерживаемая платформа, компилятор C и доступ к локальным сокетам. Запускайте команды в каталоге ядра с версией Go из [go.mod](go.mod).

### Транспорты и маршрутизация

```sh
go mod download
go mod verify
go test -mod=readonly -race -count=1 ./transport/internet/splithttp \
  ./transport/internet/grpc/... ./proxy/vless/outbound ./proxy/tun \
  ./proxy/hysteria ./transport/internet/hysteria ./transport/internet/reality \
  ./transport/internet/raw ./transport/internet/tls ./common/signal ./common/http2
```

### Кэш DNS и совместимость профилей

Эта выборка проверяет частичный сбой A/AAAA, срок хранения отрицательных ответов, повторный поиск адреса и преобразование вложенных настроек.

```sh
go test -mod=readonly -race -count=1 \
  -run '^Test(PartialDNSFailure|NegativeCache|ChaMiOutboundCompatibility|ChaMiInvalidNestedOutbound)' \
  ./app/dns ./infra/conf
```

### Проверка в приложении

Если приложение уже импортирует Xray-core, для проверки соседнего каталога с ядром можно использовать отдельный файл модуля. В чистой тестовой копии приложения на Linux или macOS выполните следующие команды.

```sh
cp go.mod local.mod
cp go.sum local.sum
go mod edit -modfile=local.mod -replace=github.com/xtls/xray-core=../chami-core
go list -modfile=local.mod -m github.com/xtls/xray-core
```

Передавайте `-modfile=local.mod` также в `go build` и `go test`. Не добавляйте `local.mod` и `local.sum` в коммит.

### Результаты

Проверьте также пакеты, которых касается изменение. Для сетевых исправлений сравните подключение, передачу данных, остановку и повторное подключение. При изменении маршрутизации проверьте несколько назначений через один UDP-сокет.

В pull request укажите проверенные ОС, архитектуры и ограничения. Отдельно отметьте кросс-сборку, запуск на эмуляторе и проверку на устройстве.

## Автоматические проверки

[ChaMi Core CI](.github/workflows/core-ci.yml) запускается при отправке коммитов в `main` и для pull request в эту ветку. Восемь заданий проверяют сборку для Windows, macOS и Linux на двух архитектурах и запускают выбранные тесты с `-race` на Linux и macOS.

В [истории запусков для main](https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush) найдите свой коммит по SHA. При следующем пуше GitHub отменяет незавершённую проверку той же ветки и начинает новую.

Не публикуйте реальные конфигурации, секреты, переписку и необработанные журналы.
