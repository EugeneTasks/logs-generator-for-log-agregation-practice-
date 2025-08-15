# EMULATOR_SPEC.md — Implementation Guide + Checklists (emulator)

Краткая цель
- Эмулятор — оркестратор, принимающий клиентский запрос и последовательно или параллельно вызывающий сервисы go-service, python-service, java-service. Прокидывает X-Request-ID, собирает результаты и возвращает агрегированный ответ. Логи соответствуют logging.md: одна агрегированная строка INFO на входной запрос; при 5xx/502 — дополнительная ERROR в stderr.

1. Эндпоинты
- GET /v1/health
  - 200: { "status":"ok", "service":"emulator", "ts":"<ISO8601 UTC>" }
- POST /v1/run
  - Вход (JSON):
    {
      "mode": "sequential" | "parallel",
      "steps": ["go","python","java"]?,          // default ["go","python","java"]
      "payload": object?,
      "delay_ms": int>=0?,                       // optional global delay applied before orchestration
      "stop_on_error": boolean?                  // optional for sequential
    }
  - Валидировать: mode обязателен; steps subset of {"go","python","java"}; payload — object or absent; delay_ms >= 0.
  - Ответы:
    - 200 OK (частично/полностью успешные): 
      { "ok": true, "service":"emulator", "request_id":"<uuid>", "results":[{service,status,duration_ms,body?,error?}], "total_ms": <int> }
    - 400 BAD_REQUEST: { "ok": false, "code":"BAD_REQUEST", "message": "<...>" }
    - 502 BAD_GATEWAY: when all upstream calls fail (5xx or unreachable), { "ok": false, "code":"BAD_GATEWAY", "message": "<...>" }
    - 500 INTERNAL_ERROR: internal emulator fault.

2. Корреляция X-Request-ID
- Принимает X-Request-ID или генерирует UUIDv4.
- Прокидывает тот же X-Request-ID в заголовке X-Request-ID ко всем вызовам S1/S2/S3.
- Возвращает request_id в теле ответа и header X-Request-ID.

3. Логирование (по logging.md)
- Формат строки для запроса к эмулятору:
  ts level service method path status latency_ms req_id [user_id?] [action?] msg=<...>
- Правила:
  - Одно INFO в stdout после формирования агрегированного ответа (с total_ms и msg).
  - При 5xx/502 — дополнительно одна ERROR в stderr с тем же req_id.
  - Не печатать отдельные request‑логи для вызовов go/python/java — только агрегированная строка. Разрешены DEBUG‑трейсы локально (по умолчанию отключены).
- msg значения:
  - ok — все шаги успешно завершены или хотя бы один успешен (см. ошибок).
  - validation_error — ошибка валидации входа (400).
  - upstream_error — если все шаги упали → 502.
  - internal_error — ошибка самого эмулятора (500).

4. Поведение вызовов и таймауты
- BASE_URLS через ENV: GO_BASE_URL (default http://go-service:8080), PY_BASE_URL, JAVA_BASE_URL.
- HTTP-клиент: connect timeout = 2s, read timeout = 3s, per-step overall timeout = 5s (конфигурируемо).
- Ограничение тела запроса клиента: 1 MiB.
- mode=sequential:
  - Выполнять шаги по порядку.
  - Стандарт: не прерывать последующие шаги при ошибке; если передан stop_on_error=true — прекращать и возвращать агрегат на текущем состоянии.
- mode=parallel:
  - Запустить шаги одновременно (пулы задач); ждать завершения всех или до общего таймаута (например, per-step timeout + 1s запас).
- Для каждого шага:
  - Засечь duration_ms (мс) от отправки запроса к upstream до получения ответа/таймаута/ошибки.
  - Если upstream вернул 2xx/4xx — зафиксировать status и тело.
  - Если upstream вернул 5xx или произошёл сетевой/таймаут — пометить как error: 
    - status=599, error.code="UPSTREAM_TIMEOUT" или "UPSTREAM_UNREACHABLE" (в зависимости от ошибки), error.message краткая.
- Правило агрегирования:
  - Если хотя бы один шаг вернул 2xx — главный ответ может быть 200 OK и включать все результаты.
  - Если все шаги завершились ошибкой (5xx/unreachable/timeout) — вернуть 502 BAD_GATEWAY с ok:false и aggregated results; лог msg=upstream_error.

5. Обработка ошибок и соответствие контрактам
- 400 BAD_REQUEST: неверный JSON или нарушение схемы → msg=validation_error в логе; вернуть X-Request-ID.
- 502 BAD_GATEWAY: все upstream неуспешны (см. выше) → лог ERROR + INFO (INFO также печатается).
- 500 INTERNAL_ERROR: unhandled exceptions в эмуляторе → вернуть 500, лог INFO + ERROR msg=internal_error.

6. DTO описания (словесно)
- Вход /v1/run: описан выше.
- Результат шага (в массиве results):
  {
    "service": "go-service"|"python-service"|"java-service",
    "status": <HTTP code or 599>,
    "duration_ms": <int>,
    "body": <parsed JSON body if present and small>,
    "error": { "code": "<UPSTREAM_TIMEOUT|UPSTREAM_UNREACHABLE|UPSTREAM_ERROR>", "message":"<...>" }?
  }
- Итоговый ответ:
  { "ok": bool, "service":"emulator", "request_id":"<uuid>", "results":[...], "total_ms": <int> }

7. Примеры (JSON)
- Пример запроса sequential:
  { "mode":"sequential", "steps":["go","python"], "payload":{"k":"v"} }
- Пример запроса parallel:
  { "mode":"parallel", "steps":["go","python","java"], "payload":{}, "stop_on_error": false }
- Пример успешного ответа (all success):
  {
    "ok": true,
    "service": "emulator",
    "request_id":"550e8400-e29b-41d4-a716-446655440000",
    "results":[
      {"service":"go-service","status":200,"duration_ms":34,"body":{"ok":true,...}},
      {"service":"python-service","status":200,"duration_ms":95,"body":{"ok":true,...}}
    ],
    "total_ms": 130
  }
- Частичный успех:
  - same structure; some results include error field.
- All failed → 502:
  {
    "ok": false,
    "service":"emulator",
    "request_id":"...",
    "results":[ ... ],
    "total_ms": 150
  }

8. План ручных тестов (Docker)
- Подготовка: запустить все сервисы в одной Docker‑сети (go, python, java, emulator). Убедиться, что GO_BASE_URL/PY_BASE_URL/JAVA_BASE_URL указывают на service names.
- Тесты:
  1) Health: curl /v1/health → 200.
  2) run sequential normal: curl POST /v1/run with steps default → expect 200, results for each service, header X-Request-ID present.
  3) run parallel normal: same → expect 200.
  4) run with steps=["python"] and stop python-service (docker stop) → expect partial failure: result for python shows status=599 and error.code=UPSTREAM_UNREACHABLE; overall 200 if emulator configured to treat partial as success; test both behaviors.
  5) All upstream down: stop all three services → POST /v1/run → expect 502 and log ERROR present.
  6) Invalid JSON → expect 400 and log msg=validation_error.
  7) Missing X-Request-ID: send request without header; verify response header X-Request-ID exists and equal to request_id in body; logs use same req_id.
- Log checks:
  - For each /v1/run request exactly one INFO stdout line (matching regex from logging.md) and for 502/500 an ERROR stderr line.
  - No per-upstream request lines from emulator.

9. Docker blueprint
- Выбор языка реализации — любой; пример переменные и рекомендации:
  - ENV: SERVICE_NAME=emulator, LISTEN_ADDR=0.0.0.0:8080, GO_BASE_URL, PY_BASE_URL, JAVA_BASE_URL, REQUEST_TIMEOUT_MS.
  - Базовый образ: выбор по реализации (golang/python/java/node). Multi-stage optional.
  - Runtime: non-root user, EXPOSE 8080, TZ=UTC.
  - На рантайме внешняя сеть не нужна; сервисы общаются по Docker network.

10. Чек‑лист DoD (emulator)
- [ ] GET /v1/health и POST /v1/run реализованы по контракту.
- [ ] Ограничение тела запроса 1MiB установлено.
- [ ] X-Request-ID: принимается/генерируется; прокидывается в заголовках upstream и возвращается в ответе.
- [ ] Для каждого входного запроса ровно одна INFO строка в stdout в формате logging.md.
- [ ] Для 502/500 дополнительно одна ERROR строка в stderr с тем же req_id.
- [ ] Таймауты HTTP‑клиента (connect/read/step) выполняются.
- [ ] Поведение для partial/all-failed соответствует спецификации.
- [ ] Docker image собирается и запускается в локальной сети сервисов; тесты curl пройдены.

11. Типичные подводные камни и рекомендации
- Потеря X-Request-ID: убедиться, что header передаётся к каждому upstream-вызову и возвращается клиенту.
- Несогласованные таймауты: upstream timeout меньше чем ожидания эмулятора → false negatives; согласовать таймауты и запасы.
- Логи upstream: не дублировать upstream‑логи в агрегатном логировании эмулятора (эмулятор не пишет per-upstream INFO).
- Обработка больших тел: upstream может возвращать большие тела — ограничивать размер body для включения в результат (например, max 16KB) или сохранять только часть/size.
- Порядок шагов: при sequential+stop_on_error=true — прекратить при первой критической ошибке.
- Настройка DNS в Docker‑сети: использовать сервисные имена как hostnames.

12. Примечания по безопасности и производительности
- Не логировать PII; не включать payload целиком в логи.
- Ограничить параллелизм с учётом ресурсов.
- Для production: добавить circuit-breaker/ retry по upstream при необходимости (опционально).

Конец спецификации.
