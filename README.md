<div align="center">

# ChaMi Core

**Сетевое ядро [ChaMi VPN](https://chama.cc) для Android и Android TV**

[![Версия](https://img.shields.io/badge/ChaMi_Core-1.0.0-176B5B?style=flat-square)](https://github.com/chami-vpn/chami-core/releases/tag/v1.0.0)
[![Go](https://img.shields.io/badge/Go-1.27.5-007D9C?style=flat-square)](go.mod)
[![Лицензия](https://img.shields.io/badge/License-MPL_2.0-45556C?style=flat-square)](LICENSE)

[Что изменилось](CHANGELOG.md) · [Исходный код 1.0.0](https://github.com/chami-vpn/chami-core/tree/v1.0.0) · [Приложение для Android](https://github.com/chami-vpn/chami-android/releases)

</div>

ChaMi Core — форк [Xray-core](https://github.com/XTLS/Xray-core), который команда ChaMi VPN развивает для мобильного клиента. Основные сценарии — подключение через VLESS с REALITY, передача данных через XHTTP и Hysteria2, смена сервера и восстановление после потери сети.

Версия **1.0.0** основана на [Xray-core `ea4ba94d`](https://github.com/XTLS/Xray-core/commit/ea4ba94dc7e678920fbd9ead8ce0b0194ff7a4e2). Ядро и приложения ChaMi выходят независимо. Релиз ядра содержит исходный код для разработчиков. Готовое приложение распространяется отдельно.

## Что меняет ChaMi Core

| Сценарий | Как работает ядро |
| --- | --- |
| [Раздельная маршрутизация UDP](proxy/tun/udp_fullcone.go) | Когда приложение отправляет пакеты разным получателям через один сокет, ядро выбирает маршрут для каждого назначения. Пакет, которому нужен прокси, не наследует прямой маршрут предыдущего получателя. |
| [VLESS через TCP](transport/internet/tcp/dialer.go) и [REALITY](transport/internet/reality/reality.go) | При ошибке установки защищённого соединения ядро освобождает сокет. Дополнительные запросы REALITY ограничены по времени. |
| [XHTTP](transport/internet/splithttp) | Ядро проверяет HTTP-ответы в режиме пакетной отправки, ограничивает число одновременных отправок и при остановке отменяет ожидающие запросы. |
| [Hysteria2](transport/internet/hysteria) | Если QUIC-сессия перестала отвечать, ядро может открыть новую для следующих соединений и дать действующим потокам завершиться. |
| [Тайм-ауты](common/signal/timer.go) | После изменения тайм-аута проверка старого таймера больше не прерывает действующее соединение. |

Подробности об изменениях серверного TLS, совместимости конфигураций и версиях зависимостей — в [истории версий](CHANGELOG.md).

### Где проходит граница между приложением и ядром

Приложение получает подписку, выбирает сервер, задаёт правила маршрутизации и создаёт VPN-интерфейс Android. Ядро применяет эти правила и управляет соединениями. Назначения с правилом `direct` используют обычную сеть устройства.

До установки VPN-интерфейса ядро не контролирует весь трафик Android. При смене сервера приложение может сохранить интерфейс и заменить экземпляр ядра. Запросы, начатые в этот момент, иногда приходится повторить.

## Подключение к проекту на Go

Путь импорта остаётся `github.com/xtls/xray-core`. Чтобы использовать ChaMi Core в существующем проекте с Xray, выполните в каталоге модуля приложения следующие команды.

```sh
go mod edit -replace=github.com/xtls/xray-core=github.com/chami-vpn/chami-core@v1.0.0
go mod tidy
go list -m github.com/xtls/xray-core
```

В выводе последней команды должна появиться замена на `github.com/chami-vpn/chami-core v1.0.0`. Для локальной разработки с соседним каталогом ядра можно указать `go mod edit -replace=github.com/xtls/xray-core=../chami-core`.

### Совместимость профилей

Поддерживаются плоские настройки Xray и вложенные `settings.vnext` и `settings.servers`, которые использует ChaMi. Для VLESS и VMess вложенная запись должна содержать один сервер и одного пользователя. Для Trojan, Shadowsocks, SOCKS и HTTP поддерживается один сервер. Если задан массив пользователей, в нём должна быть одна запись. Для нескольких серверов создайте отдельные исходящие подключения.

Преобразование происходит до штатной проверки конфигурации и требований к защите соединения.

## Сборка из исходников

Для воспроизведения сборки 1.0.0 используйте Go 1.27.5 и оболочку POSIX.

```sh
git clone --branch v1.0.0 --depth 1 https://github.com/chami-vpn/chami-core.git
cd chami-core
go mod download
go mod verify
CGO_ENABLED=0 go build -mod=readonly -trimpath -buildvcs=false -ldflags='-buildid=' -o ./chami-core ./main
./chami-core version
git describe --tags --exact-match
```

Команда `version` показывает версию базового Xray. Версию ChaMi Core определяйте по тегу Git или по записи о замене модуля в сборке приложения.

<details>
<summary><strong>Проверка с детектором гонок Go</strong></summary>

Для тестов нужны поддерживаемая Go платформа, компилятор C и доступ к локальным сокетам.

```sh
go test -race -count=1 ./common/signal ./app/proxyman/outbound \
  ./proxy/tun ./proxy/hysteria ./transport/internet/hysteria \
  ./transport/internet/reality ./transport/internet/tcp \
  ./transport/internet/splithttp ./transport/internet/tls
```

При подготовке 1.0.0 дополнительно проверили работу на эмуляторах Android и Android TV и на физическом телефоне. Условия и ограничения описаны в [релизе](https://github.com/chami-vpn/chami-core/releases/tag/v1.0.0).

</details>

## Авторы и лицензия

ChaMi Core поддерживает [ChaMi VPN](https://github.com/chami-vpn). В основе проекта — работа команды [Project X](https://github.com/XTLS) и участников [Xray-core](https://github.com/XTLS/Xray-core), который ведёт историю от [V2Ray](https://github.com/v2fly/v2ray-core).

Исходный код распространяется по [Mozilla Public License 2.0](LICENSE). Для [Connect-IP](transport/internet/masque/connectip/LICENSE) и других сторонних компонентов действуют их собственные лицензии.
