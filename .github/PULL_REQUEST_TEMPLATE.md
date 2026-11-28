## What and why

<!-- What does this change, and why? Link the issue: "Closes #123".
     Что меняется и зачем? Ссылка на issue: «Closes #123». -->

## How it was tested

<!-- Commands you ran and what they showed; the board and OS for changes on a
     real board; screenshots for UI changes (without keys or passwords).
     Какие команды запускали и что они показали; плата и ОС для проверки на
     железе; скриншоты для изменений интерфейса (без ключей и паролей). -->

## Checklist

- [ ] Tests pass: `npm test`, `go -C ../panel test ./...` and the Python tests in `dashboard/` (see [CONTRIBUTING](https://github.com/shaposhnikoff/gospot-radio/blob/main/.github/CONTRIBUTING.md))
- [ ] Documentation is updated in English **and** Russian, or no change is needed
- [ ] New paths, ports, units or limits are settings in `dashboard/gospot.conf`, not hard-coded
- [ ] Only GoSpot names (`gospot`, `gospot-*`) for anything new
- [ ] No passwords, API keys, tokens or personal data in code, logs, test evidence or screenshots
