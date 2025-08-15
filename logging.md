# Политика текстового логирования и корреляции (plain-text)

Краткий план (шаги внедрения)
1. Зафиксировать единый плейн‑текст формат лог‑строки и порядок полей.  
2. Настроить логгер в каждом сервиса так, чтобы он печатал одну строку (INFO) после обработки запроса; при 5xx — ещё одну ERROR строку.  
3. Корреляция: требовать X-Request-ID на POST /v1/process (эмулятор генерирует UUIDv4); если заголовок отсутствует — сервис генерирует локально UUIDv4.  
4. Протестировать регулярками и простыми grep/awk командами.

1. Общие правила
- Формат — plain-text, одна строка = одно лог-сообщение. Без JSON/структурированных форматов.  
- Все логи в stdout (INFO) / stderr (ERROR). Часовой пояс UTC, временная метка в ISO8601 с суффиксом Z.  
- Никаких внешних библиотек; никаких внешних вызовов.  
- Не логировать тело request/response целиком — только размеры (если нужно). Никакого PII в payload.  
- Поля в точном порядке (разделитель — пробел, ключ=значение для некоторых полей):  
  ts level service method path status latency_ms req_id user_id? action? msg?

2. Формат строки (шаблон)
- Полный шаблон (пояснение):  
  ts level service method path status latency_ms req_id[ user_id][ action] msg  

- Пример (INFO):  
  2025-08-15T10:00:00Z INFO go-service POST /v1/process 200 123 req_id=550e8400-e29b-41d4-a716-446655440000 user_id=alice action=login msg=ok

- Пример (ERROR):  
  2025-08-15T10:00:01Z ERROR java-service POST /v1/process 500 45 req_id=550e8400-e29b-41d4-a716-446655440001 msg=internal_error

Примечания по полям:
- ts — UTC ISO8601 без миллисекунд допускается (YYYY-MM-DDTHH:MM:SSZ).  
- level — INFO или ERROR.  
- service — короткое имя сервиса (go-service, py-service, java-service, emulator).  
- method — HTTP метод (GET/POST/PUT/...).  
- path — полный путь запроса (включая /v1 префикс).  
- status — HTTP статус код (число).  
- latency_ms — целое число миллисекунд от получения запроса до ответа.  
- req_id — X-Request-ID или сгенерированный UUIDv4; обязательно для POST /v1/process.  
- user_id, action — опциональные, если доступны; формат key=value (без пробелов).  
- msg — короткий код/слово состояния (ok, validation_error, not_found, internal_error и т.п.). Сообщение свободного формата — но короткое.

3. Корреляция X-Request-ID
- Для POST /v1/process X-Request-ID обязателен от эмулятора. Сервисы: если заголовка нет, сгенерировать локально UUIDv4 и использовать как req_id.  
- Логировать req_id как req_id=<uuid>. Не использовать другие поля для корреляции.  
- req_id должен присутствовать в каждой INFO/ERROR строке, относящейся к запросу.

4. Что логировать и когда
- На каждый HTTP-запрос одна строка INFO, эмитится после формирования ответа (с полями status и latency_ms).  
- Если status ∈ [500..599] — дополнительно одна строка ERROR (может быть немедленно после INFO или перед — важно иметь обе). ERROR строка должна содержать тот же req_id.  
- Не логировать тело запроса/ответа; при необходимости указывать размеры: body_size=<bytes> (как дополнительное поле, не обязателен).  
- Не логировать конфиденциальные данные.

5. Настройки по стеку и примеры конфигурации

S1 — Go 1.22 (net/http)
- Подключение: использовать стандартный log + fmt. Сброс флагов времени в log и формировать строку вручную.
- Минимум кода для форматирования:
  - log.SetFlags(0)
  - ts := time.Now().UTC().Format("2006-01-02T15:04:05Z")
  - fmt.Printf("%s %s %s %s %s %d %d req_id=%s", ts, level, service, method, path, status, latencyMs, reqID)
  - Добавлять " user_id=%s" / " action=%s" условно, затем " msg=%s\n"
- Рекомендуемая функция печати (псевдокод):
  - log.SetFlags(0)
  - fmt.Printf("%s %s %s %s %s %d %d req_id=%s%s%s msg=%s\n", ts, level, svc, method, path, status, latency, reqID, maybeUser, maybeAction, msg)

S2 — Python 3.11 (FastAPI/uvicorn)
- Использовать logging из stdlib. Установить UTC для времени в логах:
  - import logging, time
  - logging.basicConfig(level=logging.INFO, format='%(asctime)sZ %(levelname)s %(message)s')
  - logging.Formatter.converter = time.gmtime
- В обработчике строить текстовую строку в порядке полей и логировать через logger.info(..., extra={}) или просто logger.info(formatted_message).
- Пример формирования:
  - ts = time.strftime("%Y-%m-%dT%H:%M:%S", time.gmtime())
- logger.info(f"{ts} INFO python-service {method} {path} {status} {latency_ms} req_id={req_id} user_id={user_id} action={action} msg={msg}")

S3 — Java 21 (Spring Boot 3.3)
- Использовать MDC для передачи service/method/path/status/latency_ms/req_id/user_id/action; настроить pattern в application.properties:
  - application.properties:
    logging.pattern.console=%d{yyyy-MM-dd'T'HH:mm:ss'Z', UTC} %p %X{service} %X{method} %X{path} %X{status} %X{latency_ms} req_id=%X{req_id}%X{user_id}%X{action} %m%n
- Пример pattern (рекомендуемый):
  - logging.pattern.console=%d{yyyy-MM-dd'T'HH:mm:ss'Z',UTC} %p %X{service} %X{method} %X{path} %X{status} %X{latency_ms} req_id=%X{req_id} %X{user_id} %X{action} %m%n
- В фильтрах/интерсепторах ставить MDC.put("req_id", reqId) и т.д., логировать через logger.info(msg).

S4 — Python 3.11 (эмулятор / второй FastAPI)
- То же, что S2. Эмулятор генерирует X-Request-ID (UUIDv4) для POST /v1/process и включает в header; при отладке эмулятора — вернуть этот же req_id в ответе/логе.

6. Примеры строк по сервисам
- Go (S1) INFO:
  2025-08-15T10:00:00Z INFO go-service POST /v1/process 200 123 req_id=550e8400-e29b-41d4-a716-446655440000 user_id=alice action=login msg=ok

- Python (S2) INFO:
  2025-08-15T10:05:00Z INFO python-service POST /v1/process 201 95 req_id=3fa85f64-5717-4562-b3fc-2c963f66afa6 msg=created

- Java (S3) ERROR:
  2025-08-15T10:10:00Z ERROR java-service POST /v1/process 500 45 req_id=123e4567-e89b-12d3-a456-426614174000 msg=internal_error

- Emulator (S4) INFO (генерирует req_id):
  2025-08-15T10:20:00Z INFO emulator POST /v1/process 200 10 req_id=9b0f1d3e-... msg=ok

7. Регулярное выражение для проверки (PCRE)
- Проверяет порядок полей, наличие req_id (UUID-like) и latency как число:
  ^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z (INFO|ERROR) \S+ (GET|POST|PUT|DELETE|PATCH) \S+ \d{3} \d+ req_id=[0-9a-fA-F-]{36}(?: user_id=\S+)?(?: action=\S+)? msg=\S+$
- Пример использования (grep -P):
  grep -P "^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z (INFO|ERROR) " /path/to/stdout.log

8. Быстрые команды проверки (локально)
- Проверить, что каждая обработка POST /v1/process породила ровно одну INFO строку:
  - total requests (из счётчика/трайса) vs:
    grep "POST /v1/process" stdout.log | grep " INFO " | wc -l
- Проверить, что 5xx породили ERROR:
  grep " POST /v1/process " stdout.log | grep -P " 5\d{2} " | while read -r line; do req=$(echo $line | grep -oP 'req_id=[0-9a-fA-F-]{36}'); grep "$req" stderr.log || echo "ERROR missing for $req"; done
- Простейшая проверка наличия status, latency_ms и req_id в строках:
  grep "POST /v1/process" stdout.log | grep -P " \d{3} \d+ req_id="

9. Критерии приёма (DoD)
- Для каждого запроса к /v1/process: ровно одна INFO-строка в stdout с полями ts, level, service, method, path, status, latency_ms, req_id.  
- Для ответов 5xx: дополнительно одна ERROR-строка в stderr с тем же req_id.  
- Формат и порядок полей соответствуют шаблону, req_id присутствует и имеет UUID-like формат, latency_ms — целое число.  
- Логи пишутся в UTC и без JSON/PII.

10. Прочие замечания
- msg — краткий код состояния; можно локально расширять текст, но не менять порядок обязательных полей.  
- Если нужен body_size, добавлять как отдельное поле перед msg: body_size=123.  
- Документ сохраняет минимально «обычный» текстовый формат, чтобы обеспечить совместимость с инструментами grep/awk и простоту CI/локальной проверки.

Конец документа.
