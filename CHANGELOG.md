# История версий ChaMi Core

[26.12.28](#chami-core-v261228--28-декабря-2026) · [26.12.22](#chami-core-v261222--28-декабря-2026) · [1.2.4](#124--26-декабря-2026) · [1.2.3](#123--26-декабря-2026) · [1.2.2](#122--26-декабря-2026) · [1.2.1](#121--26-декабря-2026) · [1.2.0](#120--26-декабря-2026) · [1.1.1](#111--18-декабря-2026) · [1.0.1](#101--16-декабря-2026) · [1.0.0](#100--15-декабря-2026)

## [ChaMi Core v26.12.28](https://github.com/chami-vpn/chami-core/releases/tag/v26.12.28) · 28 декабря 2026

[ChaMi Core `2e29d58f`](https://github.com/chami-vpn/chami-core/tree/2e29d58f77ae1af03e0ec79947baaadd9ee14073) включает [четыре исправления Xray-core](https://github.com/XTLS/Xray-core/compare/567dbc26c253677025992068fdbb42521bb3b0c9...cfae0322b45a1b31e774499cd3acfdd1a45d5978) после предыдущего выпуска. Основное изменение для клиентов касается завершения UDP-потоков в VLESS Vision.

[Сравнить с v26.12.22](https://github.com/chami-vpn/chami-core/compare/v26.12.22...v26.12.28) · [Проверки выпуска](https://github.com/chami-vpn/chami-core/actions/runs/52252466987) · [Сборка](README.md#сборка) · [English](README.en.md#quick-start)

### Что изменилось

- **[VLESS Vision и UDP](https://github.com/XTLS/Xray-core/pull/7787).** При блокировке UDP на порту 443 чтение могло оставаться в ожидании до полной остановки стека. Теперь `TimeoutWrapperReader` и `EndpointOverrideReader` передают прерывание и закрытие вложенному потоку, в том числе если он поддерживает только `Close`. Сохранено пробуждение ожидающего читателя в ChaMi. Добавлен тест для обоих способов остановки.
- **[Прозрачное проксирование](https://github.com/XTLS/Xray-core/pull/7783).** Если система возвращает локальный адрес самого сокета как исходное назначение, ядро игнорирует это совпадение. Dokodemo-door сохраняет имя из TLS (SNI) в контексте соединения. Если исходный адрес известен, он сохраняет приоритет.
- **[Сервер Hysteria2](https://github.com/XTLS/Xray-core/pull/7797).** При удалении пользователя через API сервер закрывает связанные с ним QUIC-соединения. Сеансы других пользователей продолжают работать. Логика переподключения клиента в этом выпуске не менялась.
- **[XDrive и S3](https://github.com/XTLS/Xray-core/pull/7768).** Если хранилище не перечисляет пустые каталоги входящего и исходящего трафика, удаление сеанса могло завершиться ошибкой. При ответах `412` или `409 DirectoryNotEmpty` ядро удаляет пропущенные каталоги и повторяет удаление сеанса. Другие ошибки возвращаются вызывающему коду.

### Обновление

Тег форка — `v26.12.28`. Команда `version` сохраняет обозначение базового Xray — `Xray 26.12.22`. Изменений формата конфигурации и пути импорта Go нет. Для подключения из Go закрепите [коммит выпуска](README.md#быстрый-старт) `2e29d58f77ae`.

## [ChaMi Core v26.12.22](https://github.com/chami-vpn/chami-core/releases/tag/v26.12.22) · 28 декабря 2026

Выпуск [`229a2fe2`](https://github.com/chami-vpn/chami-core/commit/229a2fe291ee87a0791841ac8d76fbb5e473e53f) основан на [Xray-core v26.12.22](https://github.com/XTLS/Xray-core/releases/tag/v26.12.22) и включает [шесть последующих изменений XTLS](https://github.com/XTLS/Xray-core/compare/v26.12.22...567dbc26c253677025992068fdbb42521bb3b0c9). Номер версии ChaMi Core теперь совпадает с версией Xray в исходниках.

[Сравнить с 1.2.4](https://github.com/chami-vpn/chami-core/compare/v1.2.4...v26.12.22) · [Сборка](README.md#сборка) · [English](README.en.md#quick-start) · [Проверки выпуска](https://github.com/chami-vpn/chami-core/actions/runs/52241124679)

### Подключения и маршрутизация

- **XHTTP.** При выборе Firefox или Safari параметры HTTP/2 и стандартный `User-Agent` соответствуют выбранному профилю. Явно заданный заголовок сохраняется. Упрощён учёт соединений XMUX.
- **Маршрутизация.** Правила принимают поле `userLevel`. В TUN прямые UDP-потоки по разным правилам остаются разделёнными, даже если правила указывают на один выход.
- **mKCP.** Исправлен преждевременный тайм-аут, когда отметка входящего пакета оказывалась новее времени, зафиксированного в начале проверки. Порог тайм-аута сохранён.
- **Hysteria2.** Упрощено освобождение буферов UDP. Добавлен тест обработки первой датаграммы.
- **gRPC.** Сервер использует штатный обработчик Xray. На клиенте сохранена синхронизация отправки и закрытия потока.

### Конфигурация и совместимость

- Загрузчик YAML проверяет, что файл содержит один документ. При загрузке конфигураций из каталога вложенные папки пропускаются.
- При пустом поле `ip` входящий SOCKS больше не завершается аварийно во время `UDP ASSOCIATE`.
- Для инициализации системного DNS и проверки схемы абсолютного URL в HTTP-прокси используются исправления Xray. Дублирующие патчи удалены.
- Упрощены проверки портов, учётных записей Shadowsocks и цепочек `dialerProxy`. Ограничение в восемь переходов сохранено. Упрощена обработка отмены вебхуков и тайм-аутов MASQUE.
- В CI добавлены проверки HTTP-прокси и обоих режимов gRPC с детектором гонок.

### Go API

Подключите [коммит 229a2fe2](https://github.com/chami-vpn/chami-core/commit/229a2fe291ee87a0791841ac8d76fbb5e473e53f) через `go mod edit`. Go подберёт псевдоверсию для `go.mod` и сохранит исходный путь импорта `github.com/xtls/xray-core`.

| Изменение | Как обновить код |
| --- | --- |
| `Router.PickRoute` принимает `*router.Context` и возвращает `(*router.Route, error)` | Создайте контекст через `router.ContextFromSession`. После проверки ошибки читайте `OutboundTag` и `RuleTag` из результата. |
| Удалён `dns.NewLocalDNSClient` | Для системного DNS используйте `dns.New` с пустым списком серверов. |
| Удалены `encoding.NewServerHunkConn` и `encoding.NewServerMultiHunkConn` | Используйте `NewHunkConn` или `NewMultiHunkConn`. Они возвращают соединение без отдельной функции завершения. |

## [1.2.4](https://github.com/chami-vpn/chami-core/releases/tag/v1.2.4) · 26 декабря 2026

**ChaMi Core 1.2.4** — комплексное усиление безопасности парсера конфигураций, устранение скрытых гонок и утечек буферов в транспортах, TUN, DNS и рантайме поверх Xray-core `v26.12.22` (`cb0b20ee851d7fd68a903756b0c6ae3cd6486349`).

[Все изменения с 1.2.3](https://github.com/chami-vpn/chami-core/compare/v1.2.3...v1.2.4) · [Инструкция по сборке](https://github.com/chami-vpn/chami-core/blob/v1.2.4/README.md) · [English](https://github.com/chami-vpn/chami-core/blob/v1.2.4/README.en.md)

### Что изменилось

- **Защита парсера конфигураций и валидации (`infra/conf/`, `common/net/port.go`, `common/geodata/`, `common/platform/filesystem/file.go`, `app/router/config.go`).** Устранены nil-pointer паники в парсерах DNS/FakeDNS/REALITY (`url.Parse(SpiderX)`)/Freedom/Router/WireGuard/серверных протоколов, `regexp.MustCompile` в атрибутах маршрутизации и паника `KCPConfig.Build()` без blank-import `core`. Закрыты DoS-векторы: бесконечный цикл и OOM в `SplitHTTPConfig` (`sessionIDLength`/`sessionIDTable` с лимитом 256 Б), `uint32`-переполнение и CPU/RAM-амплификация в `PortList`/`DNSOutboundRuleConfig`, экспоненциальный обход `validateDialerProxyGraph` (переведён на `O(V+E)` 3-цветный DFS с покрытием `echSockopt` в TLS/`xdns`/`realm` и runtime-лимитом глубины `<= 8`), повторный обход `hasQuicDebug`, отрицательные диапазоны в `freedom`/`fragment`/`noise`/`firewall` и переполнение `policy.bufferSize`. Добавлены безпобочная валидация `Config.BuildWithoutEnv()` / `serial.ValidateJSONConfig()` (с откатом `c.Env` при ошибке `Build()`), реестронезависимые `geodata.ValidateIPRules()` / `ValidateDomainRules()`, защита `ReadCert` (regular file + лимит 16 МиБ), Unicode `SimpleFold` в `nested_outbound.go`, валидация CIDR `sendThrough` и запрет `port: 0` для плоских клиентов (кроме Unix-сокетов, `xdrive`, `xicmp`/`xdns`/`realm`, `udphop remotePorts` и `SrvPort`/`TxtPort`).
- **TUN, VLESS, прокси, буферы и диспетчер (`proxy/`, `common/buf/io.go`, `app/dispatcher/`, `app/router/webhook.go`).** В VLESS `testpre` синхронизация переведена на поколенческую модель под `preMu` (без потери пробуждения, с освобождением `preWaiters` сразу после захвата сокета и защитой от устаревших отказов при `testpre > 1`), а в `postRequest` корректно обрабатывается `(non-empty mb, io.EOF)`. В `proxy/tun/tun_fd.go` запись переведена на `t.raw.Control` (без дедлока при `Handler.Close()`), в `udp_fullcone.go` временные `EAGAIN`/`ENOBUFS` дропают один пакет вместо обрыва UDP-потока; исправлены гонки и блокировки в `tun_darwin.go`, `tun_windows.go` (`closeEvent` + `WaitForMultipleObjects`) и `router.WebhookNotifier`. Убран двойной `TimeoutWrapperReader` в TUN и MASQUE, а сам `TimeoutWrapperReader` получил `time.NewTimer` и `Interrupt()` с `interruptCh`. Добавлена санитизация `testseed` в Vision `XtlsPadding`, устранены утечки буферов в `masque`/`hysteria`/`freedom`, поддержан `fakedns+others` fallback в `DefaultDispatcher.shouldOverride` без поломки `content.Protocol`.
- **Транспорты и TLS (`transport/internet/`).** Hysteria2 пересобирает `*gotls.Config` на каждый `dial()` (восстановление после сбоя ECH DNS и ротации ключей); SplitHTTP HTTP/3 привязан к `clientCtx` с гарантированным закрытием `pktConn`/`quic.Transport`, а `uploadWriter.Write` освобождает остаток буферов; в mKCP исправлены утечка `buf.Buffer` в `Write`, очистка `ReceivingWorker` и порядок `SetState` в `Close()`. В `system_dialer.go` UDP-резолв переведён на отменяемый по `ctx` `LookupIPAddr`/`LookupNetIP` с учётом семейства `src`/`V6Only` и сохранением IPv6 `Zone`. Усилены `reality.go`, `tls/config.go` (лок `Certificates` и возврат ошибки pinned CA), `tls/ech.go` (детерминированный 128-битный `ECHCacheKey`, EDNS0 4096 Б, дедлайн + `AfterFunc` для `dialerProxy`), `dialer.go` (валидация SRV и `slices.Delete`), `raw/dialer.go`, `grpc/hub.go` + `encoding/` (остановка сервера при отмене контекста и ограниченный `drainSend`).
- **DNS, логирование, таймеры и CI (`app/dns/`, `common/signal/pubsub/`, `common/task/`, `common/log/`, `app/log/`, `.github/workflows/core-ci.yml`).** `NewLocalDNSClient` получил дефолтный таймаут `4000 мс` (с fallback в `Client.QueryIP`). `QUICNameServer` (`quic+local://`) переведён на `internet.DialSystem` + `quic.Transport` с отслеживанием `DialerInterfaceGeneration()` и сбросом зависших соединений; локальные DoH/TCP/UDP/DoQ очищают `session.Outbounds` от чужого `sendThrough`; удалённые TCP/DoH отменяют `dispatcher.Dispatch` при отмене запроса. В `CacheController`, `ClassicNameServer` и `pubsub.Service` исключено воскрешение таймеров после `Close()`. Переписана поколенческая машина состояний `task.Periodic`. Регистрация обработчика в `app/log` перенесена под `g.Lock()`, а в `common/log` используется `slices.Delete` и безопасное сравнение `sameValue` для не-сравнимых `Handler`. В CI включены все тесты `./infra/conf`, `./infra/conf/serial`, `./common/buf`, `./common/net`, `./common/signal/pubsub`, `./common/geodata`, кросс-платформенный `go vet` (`windows`, `darwin`, `android`, `freebsd`) и сборка `freebsd/amd64`.

## [1.2.3](https://github.com/chami-vpn/chami-core/releases/tag/v1.2.3) · 26 декабря 2026

**ChaMi Core 1.2.3** — исправление всех замечаний независимого 4-трекового повторного аудита ядра 1.2.2 поверх Xray-core `v26.12.22` (`cb0b20ee851d7fd68a903756b0c6ae3cd6486349`).

[Все изменения с 1.2.2](https://github.com/chami-vpn/chami-core/compare/v1.2.2...v1.2.3) · [Инструкция по сборке](https://github.com/chami-vpn/chami-core/blob/v1.2.3/README.md) · [English](https://github.com/chami-vpn/chami-core/blob/v1.2.3/README.en.md)

### Что изменилось

- **TUN, Freedom и контроллеры сокетов (`proxy/freedom/tun_mapping.go`, `proxy/tun/`, `transport/internet/system_dialer.go`).** В общем UDP-маппинге `readLoop()` игнорирует Windows `WSAECONNRESET`/`WSAEMSGSIZE` и при фатальной ошибке чтения немедленно удаляет мёртвую запись из карты до закрытия `closedCh` (устранено «отравление» порта до закрытия всех потоков); добавлена фильтрация пакетов чужого семейства адресов, захват `DialerInterfaceGeneration` до `DialUDP` и хранение дедлайна через `atomic.Pointer[time.Time]`. В `udp_fullcone.go` при переполнении `maxQueuedUDPBytes` вытесняются только LRU-потоки с буферизованными пакетами (здоровые потоки с пустой очередью не обрываются). Глобальный `updater` в `proxy/tun` переведён на `atomic.Pointer`, `unregisterController` вызывается строго после закрытия TUN/стека. `RegisterDialerControllerWithCleanup` изолирован от экспортируемого среза `Controllers`; `localdns` и `tun_windows.go` переведены на `HasControllers()`/`SnapshotControllers()`.
- **VLESS `testpre` и отмена хендлера (`proxy/vless/outbound/outbound.go`).** Буферизованный `preDemand` и рассылка ошибки всем ожидающим перед парковкой воркера после 5 неудачных попыток устраняют бесконечный цикл пробуждений при оффлайне; добавлена полная защита при `h.ctx == nil` и очистка `context.AfterFunc` при закрытии `multiplex`/`reverse`-носителей.
- **`common/http2`, XHTTP XMUX и TLS (`common/http2/alpn.go`, `transport/internet/splithttp/dialer.go`, `transport/internet/tls/config.go`).** В `ALPNTransport` `singleflight` заменён на счётчик ожидающих с ограниченным тайм-аутом: отмена всех ожидающих немедленно отменяет dial и закрывает первый сокет, а `CloseIdleConnections()` до первого запроса больше не выводит транспорт из строя. В XHTTP `Dial()` учёт `xmuxClient.AddRunning()` перенесён внутрь `d.mu.Lock()` до вывода старых клиентов (с гарантированным `DoneRunning()` при ошибке или панике). `getCustomCA()` проверяет `cert.ParseCertificate` перед кешированием пары.
- **DNS и жизненный цикл `core`/логгера (`app/dns/`, `common/log/`, `app/log/`, `core/xray.go`, `transport/internet/dialer.go`).** Глобальные `logHandler` и `systemDeps` переведены на LIFO-стек (закрытие вспомогательного или неинициализированного `Instance` восстанавливает активный `Instance`); `app/log.Instance.Start()` повторно регистрирует обработчик (восстановлена работа `RestartLogger`), а `InitSystemDialer` вызывается после успешного добавления всех inbound/outbound. В DNS общий контекст `fetch()` уважает `timeoutMs > 8 с` (с потолком 60 с), ошибки `SERVFAIL`/`REFUSED`/`FORMERR` больше не перезаписывают `serveStale` и не протекают при `dualStack`, коалесинг dial в DoQ делит ошибки апстрима между ожидающими, тело ответа DoH ограничено 65 535 байтами (RFC 8484), исправлена обработка отмены в `DialTLSContext` DoH и репортинг ошибок TC-retry в UDP.
- **Конфигурация, CI и документация (`infra/conf/nested_outbound.go`, `.github/workflows/core-ci.yml`).** Добавлена регистронезависимая проверка дубликатов ключей внутри объектов `root`, `servers[0]`/`vnext[0]` и `users[0]`. В CI тесты гонок перенесены на `ubuntu-latest` (сохранена кросс-сборка для `darwin/amd64`, `darwin/arm64`, Windows, Linux и `android/arm64`), добавлены `app/dns/localdns`, `app/router` (с `-skip '^TestChinaSites$'`) и `-skip '^TestECHDial$'` для `transport/internet/tls` (устранена флаки-зависимость от внешнего сети Cloudflare).

## [1.2.2](https://github.com/chami-vpn/chami-core/releases/tag/v1.2.2) · 26 декабря 2026

**ChaMi Core 1.2.2** — комплексный аудит и стабилизация всех компонентов форка поверх Xray-core `v26.12.22` (`cb0b20ee851d7fd68a903756b0c6ae3cd6486349`).

[Все изменения с 1.2.1](https://github.com/chami-vpn/chami-core/compare/v1.2.1...v1.2.2) · [Инструкция по сборке](https://github.com/chami-vpn/chami-core/blob/v1.2.2/README.md) · [English](https://github.com/chami-vpn/chami-core/blob/v1.2.2/README.en.md)

### Что изменилось

- **TUN и общий UDP-маппинг (`proxy/freedom/tun_mapping.go`, `proxy/tun/udp_fullcone.go`, `proxy/tun/tun_android.go`).** Устранён критический баг `net.FilePacketConn`, сбрасывавший `O_NONBLOCK` на общем ядерном сокете и вызывавший вечную конкуренцию `ReadFrom` между 64 потоками — маппинг переведён на единый сокет и одну горутину-демультиплексор с учётом смены интерфейса. В `udp_fullcone.go` введён попоточный лимит очереди (64 пакета), LRU-вытеснение вместо tail-drop и проверка очереди до создания потока. В `tun_android.go` добавлена валидация `fd >= 3`, `F_DUPFD_CLOEXEC` до `SetNonblock` и запрет закрытия дескриптора приложения.
- **DNS (`app/dns/`).** Ограничено время жизни общего `shared`-контекста (устранён вечный livelock доменов при пересекающихся запросах) и закрыто окно гонки `defer cancel()` в `nameserver_cached.go`. В `DoHNameServer` устранена утечка 8 КиБ буфера на каждом запросе (упаковка через `msg.Pack()`), добавлены сериализация кэша при отмене, закрытие `buf.Link` при отмене `DialTLSContext` и принудительное закрытие активных HTTP/2-соединений в `Close()`. В `QUICNameServer` устранены двойной dial с утечкой `*quic.Conn` и блокировка `Close()` на 16 с. В TCP/QUIC исправлена проверка частичного чтения (`err != nil`), поддержаны ответы > 8 КиБ; в UDP обработаны ошибки `Dispatch`/TC-retry и добавлена защита `HandleResponse`. Ответы `SERVFAIL`/`REFUSED`/`FORMERR` больше не кэшируются на `DefaultTTL`.
- **XHTTP, `common/http2`, Hysteria2, gRPC, mKCP и TLS.** В XHTTP `packet-up` добавлен учёт активных `PostPacket` при ротации XMUX, освобождение `remainder` при ошибке и отключение 3xx-редиректов; закрытие выведенных XMUX-клиентов вынесено из-под `d.mu`. В `ALPNTransport` отмены одного вызывающего больше не роняют параллельные запросы и не теряют первый сокет. В Hysteria2 `dialer.Dial` привязан к `d.ctx` (без 30-секундной блокировки `dialer.Close()`), а `c.draining` не закрывается до успешной авторизации новой сессии. В gRPC возвращены отложенное подключение (без `conn.Connect()`) и проверки отмены после лока; в mKCP возвращён быстрый выход на истёкшем дедлайне. В `tls/config.go` тикер обновления сертификатов восстанавливается после временной ошибки чтения и останавливается через `runtime.AddCleanup`.
- **VLESS, Vision, MASQUE, Freedom и жизненный цикл `core`.** В VLESS `testpre` добавлены экспоненциальный backoff, ожидание `preDemand` при оффлайне, wall-clock проверка срока жизни после сна/Doze и закрытие ретраев при `h.Close()`. В MASQUE и Freedom подключён `ExponentialBackoffContext` и `defer timer/cancel`; в `freedom.blackhole()` поддержана отмена контекста. В Vision добавлен lock-free быстрый путь после завершения TLS-инспекции, освобождение пустых буферов `XtlsUnpadding` и проверка границ `sessionIdLen`. Глобальные ссылки `InitSystemDialer`, `common/log.logHandler` и контроллеры TUN очищаются при `Close()`, в `Instance.Start()` добавлена защита от повторного запуска, а в `filesystem` — атомарный `SetFileReader` и symlink-проверка.
- **Конфигурация, CI и документация.** В `nested_outbound.go` исправлена регистронезависимая проверка дубликатов и поддержка `users: []`/`null` (HTTP/SOCKS), верхнеуровневых `headers` (HTTP) и `experiments` (VMess). CI дополнен `go vet`, всеми 26 изменёнными пакетами (включая `app/dns` и `common/http2`) и сборкой `android/arm64`. Исправлена ссылка на коммит `v26.12.22`.

## [1.2.1](https://github.com/chami-vpn/chami-core/releases/tag/v1.2.1) · 26 декабря 2026

**ChaMi Core 1.2.1** — сервисный выпуск поверх 1.2.0 (Xray-core `v26.12.22`) с исправлениями отмены запросов и утечек буферов в DNS-клиентах поверх TCP и QUIC.

[Все изменения с 1.2.0](https://github.com/chami-vpn/chami-core/compare/v1.2.0...v1.2.1) · [Инструкция по сборке](https://github.com/chami-vpn/chami-core/blob/v1.2.1/README.md) · [English](https://github.com/chami-vpn/chami-core/blob/v1.2.1/README.en.md)

### Что изменилось

- **DNS поверх TCP (`nameserver_tcp.go`).** Восстановлено немедленное закрытие сокета при отмене контекста последнего ожидающего (`context.AfterFunc`), добавлено гарантированное освобождение буферов через `defer Release()` на всех ветках ошибок и сериализована запись ответа в кэш под `cache.queryMu` с проверкой `dnsCtx.Err() == nil`. Восстановлен регрессионный тест `TestTCPLastWaiterClosesSocket`.
- **DNS поверх QUIC (`nameserver_quic.go`).** Устранена утечка `dnsReqBuf` (ранее `Release()` не вызывался вообще) и `b` на путях ошибок, добавлена отмена потока (`CancelRead`/`CancelWrite`) при отмене `dnsCtx` и сериализована публикация ответа в кэш под `cache.queryMu`.

## [1.2.0](https://github.com/chami-vpn/chami-core/releases/tag/v1.2.0) · 26 декабря 2026

**ChaMi Core 1.2.0** обновляет базу до [Xray-core `v26.12.22`](https://github.com/XTLS/Xray-core/releases/tag/v26.12.22) ([`cb0b20ee`](https://github.com/XTLS/Xray-core/commit/cb0b20ee851d7fd68a903756b0c6ae3cd6486349)), переводит XHTTP/2, DoH и REALITY на внутренний стек `common/http2` с имитацией Chromium и устраняет гонку возврата ошибки при отмене `OpenStream` в XHTTP.

[Все изменения с 1.1.1](https://github.com/chami-vpn/chami-core/compare/v1.1.1...v1.2.0) · [Инструкция по сборке](https://github.com/chami-vpn/chami-core/blob/v1.2.0/README.md) · [English](https://github.com/chami-vpn/chami-core/blob/v1.2.0/README.en.md)

### Что изменилось в форке

- **XHTTP и `common/http2`.** Патчи ChaMi для `splithttp` адаптированы под `common/http2`, `ALPNTransport` и `h2Params`. Отслеживание сокетов (`h2Connections`) сохраняет `ConnectionState()` для согласования ALPN. В `OpenStream` исправлена гонка `select` между возвратом реальной ошибки dial и отменой `reqCtx`, а также добавлен страхующий сигнал завершения на случай транспорта без `GotConn`. Закрытие сокета после неудачного рукопожатия uTLS перешло на штатную реализацию Xray с 10-секундным тайм-аутом.
- **XTLS Vision.** Синхронизация общего состояния TLS (`TrafficState`) объединена с новым механизмом Xray для отслеживания границ TLS-записей через несколько операций записи (`tlsRecordEnd`).
- **REALITY, DNS, gRPC, Hysteria2, KCP и TUN.** Сохранены все исправления ChaMi: выбор маршрута UDP в TUN для каждого адресата, кэш DNS с сохранением валидного семейства при частичном сбое A/AAAA, закрытие сокетов при ошибках, управление пулом gRPC, переключение зависших QUIC-сессий Hysteria2, синхронизация чтения и тайм-аутов KCP и совместимость вложенных профилей JSON.
- **Зависимости и проверки.** Сохранены Go 1.27.5 и обновление `github.com/pion/dtls/v3` до `v3.1.14`. В [CONTRIBUTING.md](CONTRIBUTING.md) команда локальной проверки дополнена пакетом `common/http2`.

### Ключевые изменения из Xray-core v26.12.22

| Изменение | Что это даёт |
| --- | --- |
| [`common/http2` и `h2Params`](https://github.com/XTLS/Xray-core/pull/7613), [имитация Chromium](https://github.com/XTLS/Xray-core/pull/7674) | Снижен расход памяти для XHTTP/2, добавлены `h2Params` и согласование ALPN, включён профиль HTTP/2 как у Chromium по умолчанию для XHTTP, DoH и REALITY. |
| [XTLS Vision](https://github.com/XTLS/Xray-core/pull/7452) | Корректное отслеживание границ TLS-записей, разбитых между несколькими буферами записи. |
| [FinalMask TURN](https://github.com/XTLS/Xray-core/pull/7532) | Добавлена поддержка UDP-маскировки через TURN. |
| [uTLS и REALITY](https://github.com/XTLS/Xray-core/pull/7661) | Отключён `DynamicRecordSizing`, применён 30-секундный тайм-аут рукопожатия и постоянное подавление `CloseNotify`. |
| [TUN](https://github.com/XTLS/Xray-core/pull/7528), [multicast/broadcast](https://github.com/XTLS/Xray-core/pull/7618) | Добавлен хук допуска потоков `FlowAdmission`, отбрасываются пакеты к multicast и `255.255.255.255`. |
| [mKCP](https://github.com/XTLS/Xray-core/pull/7727), [Shadowsocks](https://github.com/XTLS/Xray-core/pull/7600), [MASQUE](https://github.com/XTLS/Xray-core/pull/7705), [XDNS](https://github.com/XTLS/Xray-core/pull/7717) | Исправлены паники на пустых сегментах KCP и крупных UDP-пакетах Shadowsocks, добавлены повторы при временных ошибках MASQUE, закрытие HTTP/2 и учёт deadline в XDNS ([#7665](https://github.com/XTLS/Xray-core/pull/7665)), буфер UDP inbound увеличен до 64 КиБ ([#7676](https://github.com/XTLS/Xray-core/pull/7676)), а 0-RTT в VLESS Encryption проверяет срок тикета по системным часам ([#7692](https://github.com/XTLS/Xray-core/pull/7692)). |

### Переход с 1.1.1

**Профили JSON.** Полная обратная совместимость с 1.1.1: сохранены `tcp`/`raw`, `splithttp`/`xhttp` и вложенные настройки одного сервера (`vnext`/`servers`), а для XHTTP стали доступны параметры `h2Params`.

**Интеграции на Go.** Путь модуля (`github.com/xtls/xray-core`) и версия Go 1.27.5 сохранены. Если вы используете внутренние пакеты напрямую:

- XHTTP/2, DoH и REALITY перешли с `golang.org/x/net/http2` на внутренний пакет `github.com/xtls/xray-core/common/http2`.
- У `reality.UConn` и `tls.UConn` удалён метод `SuppressCloseNotify` — `Close()` всегда закрывает базовое соединение без отправки `CloseNotify`; `tls.GeneraticUClient` заменён на `tls.ChromeClient`.

### Проверки и ограничения

| Проверка | Результат |
| --- | --- |
| Пакеты с детектором гонок Go (`-race`) | 25 из 25 пакетов (`splithttp` ×3, `common/http2`, `app/router`, `app/dns`, `proxy/tun`, `kcp`, `hysteria`, `reality`, `tls` и др.), 0 гонок |
| Сквозные сценарии с дочерними процессами (`GORACE=halt_on_error=1`, `-count=2`) | `TestVlessXtlsVision`, `TestVlessXtlsVisionReality`, `TestShadowsocksAES128GCMUDP` — пройдено, 0 гонок |
| Юнит-тесты по всему репозиторию | Все пакеты `common`, `core`, `infra`, `proxy`, `transport`, `app`, `main` пройдены (кроме тестов, требующих внешние `resources/geo*.dat` или живой IPv6 DNS) |
| Кросс-сборка CLI (`CGO_ENABLED=0`) | Windows, macOS, Linux (`amd64` / `arm64`) и `android/arm64` (`-checklinkname=0`) — успешно |
| Совместимость с Android-клиентом | Сборка и `go test -race` обёртки `libv2ray`, проверка 57 реальных конфигураций через `xray run -test` — 57 из 57 |

В `go vet ./...` сохраняются четыре штатных замечания исходного Xray (`proxy/vmess/encoding`, `common/lua`, `app/router/command`); в изменённых файлах ChaMi замечаний нет.

## [1.1.1](https://github.com/chami-vpn/chami-core/releases/tag/v1.1.1) · 18 декабря 2026

**ChaMi Core 1.1.1** завершает простаивающие задачи XHTTP при остановке транспорта и сохраняет доступные IP-адреса при частичном сбое DNS. В основе выпуска — [Xray-core `88227214`](https://github.com/XTLS/Xray-core/commit/8822721443495f2e03a5eb468924d522b87d6b7d).

[Все изменения с 1.0.1](https://github.com/chami-vpn/chami-core/compare/v1.0.1...v1.1.1) · [Инструкция по сборке](https://github.com/chami-vpn/chami-core/blob/v1.1.1/README.md) · [English](https://github.com/chami-vpn/chami-core/blob/v1.1.1/README.en.md)

### Что изменилось

- **XHTTP.** При остановке транспорта ядро отменяет незавершённые запросы и прерывает ожидание данных в режиме `packet-up`. Раньше обработчик отправки мог оставаться в памяти до отдельного закрытия соединения.
- **DNS.** При одновременном запросе IPv4 и IPv6 ошибка одного семейства больше не отбрасывает адреса из успешного ответа другого. Проверены оба порядка получения ответа и ошибки.
- **VLESS и REALITY.** Установка соединения и предварительные подключения используют новый механизм Xray. Сохранены отмена повторных попыток, ограничение частоты подключений и закрытие простаивающих соединений.
- **gRPC.** Исходящее подключение управляет собственным пулом. Закрытие отдельного потока прерывает его чтение, остальные потоки продолжают работать. Убрано дублирующее управление пулом в настройках транспорта.
- **Hysteria2.** Очистка UDP-сессий теперь учитывает завершение QUIC-соединения. Сохранена возможность открыть новую сессию при потере связи и дать действующим потокам завершиться.
- **TUN и UDP.** Обработка пакетов переведена на новую схему Xray. Сохранён выбор маршрута для каждого адресата, в том числе когда один сокет используется для прямых и проксируемых запросов.

### Четыре изменения из Xray-core

| Изменение | Что это даёт |
| --- | --- |
| [Управление соединениями](https://github.com/XTLS/Xray-core/pull/7582) | Входящие и исходящие обработчики, DNS, транспорты и FinalMask получают контекст владельца. При его остановке зависимые операции получают сигнал отмены. |
| [Учёт трафика в Linux](https://github.com/XTLS/Xray-core/pull/7637) | При передаче через `splice`, в том числе в XTLS Vision, счётчики обновляются блоками до 1 МиБ уже во время передачи. |
| [Разбор HTTP](https://github.com/XTLS/Xray-core/pull/7609) | Поиск заголовка `Host` заканчивается на пустой строке. Текст в теле запроса больше не влияет на определение домена. |
| [Чтение через readv](https://github.com/XTLS/Xray-core/pull/7649) | При системной ошибке чтения ядро возвращает её вызывающему коду без повторного ожидания готовности сокета. |

### Переход с 1.0.1

**Профили JSON.** Для поля `network` по-прежнему подходят обе пары имён — `tcp` и `raw`, `splithttp` и `xhttp`. Сохранена поддержка вложенных настроек одного сервера.

**Интеграции на Go.** Путь основного модуля и версия Go 1.27.5 сохранены. Если вы вызываете внутренние API напрямую, перед обновлением проверьте следующие изменения.

- Пакет `transport/internet/tcp` переехал в `transport/internet/raw`. В таблице транспортов используются ключи `raw` и `xhttp`. Пакет XHTTP по-прежнему называется `splithttp`.
- Для создания транспорта используется `NewDialer`. Функция `internet.DialerFromFunc` позволяет обернуть существующую функцию подключения. В `proxy.Outbound.Process` больше не передаётся отдельный аргумент `internet.Dialer`.
- `core.NewInboundProxy` и `core.NewOutboundProxy` получают зависимости через контекст. Для `internet.LookupForIP` нужен первый аргумент `context.Context`. Код экземпляра ядра вынесен в `core/runtime`, имя `core.Instance` сохранено.
- Для серверной проверки учётных записей Shadowsocks и публикации статистики `TestRoute` форк снова использует реализацию Xray. Отдельные патчи 1.0.1 для этих операций исключены.

Обновлены обе версии README, примеры сборки и команды локальных проверок. В CI тесты TCP используют новый путь пакета `raw`.

### Проверки и ограничения

| Проверка | Результат |
| --- | --- |
| Сквозные сценарии с детектором гонок Go | 72 из 72 |
| Закрытие XHTTP | 200 из 200 обработчиков завершились после остановки транспорта |
| Передача через XHTTP на локальном сервере | 60 МиБ за 60 подключений, данные совпали побайтно |
| Эмуляторы Android и Android TV | По 17 смен сервера, переподключение трёх транспортов и восстановление после перезапуска Hysteria2 |
| Физическое устройство Android | VLESS/TCP/REALITY, XHTTP и Hysteria2, переход между Wi-Fi и LTE, проверка IP и DNS |

В общем прогоне с `-race` вне сквозных сценариев прошли 895 из 896 тестов. Внешний DNS-сервер вернул пустой ответ AAAA по TCP и при независимом запросе. С локальным резолвером тест прошёл пять раз. В `go vet` остаются четыре замечания, воспроизводимые в исходном Xray.

При смене сервера или сети отдельные запросы могут прерваться. На Android до установки VPN-маршрута возможны прямые обращения. Выводы о маршрутизации относятся только к контрольным запросам.

## [1.0.1](https://github.com/chami-vpn/chami-core/releases/tag/v1.0.1) · 16 декабря 2026

Обновили базу до [Xray-core `d0a99089`](https://github.com/XTLS/Xray-core/commit/d0a99089d135baefd4dc83d57244ca0b407e6d56). [Сравнение с 1.0.0](https://github.com/chami-vpn/chami-core/compare/v1.0.0...v1.0.1).

### DNS

- Для отрицательного ответа ядро выбирает меньший из TTL записи SOA и её поля MINIMUM. Срок ограничен пятью минутами и учитывает более короткий TTL цепочки CNAME.
- Пустой ответ без SOA, усечённый отрицательный ответ или ответ с нулевым сроком больше не блокирует повторный поиск адреса на пять минут. Если резолвер постоянно возвращает такие ответы, число запросов к нему может вырасти.
- При совместном поиске A и AAAA ядро возвращает действующий адрес сразу и обновляет в фоне только просроченный отрицательный результат. У параллельных запросов независимые сроки ожидания и отмена.
- Исправлено объединение ошибок от нескольких DNS-серверов.

### Подключение и остановка

- **VLESS и Vision.** Отмена запроса прерывает ожидание между попытками соединения. Ядро закрывает просроченные предварительные соединения и ограничивает частоту повторов при ошибках. Синхронизирован доступ к состоянию TLS и параметрам дополнения данных Vision.
- **gRPC.** Исправлены отмена подключения, закрытие потоков и освобождение пула при остановке. Запись согласована с закрытием потока, при ошибке учитываются только принятые байты.
- **XHTTP.** После ошибки согласования uTLS ядро закрывает сокет. Параметры XMUX копируются перед использованием. Для XHTTP/3, Hysteria2 и MASQUE изменён порядок закрытия пакетного соединения и транспорта QUIC.
- **Hysteria2.** Ядро проверяет отмену перед повторным использованием сессии и согласует завершение UDP с остановкой сессии. При неудачном подключении ожидающее чтение больше не задерживает очистку.
- **KCP и Shadowsocks.** В KCP синхронизированы чтение, освобождение буфера и изменение тайм-аутов. В Shadowsocks исправлена одновременная инициализация контекста учётной записи при обработке UDP.

### Совместимость Go

Если вы напрямую вызываете `splithttp.NewXmuxManager`, передавайте `&cfg` вместо значения `cfg` типа `XmuxConfig`. Менеджер сохраняет собственную копию настроек. Это изменение не затрагивает JSON-профили.

### Маршрутизация и зависимости

- Для правила `process` используется исходное назначение. На Darwin ядро избегает совпадения исходящего порта UDP с портом источника в TUN.
- После отправки результата `TestRoute` подписчикам освобождается таймер публикации. Тесты FinalMask теперь корректно сообщают об ошибках и неполной записи в TCP.
- Включены изменения Xray для XDrive и XMC. Обновлены `golang.org/x/net` до 0.65.0, `x/crypto` до 0.61.0, `x/sys` до 0.51.0 и `google.golang.org/grpc` до 1.86.0.

## [1.0.0](https://github.com/chami-vpn/chami-core/releases/tag/v1.0.0) · 15 декабря 2026

Первый самостоятельный выпуск ChaMi Core. Базовая ревизия — [Xray-core `ea4ba94d`](https://github.com/XTLS/Xray-core/commit/ea4ba94dc7e678920fbd9ead8ce0b0194ff7a4e2).

### Маршрутизация и соединения

- Для трафика TUN выбор маршрута UDP учитывает адрес назначения. Совместимые прямые маршруты могут повторно использовать сопоставление адресов.
- При ошибках TLS и REALITY освобождаются незавершённые соединения. Ограничено время дополнительных запросов REALITY после несовпадения сертификата.
- Устаревшее событие таймера больше не отменяет соединение после изменения тайм-аута и не сбрасывает отметку новой активности.

### XHTTP

- При пакетной отправке по HTTP/1.1 проверяется ответ сервера. Ошибка HTTP 503 передаётся вызывающему коду.
- Ограничено число одновременных отправок. При закрытии соединения отменяются ожидающие запросы и задержки между отправками.
- При остановке исходящего подключения закрываются принадлежащие ему пулы и сокеты HTTP/2, включая соединения с незавершёнными ответами.
- Добавлены тесты допустимых размеров POST и настроек управления перегрузкой QUIC для [проверок Xray](https://github.com/XTLS/Xray-core/pull/7564).

### Hysteria2

- Пустой или отсутствующий адрес сервера отклоняется до попытки подключения.
- При длительном отсутствии ответа от QUIC-сессии новые соединения могут перейти на заменяющую сессию. Сохраняются работающие потоки, зависшие UDP-потоки освобождаются.
- При формировании UDP-пакета учитывается размер заголовка Hysteria2. Максимальное количество фрагментов проверяет [код Xray](https://github.com/XTLS/Xray-core/pull/7591).

### Совместимость и сопровождение

- Сохранены регистрация обработчика журналов для Android и поддержка вложенных настроек одного сервера в `vnext` и `servers`.
- При подстановке адреса в XDrive копируются только параметры соединения. Блокировка и пул соединений остаются у владельца.
- На сервере сертификат TLS и данные OCSP обновляются атомарно. Если новый ключ не подходит, остаётся действующая пара.
- Взяты исправления Xray для кеша тегов, [неполного TLS ClientHello](https://github.com/XTLS/Xray-core/pull/7544), [сброса активности таймера](https://github.com/XTLS/Xray-core/pull/7519) и [остановки тестового UDP-сервера](https://github.com/XTLS/Xray-core/pull/7594).
- Для сборки используется Go 1.27.5. Обновлены `golang.org/x/net` до v0.64.0, `golang.org/x/crypto` до v0.60.0 и транзитивная зависимость Pion DTLS до v3.1.14.

### Известные ограничения

При смене сервера одиночный запрос может прерваться. На Android TV до подтверждения подключения наблюдались прямые DNS-запросы к доменам Google. Подробности проверок приведены в [описании выпуска](https://github.com/chami-vpn/chami-core/releases/tag/v1.0.0).
