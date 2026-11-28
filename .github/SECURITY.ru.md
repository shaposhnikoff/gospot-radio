# Политика безопасности

[EN](SECURITY.md) | **RU**

## Как сообщить об уязвимости

Пожалуйста, **не** открывайте публичную issue, обсуждение или pull request
об уязвимости. Сообщите приватно через GitHub:

1. Откройте [**Report a vulnerability**](https://github.com/shaposhnikoff/gospot-radio/security/advisories/new)
   (вкладка *Security* этого репозитория → *Report a vulnerability*).
2. Опишите проблему, версию GoSpot (`gospot version`), плату и ОС и как
   воспроизвести. Proof of concept помогает; не вставляйте настоящие пароли,
   ключи API и токены.

Сообщение видят только сопровождающие. Ответ придёт в самом advisory; это
проект в свободное время, поэтому дайте несколько дней. Когда исправление
выйдет, advisory публикуется с благодарностью вам, если вы не против.

## Поддерживаемые версии

Исправления безопасности выходят в **последнем релизе** в
[Releases](https://github.com/shaposhnikoff/gospot-radio/releases) и в
[apt-репозитории](https://shaposhnikoff.github.io/gospot-repo/). Старые релизы
не исправляются; обновитесь через `sudo apt update && sudo apt upgrade`.

## Область действия

Входит: всё в этом репозитории — операторская панель, HTTPS-админка,
командная строка `gospot`, root-помощники и их правила sudo, пакеты `gospot`
и `gospot-radio` и образ ОС.

Сами радиопрограммы (MMDVMHost, шлюзы, демоны D-Star) — апстрим-программы
своих авторов; об их ошибках сообщайте авторам. Если то, как GoSpot их
упаковывает, настраивает или открывает наружу, делает проблему серьёзнее, —
это сюда.

У подписанного apt-репозитория и хост-файлов свои политики:
[gospot-repo](https://github.com/shaposhnikoff/gospot-repo/security/policy) и
[gospot-hostfiles](https://github.com/shaposhnikoff/gospot-hostfiles/security/policy).

## Что уже сделано для защиты

Решения, которых может касаться сообщение, описаны в
[docs/ARCHITECTURE.ru.md](../docs/ARCHITECTURE.ru.md): админка работает по
HTTPS с паролем, любая запись идёт через ограниченный помощник, секреты
маскируются в журналах и в CLI, радиослужбы ставятся выключенными.
