<div align="center">

<img src="docs/assets/chami-core.png" width="104" alt="">

# ChaMi Core

**Кроссплатформенное сетевое ядро на Go**

[![Версия](https://img.shields.io/badge/ChaMi_Core-1.0.1-176B5B?style=flat-square)](https://github.com/chami-vpn/chami-core/releases/tag/v1.0.1)
[![Сборка и тесты](https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml/badge.svg?branch=main&event=push)](https://github.com/chami-vpn/chami-core/actions/workflows/core-ci.yml?query=branch%3Amain+event%3Apush)
[![Go](https://img.shields.io/badge/Go-1.27.5-007D9C?style=flat-square)](go.mod)
[![Лицензия](https://img.shields.io/badge/License-MPL_2.0-45556C?style=flat-square)](LICENSE)

[Релиз 1.0.1](https://github.com/chami-vpn/chami-core/releases/tag/v1.0.1) · [История изменений](CHANGELOG.md) · [Участие в разработке](CONTRIBUTING.md) · [Безопасность](SECURITY.md)

</div>

ChaMi Core — форк [Xray-core](https://github.com/XTLS/Xray-core). Его можно встроить в Go-проект или собрать как самостоятельную консольную программу. Основные изменения касаются выбора маршрута для UDP, кэширования DNS, завершения соединений и восстановления связи после потери сети.

Версия **1.0.1** основана на [Xray-core `d0a99089`](https://github.com/XTLS/Xray-core/commit/d0a99089d135baefd4dc83d57244ca0b407e6d56). В выпуск входят исходные тексты ядра.

## Что меняет ChaMi Core

| Сценарий | Как работает ядро |
| --- | --- |
| [Раздельная маршрутизация UDP](proxy/tun/udp_fullcone.go) | Когда приложение отправляет пакеты разным получателям через один сокет, ядро выбирает маршрут для каждого назначения. Пакет, которому нужен прокси, не наследует прямой маршрут предыдущего получателя. |
| [VLESS через TCP](transport/internet/tcp/dialer.go) и [REALITY](transport/internet/reality/reality.go) | При ошибке установки защищённого соединения ядро освобождает сокет. Дополнительные запросы REALITY ограничены по времени. |
| [XHTTP](transport/internet/splithttp) | Ядро проверяет HTTP-ответы в режиме пакетной отправки, ограничивает число одновременных отправок и при остановке отменяет ожидающие запросы. |
| [Hysteria2](transport/internet/hysteria) | Если QUIC-сессия перестала отвечать, ядро может открыть новую для следующих соединений и дать действующим потокам завершиться. |
| [DNS](app/dns) | Ядро учитывает срок отрицательного ответа из SOA. При запросе A и AAAA оно может сразу вернуть действующий адрес и обновить в фоне недостающее семейство. |
| [gRPC](transport/internet/grpc) | Закрытие отдельного туннеля отменяет его поток. При остановке исходящего подключения ядро освобождает принадлежащие ему соединения. |
| [Тайм-ауты](common/signal/timer.go) | После изменения тайм-аута проверка старого таймера больше не прерывает действующее соединение. |

Подробности об изменениях серверного TLS, совместимости конфигураций и версиях зависимостей — в [истории версий](CHANGELOG.md).

## Платформы

| Система | Что проверено для 1.0.1 |
| --- | --- |
| Windows | Кросс-сборка консольной программы для x64 и ARM64 |
| macOS | Сборка для Intel и Apple Silicon, запуск и тесты с детектором гонок на Apple Silicon |
| Linux | Кросс-сборка для x86-64 и ARM64 |
| Android и Android TV | Встраивание ядра, подключение и смена сервера на эмуляторах, проверка на физическом телефоне |

Сборка подтверждает совместимость кода с целевой архитектурой. Для проверки TUN, DNS и восстановления сети нужен запуск в конкретной системе с её настройками и разрешениями.

Ядро применяет правила к поступившему в него трафику. Правило `direct` отправляет данные напрямую. При встраивании проверьте, когда система начинает направлять трафик в туннель и что происходит при его замене. На Android системное состояние VPN может измениться раньше, чем начнётся передача через туннель. Во время смены сервера отдельный запрос может потребовать повтора.

## Подключение к проекту на Go

Путь импорта остаётся `github.com/xtls/xray-core`. Чтобы использовать ChaMi Core в существующем проекте с Xray, выполните в каталоге главного модуля следующие команды.

```sh
go mod edit -replace=github.com/xtls/xray-core=github.com/chami-vpn/chami-core@v1.0.1
go mod tidy
go list -m github.com/xtls/xray-core
```

В выводе последней команды должна появиться замена на `github.com/chami-vpn/chami-core v1.0.1`. Для локальной разработки с соседним каталогом ядра можно указать `go mod edit -replace=github.com/xtls/xray-core=../chami-core`.

При обновлении с 1.0.0 проверьте прямые вызовы `splithttp.NewXmuxManager`. Первый аргумент теперь имеет тип `*XmuxConfig`.

### Совместимость профилей

Поддерживаются плоские настройки Xray и вложенные `settings.vnext` и `settings.servers`. Для VLESS и VMess вложенная запись должна содержать один сервер и одного пользователя. Для Trojan, Shadowsocks, SOCKS и HTTP поддерживается один сервер. Если задан массив пользователей, в нём должна быть одна запись. Для нескольких серверов создайте отдельные исходящие подключения.

Преобразование происходит до штатной проверки конфигурации и требований к защите соединения.

## Сборка из исходников

Для версии 1.0.1 нужны Git и Go 1.27.5. Пример для macOS и Linux

```sh
git clone --branch v1.0.1 --depth 1 https://github.com/chami-vpn/chami-core.git
cd chami-core
go mod download
go mod verify
CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false -ldflags='-buildid=' -o ./chami-core ./main
./chami-core version
git describe --tags --exact-match
```

В Windows после загрузки исходников и проверки зависимостей выполните в PowerShell

```powershell
$env:CGO_ENABLED = "0"
go build -mod=readonly -trimpath -buildvcs=false -ldflags="-buildid=" -o .\chami-core.exe ./main
.\chami-core.exe version
```

Команда `version` показывает версию базового Xray. Версию ChaMi Core определяйте по тегу Git или по записи о замене модуля в сборке приложения.

<details>
<summary><strong>Проверка с детектором гонок Go</strong></summary>

Для тестов нужны поддерживаемая Go платформа, компилятор C и доступ к локальным сокетам.

```sh
go test -race -count=1 ./common/signal ./app/proxyman/outbound \
  ./transport/internet/grpc/... ./proxy/vless/outbound \
  ./proxy/tun ./proxy/hysteria ./transport/internet/hysteria \
  ./transport/internet/reality ./transport/internet/tcp \
  ./transport/internet/splithttp ./transport/internet/tls
```

При подготовке 1.0.1 дополнительно проверили работу на эмуляторах Android и Android TV и на физическом телефоне. Условия и ограничения описаны в [релизе](https://github.com/chami-vpn/chami-core/releases/tag/v1.0.1).

</details>

## Авторы и лицензия

В основе проекта — работа команды [Project X](https://github.com/XTLS) и участников [Xray-core](https://github.com/XTLS/Xray-core), который ведёт историю от [V2Ray](https://github.com/v2fly/v2ray-core).

Исходный код распространяется по [Mozilla Public License 2.0](LICENSE). Для [Connect-IP](transport/internet/masque/connectip/LICENSE) и других сторонних компонентов действуют их собственные лицензии.
