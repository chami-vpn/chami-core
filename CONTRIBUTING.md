# Участие в разработке ChaMi Core

Для обсуждения ошибки или предложения используйте [Issues](https://github.com/chami-vpn/chami-core/issues/new/choose). О возможных уязвимостях сообщайте [конфиденциально](SECURITY.md). Соблюдайте [правила сообщества](CODE_OF_CONDUCT.md).

## Подготовка изменений

1. Создайте ветку от актуального `main`. Для одной задачи подготовьте один pull request.
2. Опишите сценарий и добавьте тест, который воспроизводит ошибку до исправления. Используйте локальные серверы и вымышленные данные.
3. Сохраните путь импорта `github.com/xtls/xray-core`. При переносе патча из Xray-core укажите исходный коммит и сохраните авторство.
4. Отформатируйте изменённые файлы с помощью `gofmt`. Если меняется поведение, обновите документацию.

## Обновление базы Xray

1. Сверьте [последний стабильный выпуск Xray](https://github.com/XTLS/Xray-core/releases/latest) и его тег в репозитории XTLS. Пропустите черновики и предварительные выпуски. Зафиксируйте полный идентификатор коммита, на который указывает тег. У двух репозиториев могут быть теги с одинаковым именем и разным содержимым.
2. Начните отдельную локальную ветку от проверенного коммита релиза. Сначала запустите контрольные сценарии на чистом Xray.
3. Проверьте прежние изменения по одному. Если новый релиз уже проходит тот же тест, исключите дублирующий патч. У каждого оставшегося отличия укажите сценарий или зависимость сборки. Оформление и CI держите отдельным коммитом.
4. На итоговой ветке повторите проверку форматов профилей, сборку клиентской библиотеки, `go vet` и тесты с `-race`. Проверьте передачу данных, смену сервера, остановку и повторное подключение. Для UDP проверьте разные назначения с одного сокета в обоих порядках. При сравнении маршрутов отделяйте намеренный прямой трафик от трафика, который должен идти через прокси.
5. Сравните итоговое дерево с официальным тегом и предыдущим выпуском форка. Опишите отличия, границы проверок и несовместимости до публикации. Сохраните историю опубликованных веток и тегов.

### Имена выпусков

Номер версии совпадает с номером стабильного выпуска Xray. Используйте заголовок `Chami-core vYY.M.D` и тег `core-vYY.M.D`. Для Xray `v26.12.22` это `Chami-core v26.12.22` и `core-v26.12.22`. Префикс `core-` позволяет Go разрешить тег в псевдоверсию без смены пути импорта.

Сверьте тег с коммитом, прошедшим CI. Проверьте обе версии README, запись в CHANGELOG, загрузку исходников и разрешение тега в Go. Опубликованные теги сохраняйте на прежних коммитах, чтобы существующие проекты могли воспроизвести сборку.

## Проверка

Для детектора гонок нужны поддерживаемая платформа, компилятор C и доступ к локальным сокетам. Запускайте команды в каталоге ядра с версией Go из [go.mod](go.mod).

### Транспорты, прокси, маршрутизация и ядро

```sh
go mod download
go mod verify
go vet -mod=readonly ./common/buf ./common/geodata ./common/net ./common/net/cnc ./common/retry ./common/session ./common/signal ./common/signal/pubsub ./common/task \
  ./common/http2 ./common/log ./common/platform/filesystem ./core ./core/runtime \
  ./app/proxyman/outbound ./app/dispatcher ./app/dns ./app/dns/localdns ./app/log ./app/router ./infra/conf ./infra/conf/serial \
  ./proxy ./proxy/http ./proxy/freedom ./proxy/hysteria ./proxy/masque ./proxy/tun ./proxy/vless/outbound \
  ./transport/internet ./transport/internet/grpc/... ./transport/internet/hysteria \
  ./transport/internet/kcp ./transport/internet/raw ./transport/internet/reality \
  ./transport/internet/splithttp ./transport/internet/tls ./transport/internet/xdrive
go test -mod=readonly -race -count=1 ./common/buf ./common/net ./common/net/cnc ./common/retry ./common/signal ./common/signal/pubsub ./common/task \
  ./common/http2 ./common/log ./common/platform/filesystem ./core ./core/runtime \
  ./app/proxyman/outbound ./app/dispatcher ./app/dns/localdns ./app/log \
  ./proxy ./proxy/http ./proxy/shadowsocks ./proxy/freedom ./proxy/tun ./proxy/hysteria ./proxy/masque ./proxy/vless/outbound \
  ./transport/internet ./transport/internet/grpc/... ./transport/internet/hysteria ./transport/internet/kcp \
  ./transport/internet/reality ./transport/internet/raw ./transport/internet/splithttp \
  ./transport/internet/xdrive
go test -mod=readonly -race -count=1 -skip '^TestECHDial$' ./transport/internet/tls
go test -mod=readonly -race -count=1 -skip '^TestChinaSites$' ./app/router
```

### Кэш DNS и совместимость профилей

Эта выборка проверяет частичный сбой A/AAAA, срок хранения отрицательных ответов и ошибок, отмену запросов, обрезанные ответы, преобразование вложенных настроек и валидацию геоданных.

```sh
go test -mod=readonly -race -count=1 \
  -run '^Test(PartialDNSFailure|NegativeCache|QueryWaiters|TCPLastWaiterClosesSocket|TCPTruncatedReplyRejected|SERVFAIL|SharedQuery|QUICCoalescedDialSharesUpstreamError|DoHOversizedResponseRejected|LocalDNSClientDefaultTimeout|CacheControllerClose|ClassicNameServerClose|QUICInterfaceGen|TCPDispatchCanceled|DoHDialCanceled)' \
  ./app/dns
go test -mod=readonly -race -count=1 ./infra/conf ./infra/conf/serial
go test -mod=readonly -race -count=1 -run '^TestValidate' ./common/geodata
```

### Сквозные проверки

Сценарии HTTP, gRPC, VLESS Vision и Shadowsocks UDP запускают клиент и сервер в отдельных процессах. Установите `GOFLAGS` для дочерних сборок. В [CI](.github/workflows/core-ci.yml) дополнительно проверяются отчёты детектора гонок из обоих процессов.

```sh
GOFLAGS="-race -mod=readonly" go test -count=2 -timeout=3m \
  -run '^Test(HttpBasicAuth|HTTPConnectMethod|GRPC(MultiMode)?|VlessXtlsVision(Reality)?|ShadowsocksAES128GCMUDP)$' ./testing/scenarios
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

[ChaMi Core CI](.github/workflows/core-ci.yml) запускается при отправке коммитов в `main` и для pull request в эту ветку. Девять заданий проверяют кросс-сборку для Windows, macOS, Linux (`amd64`/`arm64`), FreeBSD (`amd64`) и Android (`arm64`), а также запускают нативный и кросс-платформенный `go vet` и пакетные/сквозные тесты с `-race` на Linux.

В [истории запусков для main](https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush) найдите свой коммит по SHA. При следующем пуше GitHub отменяет незавершённую проверку той же ветки и начинает новую.

Не публикуйте реальные конфигурации, секреты, переписку и необработанные журналы.
