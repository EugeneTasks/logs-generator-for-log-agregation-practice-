# S3_SPEC.md — Implementation Guide + Checklists (java-service, Spring Boot 3 / Java 21)

Цель
- Дать подробную, однозначную спецификацию для реализации java-service (Spring Boot 3, Java 21) без исходного кода. По ней можно реализовать сервис, согласованный с openapi.yaml и logging.md.

1. Обзор API (контракт)
- Базовый префикс: /v1
- GET /v1/health
  - Ответ 200 JSON:
    { "status":"ok", "service":"<service-name>", "ts":"<ISO8601 UTC>" }
  - ts — UTC ISO8601 без миллисекунд (YYYY-MM-DDTHH:MM:SSZ).
- POST /v1/process
  - Заголовки:
    - X-Request-ID: uuid (если отсутствует — сервис генерирует UUIDv4 и возвращает в ответе)
  - Тело (JSON):
    - user_id: string (required)
    - action: string (required)
    - payload: object (optional)
    - delay_ms: integer ≥ 0 (optional)
  - Ограничение тела: 1 MiB. При превышении — 400 BAD_REQUEST.
  - Успех 200 JSON:
    { "ok": true, "service":"<service-name>", "request_id":"<uuid>", "echoed": <payload?> }
  - Ошибки:
    - 400 BAD_REQUEST: валидация/JSON/size/empty
      { "ok": false, "code": "BAD_REQUEST", "message": "<...>" }
    - 500 INTERNAL_ERROR: неожиданные ошибки
      { "ok": false, "code": "INTERNAL_ERROR", "message": "<...>" }

2. Корреляция X-Request-ID
- Для POST /v1/process: принимать X-Request-ID, если отсутствует — сгенерировать java.util.UUID.randomUUID() (UUIDv4) и вернуть в теле и header X-Request-ID.
- Req_id должен присутствовать в каждой лог‑строке, относящейся к запросу.

3. Логирование (строго по logging.md)
- Формат строки (поля в строгом порядке, разделитель — пробел):
  ts level service method path status latency_ms req_id [user_id] [action] msg=<...>
- Пояснения:
  - ts: UTC ISO8601 без миллисекунд.
  - level: INFO или ERROR.
  - service: "java-service" (строго).
  - method: HTTP метод.
  - path: URL path (включая /v1).
  - status: HTTP status code (число).
  - latency_ms: целое миллисекунд.
  - req_id: req_id=<uuid>.
  - user_id/action — опционально, ключ=значение, если доступны.
  - msg: краткий код (ok, validation_error, internal_error и т.п.).
- Правила эмиссии:
  - Для каждого HTTP‑запроса — ровно одна INFO‑строка в stdout (печатается после формирования ответа).
  - При статусе 5xx — дополнительно одна ERROR‑строка в stderr с тем же req_id.
  - Никакого логирования тел (только размеры при необходимости: body_size=<n>).
- Примеры:
  - INFO 200:
    2025-08-15T10:05:00Z INFO java-service POST /v1/process 200 95 req_id=3fa85f64-5717-4562-b3fc-2c963f66afa6 user_id=alice action=login msg=ok
  - INFO 400:
    2025-08-15T10:05:01Z INFO java-service POST /v1/process 400 12 req_id=... msg=validation_error
  - ERROR 500:
    2025-08-15T10:05:02Z ERROR java-service POST /v1/process 500 45 req_id=... msg=internal_error

4. Архитектурный blueprint (руководство реализации)
- Технологии: Spring Boot 3 (spring-boot-starter-web), Java 21.
- Контроллеры:
  - HealthController: GET /v1/health → формирует ts UTC без мс.
  - ProcessController: POST /v1/process → валидирует DTO (Bean Validation), обрабатывает delay_ms, возвращает response per contract.
- DTO:
  - Использовать javax.validation / jakarta.validation аннотации: @NotBlank для user_id/action, @Min(0) для delay_ms.
- Корреляция и логирование:
  - Реализовать фильтр/интерцептор, расширяющий OncePerRequestFilter (или FilterRegistrationBean):
    - До chain: save start time (nano/time), прочитать header X-Request-ID; если пуст — сгенерировать UUID.randomUUID().toString(); положить req_id в:
      - request.setAttribute("req_id", reqId) и
      - MDC (org.slf4j.MDC.put("req_id", reqId)) для удобства.
    - Установить MDC.put("service","java-service"), MDC.put("method", request.getMethod()), MDC.put("path", request.getRequestURI()) — но не полагаться только на MDC для final формата (формировать строку вручную).
    - Обернуть HttpServletResponse в кастомный HttpServletResponseWrapper, который перекрывает setStatus and getStatus, чтобы захватить финальный статус.
    - Вызвать chain.doFilter(request, wrappedResponse).
    - После chain: вычислить latency_ms = (System.nanoTime() - start)/1_000_000.
    - Считать status = wrappedResponse.getStatus() (если 0 → 200).
    - Извлечь user_id и action из request attributes (обработчик кладёт их туда после валидации).
    - Сформировать строку лога вручную строго по шаблону и напечатать:
      - INFO → System.out.println(...) (stdout)
      - Если status ∈ [500..599] → также System.err.println(...) (stderr) с тем же req_id и msg.
    - Очистить MDC.
- Причины использования фильтра:
  - Гарантированно выполняется для всех запросов, позволяет замерить latency и перехватить статус.
- Обработка user_id/action:
  - ProcessController после валидации: request.setAttribute("user_id", userId); request.setAttribute("action", action).
  - Не логировать payload; при необходимости логировать body_size в поле body_size=<n>.

5. Обработка ошибок и валидация
- Валидация DTO:
  - Если Bean Validation выбрасывает MethodArgumentNotValidException / ConstraintViolationException — вернуть 400 BAD_REQUEST с телом:
    { "ok": false, "code": "BAD_REQUEST", "message": "<validation summary>" }
  - Лог: INFO строка с status 400 и msg=validation_error (без ERROR).
- Глобальный обработчик ошибок:
  - @ControllerAdvice с @ExceptionHandler(Exception.class) → логика:
    - Поймать, вернуть 500 INTERNAL_ERROR JSON {ok:false, code:"INTERNAL_ERROR", message:"internal error"}.
    - Логирование: middleware/фильтр должен зафиксировать 500 и emitter должен напечатать INFO и затем ERROR в stderr.
- Сообщения в логах:
  - Для 400 — msg=validation_error.
  - Для 5xx — msg=internal_error.

6. Конфигурация рантайма и параметры
- Переменные окружения:
  - SERVICE_NAME: default "java-service".
  - LISTEN_ADDR: default "0.0.0.0:8080". (Разбор: application при старте может парсить LISTEN_ADDR на host/port и установить server.address / server.port).
  - TZ: set to "UTC".
- application.properties (рекомендуемые примеры):
  spring.main.banner-mode=off
  server.port=${PORT:8080}
  server.address=${HOST:0.0.0.0}
  spring.jackson.time-zone=UTC
  management.endpoints.web.exposure.include=health,info
  # logging pattern — использовать MDC placeholders; final log формируется вручную, но на всякий случай:
  logging.pattern.console=%d{yyyy-MM-dd'T'HH:mm:ss'Z',UTC} %p %X{service} %X{method} %X{path} %X{status} %X{latency_ms} req_id=%X{req_id} %m%n
- Ограничение тела:
  - Для Tomcat (embedded): server.tomcat.max-swallow-size and spring.servlet.multipart.max-request-size; но для non-multipart входящих JSON следует контролировать через фильтр чтения InputStream с лимитом (1<<20).
- Таймауты (ориентиры):
  - read timeout / connection timeout: 30s.
  - max processing time per request: configurable, e.g., 60s.
  - В документации указать, как настраивать контейнер/HTTP server.

7. Отключение лишних логов (чтобы избежать дублей)
- Выключить Spring Boot banner: spring.main.banner-mode=off.
- Отключить встроенный access‑log (Tomcat/Undertow) или перенастроить:
  - Для Tomcat: server.tomcat.accesslog.enabled=false (или отключить AccessLogValve).
- Настроить root logger так, чтобы application logs формировались только через ваш фильтр (System.out/System.err) или чтобы logback/appender не повторял строки:
  - Если используете logback, настройте appender для STDOUT (INFO) и STDERR (ERROR) и паттерн минимален (либо пустой), но лучше формировать строки вручную и писать в System.out/System.err.
- Убедиться, что actuator/health не генерирует избыточные логи.

8. Dockerfile blueprint
- Многоступенчатая сборка (рекомендуется):
  - Builder: eclipse-temurin:21-jdk — mvn/gradle build → produce app.jar.
  - Runtime: eclipse-temurin:21-jre (или distroless Java) минимальный образ.
- Пример (псевдо):
  FROM eclipse-temurin:21-jdk AS build
  WORKDIR /src
  COPY pom.xml . 
  COPY src ./src
  RUN mvn -DskipTests package
  FROM eclipse-temurin:21-jre AS runtime
  COPY --from=build /src/target/app.jar /app/app.jar
  USER 1000
  ENV SERVICE_NAME=java-service LISTEN_ADDR=0.0.0.0:8080 TZ=UTC
  EXPOSE 8080
  ENTRYPOINT ["java","-jar","/app/app.jar"]
- Запуск без внешней сети: при билде убедиться, что все зависимости закешированы/локальны.

9. План ручных тестов (Docker + curl)
- Сборка и запуск:
  docker build -t local/java-service .
  docker run --rm -d --name java-svc -p 8082:8080 -e SERVICE_NAME=java-service local/java-service
- Health:
  curl -s http://localhost:8082/v1/health
  Ожидаемый: 200 JSON {status:"ok", service:"java-service", ts:"...Z"}
- Process с X-Request-ID:
  curl -s -H "Content-Type: application/json" -H "X-Request-ID: 123e4567-e89b-12d3-a456-426614174000" -X POST http://localhost:8082/v1/process -d '{"user_id":"u1","action":"login"}'
  Ожидаемый: 200 JSON {ok:true, service:"java-service", request_id:"123e4567-e89b-12d3-a456-426614174000"}
  Проверка заголовка: response header X-Request-ID == request_id.
- Process без X-Request-ID:
  curl -s -H "Content-Type: application/json" -X POST http://localhost:8082/v1/process -d '{"user_id":"u2","action":"sync"}'
  Ожидаемый: 200 с сгенерированным request_id в теле и header X-Request-ID.
- Невалидный JSON:
  curl -v -H "Content-Type: application/json" -X POST http://localhost:8082/v1/process -d 'not json'
  Ожидаемый: 400 JSON {ok:false, code:"BAD_REQUEST", message:"invalid json"}; лог INFO с msg=validation_error.
- Force 5xx (для теста): временно добавить endpoint /v1/force500 или параметр, чтобы выбрасывать исключение; проверить, что после запроса:
  - в stdout — INFO строка с status 500 msg=internal_error;
  - в stderr — ERROR строка с тем же req_id msg=internal_error.

10. Проверки логов / grep шаблоны
- PCRE для проверки формата:
  ^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z (INFO|ERROR) java-service (GET|POST|PUT|DELETE|PATCH) \S+ \d{3} \d+ req_id=[0-9a-fA-F-]{36}(?: user_id=\S+)?(?: action=\S+)? msg=\S+$
- Команды проверки:
  - Найти INFO для POST /v1/process:
    grep "POST /v1/process" stdout.log | grep " INFO "
  - Проверить, что 400 → msg=validation_error:
    grep "validation_error" stdout.log
  - Проверить, что 5xx имеет ERROR:
    req=$(grep " 500 " stdout.log | tail -n1 | grep -oP 'req_id=[0-9a-fA-F-]{36}')
    grep "$req" stderr.log || echo "ERROR missing for $req"

11. DoD — чеклист приёма S3
- [ ] GET /v1/health и POST /v1/process реализованы по контракту (ответы/поля совпадают).
- [ ] Ограничение тела запросов ≥ 1MiB (проверено).
- [ ] X-Request-ID: принимается, если отсутствует — генерируется UUIDv4; возвращается в теле и header.
- [ ] Логирование: для каждого запроса ровно одна INFO строка в stdout в формате logging.md (service == java-service).
- [ ] Для ответов 5xx — дополнительно одна ERROR строка в stderr с тем же req_id.
- [ ] Все ts в логах и в /v1/health — UTC ISO8601 без миллисекунд.
- [ ] Дублирующие access/request‑логи отключены или согласованы.
- [ ] Docker build/run успешны (builder+runtime stages работают в офлайн окружении при наличии образов).
- [ ] Тесты curl (valid/invalid/delay/force500) пройдены и подтверждены grep/awk командами.

12. Типичные подводные камни (и как их избежать)
- Дубли логов: не забудьте отключить access log Tomcat/Undertow и не логировать запросы в нескольких местах. Решение: единственный источник truth — фильтр, который пишет в stdout/stderr.
- Время не в UTC или с миллисекундами: явно задавайте UTC и формат без ms; используйте Instant/DateTimeFormatter with UTC zone.
- Потеря статус‑кода: если логируете до chain.doFilter или не используете wrappedResponse, вы можете увидеть некорректный статус; оборачивайте response.
- Несоответствие SERVICE_NAME: брать из ENV и использовать в логах и ответах; проверять.
- Забыт X-Request-ID в ответе: всегда устанавливать header X-Request-ID в response.
- Лимит тела: servlet container может поглотить тело до приложения; реализуйте серверный фильтр с лимитом чтения InputStream.
- Логировать тело → PII leak: никогда не логируйте полные тела.

13. Рекомендации по реализации и приоритезации
- Сначала реализовать фильтр (req_id gen, wrapper, logging) и ручку /v1/health; затем /v1/process с валидацией; затем интеграционные тесты.
- Провести smoke‑test: build/run контейнер, выполнить curl сценарии и проверить логи на соответствие DoD.
- Подготовить инструкции для оффлайн-сборки базовых образов (eclipse-temurin:21-jdk и runtime image).

Конец спецификации.
