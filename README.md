# KLI-Petri

Первый программный костяк терминального наблюдателя. Лицензия: GPL-3.0.

## Запуск (PowerShell)

Для Overview запустите `go run -buildvcs=false ./cmd/petri --input .\examples\overview-synthetic.jsonl --input-interval 350ms` и нажмите `5`. Это один синтетический файл с записями всех вкладок. Запись `type: "overview"` задаёт паспорт, прогресс в токенах приходит из ASCIIloscope, а `gpu_energy_wh` из Technical задаёт накопленную энергию именно GPU. Точки в шапке показывают художественную интерпретацию прогресса.

Для черновика Petri используйте `go run -buildvcs=false ./cmd/petri --input .\examples\petri-synthetic.jsonl --input-interval 1200ms`. Вкладка `1` открывается сразу. Крупные смены фокуса запускают полноэкранный переход в рабочей области. Нажмите `F`, чтобы повторить последний маршрут камеры на вкладке Petri. Демофайл проигрывается один раз.

Черновая запись `type: "petri"` содержит объект `petri` с `model`, `layers`, `step` и `focus` (`layer` с отсчётом от нуля и `module`). Необязательные `activations` и `gradients` задают прямоугольные срезы, `top_k` содержит объекты с `token` и `probability` от 0 до 1, а `entropy` задаётся в натах. Метка `synthetic: true` обозначает искусственные данные.

```powershell
go run ./cmd/petri
go run ./cmd/petri --mode pretrain --input .\sample.jsonl
```

Поддерживаются файлы `.json` с одним объектом и `.jsonl` с объектом в каждой непустой строке. Черновые записи `type: "asciiloscope"` отображаются на вкладке 2, `type: "technical"` — на вкладке 3. Для JSON действует предел 1 МиБ, для JSONL — 1 МиБ на строку. Вкладки: 1–5. Выход: Q или Ctrl+C. Запуск требует интерактивного терминала.

Синтетический пример для визуальной проверки: `go run ./cmd/petri --input .\examples\technical-synthetic.jsonl`, затем клавиша `3`. Petri не опрашивает оборудование.

Для ASCIIloscope запустите `go run -buildvcs=false ./cmd/petri --input .\examples\asciiloscope-synthetic.jsonl` и нажмите `2`. Клавиша `S` переключает правый график. В черновом формате объект `asciiloscope` содержит целый неотрицательный `step` и необязательные поля измерений. Метка `synthetic: true` отмечает искусственный источник. Файл загружается один раз.

Для Text Wall запустите `go run -buildvcs=false ./cmd/petri --input .\examples\text-wall-synthetic.jsonl` и нажмите `4`. Запись `type: "text_wall"` содержит объект `text_wall` с полями `step`, `kind` (`fixed` или `variable`), `prompt`, `continuation` и необязательными `source` и `synthetic`. Первый `fixed` задаёт закреплённый промпт, в следующих записях его можно опустить.

Проверки: `go test ./...`, `go vet ./...`, `go build ./cmd/petri`. При ограниченном профиле Go можно задать `$env:GOCACHE = Join-Path (Get-Location) '.gocache'`.

Художественный вид, работа цветов и отсутствие мерцания требуют ручной проверки в Windows Terminal. Произвольный Unicode и содержимое вкладок пока не поддерживаются.
