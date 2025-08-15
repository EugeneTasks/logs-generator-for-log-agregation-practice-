# S2_SPEC.md — Implementation Guide + Checklists (python-service, FastAPI)

Цель
- Дать полную незамедлительную спецификацию для реализации python-service (FastAPI + Uvicorn) в соответствии с OpenAPI контрактом и общей политикой логирования logging.md. Документ не содержит исходного кода, только однозначные инструкции, примеры ответов и команды проверки.

1. Обзор API (контракт)
- Базовый префикс: /v1
- GET /v1/health
  - Описание: быстрый health‑check.
  - Ответ 200 JSON:
    { "status": "ok", "service": "<service-name>", "ts": "<ISO8601 UTC>" }
  - Заголовки: никаких требований.
- POST /v1/process
  - Заголовки:
    - X-Request-ID: uuid (опционален — эмулятор обычно ставит; если отсутствует, сервис должен сгенерировать UUIDv4 локально и вернуть в ответе/заголовках)
  - Тело (JSON) (см. openapi.yaml DTO):
    - user_id: string (обязательный)
    - action: string (обязательный)
    - payload: object (опционально)
    - delay_ms: integer >= 0 (опционально) — имитирует задержку обработки
  - Ограничение размера тела: 1 MiB (1<<20 bytes). При превышении — 400 BAD_REQUEST.
  - Успех 200 JSON:
    { "ok": true, "service": "<service-name>", "request_id": "<uuid>", "echoed": <payload?> }
  - Ошибки:
    - 400 BAD_REQUEST: неверный JSON / валидация / тело пустое / size exceeded
      { "ok": false, "code": "BAD_REQUEST", "message": "<описание>" }
    - 500 INTERNAL_ERROR: неожиданная ошибка при обработке
      { "ok": false, "code": "INTERNAL_ERROR", "message": "<описание>" }

2. Корреляция X-Request-ID
- Для POST /v1/process: ожидать X-Request-ID от клиента/эмулятора; если header отсутствует — сервер обязан сгенерировать UUIDv4 (stdlib uuid.uuid4()) и использовать как request_id.
- Ответ: в теле поля request_id и в header X-Request-ID (опционально, но рекомендуется).
- Формат UUID: RFC4122 v4 (пример: 550e8400-e29b-41d4-a716-446655440000).

3. Логирование (строго по logging.md)
- Общий формат (поля в точном порядке, разделитель пробел):
  ts level service method path status latency_ms req_id [user_id] [action] msg=<...>
- Поле ts: UTC ISO8601 без миллисекунд — "YYYY-MM-DDTHH:MM:SSZ".
- level: INFO или ERROR.
- service: "python-service" (строго).
- latency_ms: целое число миллисекунд.
- user_id и action — включаются опционально как user_id=<val> и action=<val>, только если доступны.
- msg — краткий код/слово состояния (ok, validation_error, internal_error и т.п.).

Примеры:
- INFO (успешный обработанный запрос):
  2025-08-15T10:05:00Z INFO python-service POST /v1/process 200 95 req_id=3fa85f64-5717-4562-b3fc-2c963f66afa6 user_id=alice action=login msg=ok
- ERROR (5xx):
  2025-08-15T10:10:00Z ERROR python-service POST /v1/process 500 45 req_id=123e4567-e89b-12d3-a456-426614174000 msg=internal_error

Правила эмиссии логов:
- Для каждого HTTP‑запроса ровно одна INFO‑строка в stdout, эмитится после того как сформирован ответ (status и latency_ms известны).
- Если ответный статус 5xx — дополнительно одна ERROR‑строка в stderr с тем же req_id.
- Никаких JSON‑логов. Plain‑text только. Не логировать тела, можно указывать body_size=<bytes> опционально перед msg.
- Часовой пояс — UTC (время окна формируется в UTC).

Рекомендации по настройке логгера в FastAPI:
- logging.basicConfig(level=INFO, format='%(message)s') — формат оставлять пустым, формировать строку логирования вручную в middleware/endpoint после формирования ответа.
- Убедиться, что timestamps берутся через time.gmtime / time.strftime и формируются как UTC ISO8601.
- Отключить (или синхронизировать) uvicorn access_log, чтобы не дублировать строки: запускать uvicorn с --access-log False или перенастроить логгер uvicorn.access.

Регулярное выражение для проверки (PCRE):
^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z (INFO|ERROR) python-service (GET|POST|PUT|DELETE|PATCH) \S+ \d{3} \d+ req_id=[0-9a-fA-F-]{36}(?: user_id=\S+)?(?: action=\S+)? msg=\S+$

4. Конфигурация рантайма
- Переменные окружения:
  - SERVICE_NAME (default "python-service") — используется для поля service и в ответах.
  - LISTEN_ADDR (default "0.0.0.0:8080")
  - LOG_LEVEL (опционально, по умолчанию INFO)
- Установки сервера:
  - Uvicorn: host 0.0.0.0, port 8080, workers=1 (по умолчанию), access_log отключён/синхронизирован.
  - Таймауты: рекомендовать request timeout 30s (зависит от delay_ms ожидаемых нагрузок); document для операционной команды параметры по перезапуску.
- Ограничение размера тела: 1 MiB — имплементировать через middleware/Request validation (например, читать stream с ограничением либо использовать request.json() с лимитом).
- Временная зона: все метки времени — UTC; обеспечить через logging.Formatter.converter = time.gmtime или вручную формировать timestamps.

5. Карта ошибок (поведение)
- Некорректный JSON / overflow body / пустое тело:
  - Возвращать 400 BAD_REQUEST + тело { ok:false, code:"BAD_REQUEST", message:"<описание>" }
  - Лог: INFO строка с status 400 и msg=bad_request (и опционально ERROR не эмитить, т.к. 4xx не требуют ERROR по политике).
- Внутренние ошибки (panic, исключения при обработке, код возврата 500):
  - Возвращать 500 INTERNAL_ERROR + тело { ok:false, code:"INTERNAL_ERROR", message:"<описание>" }
  - Лог: после ответа — INFO строка с status 500 msg=internal_error; дополнительно — ERROR строка в stderr, содержащая тот же req_id и msg=internal_error.
- Валидация полей:
  - Если user_id или action отсутствуют — 400 BAD_REQUEST с соответствующим message.

6. Dockerfile blueprint (рекомендация)
- Базовый образ: python:3.11-slim (предварительно загрузить tarball в офлайн окружение при необходимости).
- Опции:
  - Многоступенчатая сборка не обязательна (нет компиляции), но можно использовать:
    1. build stage: install dependencies (если есть requirements.txt) into venv.
    2. final stage: copy app files and venv, set ENV SERVICE_NAME=python-service, LISTEN_ADDR=0.0.0.0:8080.
- Команда запуска (рекомендуется в ENTRYPOINT/CMD):
  - uvicorn app:app --host 0.0.0.0 --port 8080 --workers 1 --proxy-headers
  - Или python -m uvicorn app:app --host 0.0.0.0 --port 8080
- При запуске в контейнере убедиться, что network доступ к внешнему репозиторию отключён (runtime constraint). Подготовить образ локально заранее.

7. План ручных тестов (curl + проверки логов)
- Запустить сервис:
  LISTEN_ADDR=0.0.0.0:8080 SERVICE_NAME=python-service uvicorn app:app --host 0.0.0.0 --port 8080 --workers 1 --access-log False
- Health:
  curl -v http://localhost:8080/v1/health
  Ожидаемый ответ 200:
    { "status":"ok", "service":"python-service", "ts":"2025-08-15T10:00:00Z" }
  Проверка логов:
    grep -P "GET /v1/health" stdout.log | tail -n 1
- POST /v1/process with X-Request-ID:
  curl -s -H "Content-Type: application/json" -H "X-Request-ID: 123e4567-e89b-12d3-a456-426614174000" -X POST http://localhost:8080/v1/process -d '{"user_id":"u1","action":"login"}'
  Expected response 200:
    { "ok": true, "service":"python-service", "request_id":"123e4567-e89b-12d3-a456-426614174000" }
  Проверка логов (stdout):
    grep "POST /v1/process" stdout.log | grep " INFO " | grep "req_id=123e4567-e89b-12d3-a456-426614174000"
  Проверка единственности INFO:
    grep "POST /v1/process" stdout.log | grep " INFO " | wc -l
- POST /v1/process without X-Request-ID:
  curl -s -H "Content-Type: application/json" -X POST http://localhost:8080/v1/process -d '{"user_id":"u2","action":"sync","payload":{"a":1}}'
  Expected: 200 with generated request_id in response.body and response header X-Request-ID.
  Проверка формата req_id UUID:
    grep "POST /v1/process" stdout.log | grep -P "req_id=[0-9a-fA-F-]{36}"
- POST with delay_ms:
  curl -s -H "Content-Type: application/json" -X POST http://localhost:8080/v1/process -d '{"user_id":"u3","action":"wait","delay_ms":200}'
  Expected: response 200 after ~200ms; latency_ms in log >= 200.
  Проверка latency и status in log:
    grep "POST /v1/process" stdout.log | tail -n 1
    # extract status and latency via awk:
    tail -n 1 stdout.log | awk '{print $6, $7}'  # where $6=status, $7=latency_ms (verify indices per actual format)
- Invalid JSON:
  curl -s -H "Content-Type: application/json" -X POST http://localhost:8080/v1/process -d '{"user_id":'
  Expected: 400 with BAD_REQUEST body. Log should contain INFO with status 400 msg=bad_request.
- Force 5xx (manual test): introduce an endpoint/parameter to simulate internal error (for testing only). Expected: INFO line with status 500 and ERROR line in stderr with same req_id.
  Проверка ERROR presence:
    req=$(grep "POST /v1/process" stdout.log | grep " 500 " | tail -n1 | grep -oP 'req_id=[0-9a-fA-F-]{36}')
    grep "$req" stderr.log || echo "ERROR missing for $req"

8. Команды для автоматической валидации логов
- Проверка regex соответствия (все строки):
  grep -P "^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z (INFO|ERROR) python-service " stdout.log | wc -l
- Проверка: для каждого POST /v1/process ровно одна INFO:
  total_requests=$(grep -c "POST /v1/process" access_summary.log) # adapt to how you count requests
  info_count=$(grep "POST /v1/process" stdout.log | grep -c " INFO ")
  test $total_requests -eq $info_count && echo "OK" || echo "Mismatch"
- Проверка req_id и latency pattern for POST:
  grep "POST /v1/process" stdout.log | grep -P " \d{3} \d+ req_id="

9. DoD (чек-лист приёмки для S2)
- [ ] Реализованы маршруты GET /v1/health и POST /v1/process по описанным DTO.
- [ ] Ограничение тела запроса 1MiB установлено и протестировано.
- [ ] X-Request-ID: принимается, если отсутствует — генерируется UUIDv4; возвращается в теле/заголовке.
- [ ] Логирование: для каждого запроса ровно одна INFO строка в stdout в формате logging.md (service == python-service).
- [ ] При 5xx: дополнительно одна ERROR строка в stderr с тем же req_id.
- [ ] Все timestamp в логах в UTC ISO8601 без миллисекунд.
- [ ] Uvicorn access_log не дублирует application logs (access_log отключён или согласован).
- [ ] Тесты curl (health, process valid/invalid/delay) пройдены и подтверждены grep/awk командами.
- [ ] Dockerfile собирается локально в оффлайн окружении (база заранее импортирована).

10. Типичные подводные камни и рекомендации
- Дублирование логов: uvicorn/gunicorn produce access logs — отключите access_log или перенаправьте в тот же формат. Иначе возникнет шум и сложности с grep.
- Время не в UTC: по умолчанию logging.Formatter использует локальное время. Установите converter=time.gmtime или генерируйте ts вручную.
- Логи в файл: политики требуют stdout/stderr; не отправляйте логи в файлы внутри контейнера.
- Body logging: нельзя логировать тело запроса/ответа (PII). Если нужно — логировать только размеры: body_size=<n>.
- UUID генерация: использовать stdlib uuid.uuid4() для соответствия RFC4122 v4; проверять формат.
- Ограничение размера: брокер/сервер может принять большие тела до того, как приложение прочитает их — убедитесь, что middleware/uvicorn лимит тоже настроен при необходимости.
- Error handling: всегда возвращать JSON с ok:false для 4xx/5xx по контракту; не отдавать HTML ошибок по умолчанию.

11. Доп. замечания по CI и локальному тестированию
- Для интеграционных тестов сохраняйте лог‑файлы stdout.log и stderr.log и запускайте проверочные grep/awk команды.
- Для оффлайн сборки Docker‑образов — предварительно импортируйте базовые образы в локальный реестр и используйте их в Dockerfile.

Конец спецификации.
